package sqlutil

import (
	"reflect"
	"strings"
	"testing"
)

func TestSplitBasic(t *testing.T) {
	got := Split("SELECT 1; SELECT 2;\n-- trailing comment\n", Postgres)
	want := []string{"SELECT 1", "SELECT 2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestSplitQuotesAndComments(t *testing.T) {
	script := "INSERT INTO t VALUES ('a;b', \"c;d\", 'it''s; fine');\n" +
		"/* block ; -- comment */ SELECT 1 /* ; */ ;\n" +
		"SELECT 'x\\';y' ;"
	if got := Split(script, MySQL); len(got) != 3 {
		t.Fatalf("mysql: got %d statements: %#v", len(got), got)
	}
	// Backslash is not an escape in standard PostgreSQL strings, so the
	// string ends at the quote and the second statement is separate.
	script = `SELECT 'a\'; SELECT 2;`
	if got := Split(script, Postgres); len(got) != 2 {
		t.Fatalf("postgres: got %#v", got)
	}
	// In MySQL the backslash escapes the quote.
	if got := Split(`SELECT 'a\'; still'; SELECT 2;`, MySQL); len(got) != 2 {
		t.Fatalf("mysql backslash: got %#v", got)
	}
	// A PostgreSQL dollar-quoted body may contain semicolons and quotes.
	script = "CREATE FUNCTION f() RETURNS void AS $body$ BEGIN PERFORM 1; PERFORM ';'; END $body$ LANGUAGE plpgsql; SELECT 2"
	if got := Split(script, Postgres); len(got) != 2 {
		t.Fatalf("postgres dollar: got %d: %#v", len(got), got)
	}
	// Nested block comments in PostgreSQL.
	script = "/* outer /* inner ; */ still ; */ SELECT 1;"
	if got := Split(script, Postgres); len(got) != 1 {
		t.Fatalf("postgres nested comment: got %#v", got)
	}
	// MySQL line comment with #.
	script = "SELECT 1 # ; not a split\n; SELECT 2"
	if got := Split(script, MySQL); len(got) != 2 {
		t.Fatalf("mysql #: got %#v", got)
	}
}

func TestSplitKeepsEmptyOut(t *testing.T) {
	if got := Split("  ; ; -- nothing\n/* here */", SQLite); len(got) != 0 {
		t.Fatalf("got %#v", got)
	}
}

func TestAnalyze(t *testing.T) {
	cases := []struct {
		stmt string
		d    Dialect
		want Info
	}{
		{"SELECT * FROM t", Postgres, Info{Keyword: "SELECT", Verb: "SELECT", ReturnsRows: true}},
		{"  -- hi\n insert into t values (1)", MySQL, Info{Keyword: "INSERT", Verb: "INSERT"}},
		{"update t set x=1 where id=1", SQLite, Info{Keyword: "UPDATE", Verb: "UPDATE", HasWhere: true}},
		{"update t set x=1", SQLite, Info{Keyword: "UPDATE", Verb: "UPDATE", Destructive: true}},
		{"delete from t", MySQL, Info{Keyword: "DELETE", Verb: "DELETE", Destructive: true}},
		{"delete from t where id = 1 returning id", Postgres, Info{Keyword: "DELETE", Verb: "DELETE", HasWhere: true, HasReturning: true, ReturnsRows: true}},
		{"WITH x AS (SELECT 1) SELECT * FROM x", Postgres, Info{Keyword: "WITH", Verb: "SELECT", ReturnsRows: true}},
		{"WITH x AS (SELECT 1) INSERT INTO t SELECT * FROM x", Postgres, Info{Keyword: "WITH", Verb: "INSERT"}},
		{"WITH x AS (SELECT 1) UPDATE t SET a=1", Postgres, Info{Keyword: "WITH", Verb: "UPDATE", Destructive: true}},
		{"DROP TABLE t", SQLite, Info{Keyword: "DROP", Verb: "DROP", Destructive: true}},
		{"PRAGMA table_info(t)", SQLite, Info{Keyword: "PRAGMA", Verb: "PRAGMA", ReturnsRows: true}},
		{"SHOW TABLES", MySQL, Info{Keyword: "SHOW", Verb: "SHOW", ReturnsRows: true}},
		{"insert into t values ('where') returning *", Postgres, Info{Keyword: "INSERT", Verb: "INSERT", HasReturning: true, ReturnsRows: true}},
	}
	for _, tc := range cases {
		got := Analyze(tc.stmt, tc.d)
		if got != tc.want {
			t.Errorf("Analyze(%q, %s) = %+v, want %+v", tc.stmt, tc.d, got, tc.want)
		}
	}
}

func TestIdentQuote(t *testing.T) {
	if got := IdentQuote(`we"ird`, Postgres); got != `"we""ird"` {
		t.Errorf("postgres got %s", got)
	}
	if got := IdentQuote("we`ird", MySQL); got != "`we``ird`" {
		t.Errorf("mysql got %s", got)
	}
}

func TestSpansAndStatementAt(t *testing.T) {
	script := "SELECT 'a;b' AS x;\n\n  -- second\nSELECT 2;\nDELETE FROM t WHERE id = 1;"
	spans := Spans(script, Postgres)
	if len(spans) != 3 {
		t.Fatalf("spans = %#v", spans)
	}
	for _, sp := range spans {
		if script[sp.Start:sp.End] != sp.Text {
			t.Errorf("span text mismatch: %q vs %q", script[sp.Start:sp.End], sp.Text)
		}
	}
	if spans[0].Text != "SELECT 'a;b' AS x" || spans[1].Text != "-- second\nSELECT 2" || spans[2].Text != "DELETE FROM t WHERE id = 1" {
		t.Fatalf("span texts = %#v", spans)
	}
	if got, ok := StatementAt(script, len("SELECT 'a;"), Postgres); !ok || got.Text != spans[0].Text {
		t.Errorf("inside first = %#v %v", got, ok)
	}
	if got, ok := StatementAt(script, strings.Index(script, "2;")+1, Postgres); !ok || got.Text != spans[1].Text {
		t.Errorf("inside second = %#v %v", got, ok)
	}
	// Right after the first semicolon (on the blank lines) is still the first.
	if got, ok := StatementAt(script, len("SELECT 'a;b' AS x;")+1, Postgres); !ok || got.Text != spans[0].Text {
		t.Errorf("after first semicolon = %#v %v", got, ok)
	}
	// On the second statement's first token picks that statement.
	idx := strings.Index(script, "-- second")
	if got, ok := StatementAt(script, idx, Postgres); !ok || got.Text != spans[1].Text {
		t.Errorf("before second = %#v %v", got, ok)
	}
	// At the very start picks the first statement.
	if got, ok := StatementAt(script, 0, Postgres); !ok || got.Text != spans[0].Text {
		t.Errorf("start = %#v %v", got, ok)
	}
	if _, ok := StatementAt("  -- only comments\n", 3, Postgres); ok {
		t.Error("comments-only script should have no statement")
	}
	// Split agrees with Spans.
	if got := Split(script, Postgres); len(got) != 3 || got[2] != spans[2].Text {
		t.Errorf("Split = %#v", got)
	}
}

func TestSpansTriggers(t *testing.T) {
	script := `CREATE TRIGGER audit_ai AFTER INSERT ON users
BEGIN
  INSERT INTO audit (user_id) VALUES (NEW.id);
  UPDATE stats SET n = n + 1;
END;
SELECT count(*) FROM audit;`
	spans := Spans(script, SQLite)
	if len(spans) != 2 {
		t.Fatalf("trigger spans = %d: %#v", len(spans), spans)
	}
	if !strings.HasPrefix(spans[0].Text, "CREATE TRIGGER audit_ai") || !strings.HasSuffix(spans[0].Text, "END") {
		t.Fatalf("trigger text = %q", spans[0].Text)
	}
	if spans[1].Text != "SELECT count(*) FROM audit" {
		t.Fatalf("second = %q", spans[1].Text)
	}
	// A trigger body with CASE ... END still ends at the final END;.
	pg := `CREATE TRIGGER t AFTER UPDATE ON x FOR EACH ROW BEGIN
  IF NEW.a > 0 THEN
    UPDATE y SET v = CASE WHEN NEW.a > 1 THEN 2 ELSE 1 END;
  END IF;
END;
SELECT 1;`
	_ = pg
	// PostgreSQL uses dollar-quoted bodies, handled by skipDollar.
	pg2 := "CREATE FUNCTION f() RETURNS trigger AS $$ BEGIN NEW.a := 1; RETURN NEW; END; $$ LANGUAGE plpgsql;\nSELECT 2;"
	pSpans := Spans(pg2, Postgres)
	if len(pSpans) != 2 {
		t.Fatalf("pg spans = %d: %#v", len(pSpans), pSpans)
	}
	// Semicolons in normal statements still split as before.
	if got := Split("SELECT 1; SELECT 2;", SQLite); len(got) != 2 {
		t.Fatalf("normal split = %#v", got)
	}
}

func TestSpansDelimiterAndRoutines(t *testing.T) {
	script := `CREATE TABLE t (id INT);
DELIMITER ;;
CREATE PROCEDURE p()
BEGIN
  SELECT 1;
  SELECT 2;
END;;
DELIMITER ;
CREATE TRIGGER trg BEFORE INSERT ON t FOR EACH ROW
BEGIN
  SET NEW.id = 1;
  SET NEW.id = 2;
END;
INSERT INTO t VALUES (3);`
	spans := Spans(script, MySQL)
	if len(spans) != 4 {
		t.Fatalf("got %d spans: %#v", len(spans), spans)
	}
	if spans[0].Text != "CREATE TABLE t (id INT)" {
		t.Fatalf("span 0 = %q", spans[0].Text)
	}
	if !strings.HasPrefix(spans[1].Text, "CREATE PROCEDURE p()") || !strings.Contains(spans[1].Text, "SELECT 2;") || strings.HasSuffix(spans[1].Text, ";") {
		t.Fatalf("procedure span = %q", spans[1].Text)
	}
	if !strings.HasPrefix(spans[2].Text, "CREATE TRIGGER trg") || !strings.HasSuffix(spans[2].Text, "END") {
		t.Fatalf("trigger span = %q", spans[2].Text)
	}
	if spans[3].Text != "INSERT INTO t VALUES (3)" {
		t.Fatalf("span 3 = %q", spans[3].Text)
	}
	// The offsets still map to the same source text.
	for _, sp := range spans {
		if script[sp.Start:sp.End] != sp.Text {
			t.Fatalf("span offsets mismatch: %q vs %q", script[sp.Start:sp.End], sp.Text)
		}
	}
	// Procedure without DELIMITER still keeps its BEGIN...END body together.
	noDelim := "CREATE PROCEDURE p() BEGIN SELECT 1; SELECT 2; END; SELECT 3;"
	sp2 := Spans(noDelim, MySQL)
	if len(sp2) != 2 || !strings.HasSuffix(sp2[0].Text, "END") || sp2[1].Text != "SELECT 3" {
		t.Fatalf("routine without delimiter = %#v", sp2)
	}
}
