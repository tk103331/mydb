package database

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSQLiteDumpRoundTrip(t *testing.T) {
	ctx := context.Background()
	src, err := Open(ctx, Config{Kind: SQLite, File: filepath.Join(t.TempDir(), "src.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	seed := `
CREATE TABLE users (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  note TEXT,
  score REAL,
  active INTEGER NOT NULL DEFAULT 1,
  avatar BLOB,
  full_name TEXT GENERATED ALWAYS AS (name || '!') STORED
);
CREATE TABLE tags (user_id INTEGER NOT NULL, tag TEXT NOT NULL, PRIMARY KEY (user_id, tag));
CREATE INDEX idx_tags_tag ON tags(tag);
CREATE TRIGGER trg_users_renamed AFTER UPDATE OF name ON users
BEGIN
  UPDATE tags SET tag = tag WHERE 0;
END;
CREATE VIEW active_users AS SELECT id, name FROM users WHERE active = 1;
INSERT INTO users (name, note, score, active, avatar) VALUES
  ('Ada', 'first programmer; said "hello"', 12.5, 1, X'00FF10'),
  ('O''Brien', 'line1
line2	tab \ backslash 中文', NULL, 0, NULL),
  ('Bob', '', 1e-9, 1, X'414243');
INSERT INTO tags (user_id, tag) VALUES (1, 'math'), (1, 'code'), (3, 'ops');
`
	if res := src.Execute(ctx, seed, 0); res.Err != nil {
		t.Fatalf("seed: %v", res.Err)
	}
	// The generated column is hidden from SQLite's table_info, so the dump
	// must learn about it from the columns it actually returns.
	var buf bytes.Buffer
	stats, err := src.DumpSQL(ctx, &buf, DumpOptions{Namespace: "main", IncludeSchema: true, IncludeData: true})
	if err != nil {
		t.Fatalf("dump: %v", err)
	}
	if stats.Tables != 2 || stats.Views != 1 || stats.Rows != 6 || stats.Indexes != 1 || stats.Triggers != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	dump := buf.String()
	for _, want := range []string{"CREATE TABLE users", "CREATE VIEW active_users", "INSERT INTO \"users\"", "X'00ff10'", "O''Brien", "CREATE INDEX idx_tags_tag ON tags(tag)", "CREATE TRIGGER trg_users_renamed"} {
		if !strings.Contains(dump, want) {
			t.Errorf("dump missing %q:\n%s", want, dump)
		}
	}
	if strings.Index(dump, "CREATE INDEX idx_tags_tag") < strings.Index(dump, "CREATE VIEW active_users") {
		t.Errorf("indexes should follow tables, data and views:\n%s", dump)
	}
	if strings.Contains(dump, "full_name") && strings.Contains(dump, "INSERT INTO \"users\" (") && strings.Contains(dump, `"full_name"`) {
		t.Errorf("generated column must not be in INSERT columns:\n%s", dump)
	}

	// Restore into a fresh database and compare.
	dst, err := Open(ctx, Config{Kind: SQLite, File: filepath.Join(t.TempDir(), "dst.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	if res := dst.Execute(ctx, dump, 0); res.Err != nil {
		t.Fatalf("restore failed: %v\n%s", res.Err, dump)
	}
	got, err := dst.Query(ctx, "SELECT id, name, note, score, active, avatar, full_name FROM users ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rows) != 3 {
		t.Fatalf("restored rows = %d", len(got.Rows))
	}
	if got.Rows[0][1].Text != "Ada" || got.Rows[0][2].Text != `first programmer; said "hello"` || got.Rows[0][3].Text != "12.5" || got.Rows[0][6].Text != "Ada!" {
		t.Fatalf("row 0 = %+v", got.Rows[0])
	}
	if !strings.Contains(got.Rows[1][2].Text, "line1\nline2\ttab \\ backslash 中文") || got.Rows[1][1].Text != "O'Brien" {
		t.Fatalf("row 1 = %+v", got.Rows[1])
	}
	if !got.Rows[1][5].Null || got.Rows[0][5].Null {
		t.Fatalf("avatar blob column: %+v %+v", got.Rows[0][5], got.Rows[1][5])
	}
	if b, ok := got.Rows[0][5].Raw.([]byte); !ok || len(b) != 3 || b[0] != 0 || b[1] != 0xff {
		t.Fatalf("avatar bytes = %#v", got.Rows[0][5].Raw)
	}
	nss, err := dst.Inspect(ctx)
	if err != nil || FindTable(nss, "main", "active_users") == nil || FindTable(nss, "main", "tags") == nil {
		t.Fatalf("restored schema = %+v, %v", nss, err)
	}
	extra, err := dst.Query(ctx, `SELECT type, name FROM sqlite_master WHERE type IN ('index','trigger') AND name IN ('idx_tags_tag','trg_users_renamed') ORDER BY type, name`)
	if err != nil || len(extra.Rows) != 2 {
		t.Fatalf("restored extras = %+v, %v", extra, err)
	}
	tags, _ := dst.CountRows(ctx, `"tags"`, "")
	if tags != 3 {
		t.Fatalf("tags = %d", tags)
	}

	// Schema only and data only.
	buf.Reset()
	stats, err = src.DumpSQL(ctx, &buf, DumpOptions{IncludeSchema: true})
	if err != nil || stats.Rows != 0 || !strings.Contains(buf.String(), "CREATE TABLE") || strings.Contains(buf.String(), "INSERT INTO") {
		t.Fatalf("schema-only stats=%+v err=%v", stats, err)
	}
	buf.Reset()
	stats, err = src.DumpSQL(ctx, &buf, DumpOptions{IncludeData: true})
	if err != nil || stats.Rows != 6 || strings.Contains(buf.String(), "CREATE TABLE") || !strings.Contains(buf.String(), "INSERT INTO") {
		t.Fatalf("data-only stats=%+v err=%v", stats, err)
	}
	if _, err := src.DumpSQL(ctx, &buf, DumpOptions{}); err == nil {
		t.Fatal("empty options should fail")
	}
	if _, err := src.DumpSQL(ctx, &buf, DumpOptions{Namespace: "nope", IncludeData: true}); err == nil {
		t.Fatal("unknown namespace should fail")
	}
}

func TestDumpLiterals(t *testing.T) {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	cases := []struct {
		kind Kind
		val  any
		want string
	}{
		{SQLite, "it's", "'it''s'"},
		{Postgres, "it's", "'it''s'"},
		{MySQL, "it's", `'it\'s'`},
		{MariaDB, `a\b`, `'a\\b'`},
		{ClickHouse, "a\nb", `'a\nb'`},
		{SQLite, []byte{0, 0xff}, "X'00ff'"},
		{MySQL, []byte{0, 0xff}, "X'00ff'"},
		{Postgres, []byte{0, 0xff}, `'\x00ff'`},
		{ClickHouse, []byte{0, 0xff}, "unhex('00ff')"},
		{SQLite, []byte("text"), "'text'"},
		{Postgres, true, "TRUE"},
		{MySQL, true, "1"},
		{ClickHouse, false, "0"},
		{SQLite, int64(42), "42"},
		{SQLite, 1.5, "1.5"},
		{SQLite, nil, "NULL"},
		{MySQL, ts, "'2026-01-02 03:04:05'"},
		{Postgres, ts, "'2026-01-02T03:04:05Z'"},
		{ClickHouse, ts, "'2026-01-02 03:04:05'"},
	}
	for _, tc := range cases {
		s := &Session{kind: tc.kind}
		if got := s.dumpLiteral(tc.val); got != tc.want {
			t.Errorf("%s dumpLiteral(%#v) = %q, want %q", tc.kind, tc.val, got, tc.want)
		}
	}
}

func TestFormatInsert(t *testing.T) {
	row := []Value{
		{Text: "1", Raw: int64(1)},
		{Text: "Ada", Raw: "Ada"},
		{Null: true, Text: "NULL"},
		{Text: "0x00ff", Binary: true, Raw: []byte{0, 0xff}},
	}
	got := FormatInsert(SQLite, SQLite.QuoteQualified("main", "users"), []string{"id", "name", "note", "blob"}, row)
	want := `INSERT INTO "users" ("id", "name", "note", "blob") VALUES (1, 'Ada', NULL, X'00ff');`
	if got != want {
		t.Fatalf("sqlite insert = %q, want %q", got, want)
	}
	got = FormatInsert(Postgres, Postgres.QuoteQualified("public", "users"), []string{"id", "name", "blob"}, row[:2:2])
	_ = got
	got = FormatInsert(Postgres, `"public"."users"`, []string{"name", "note", "blob"}, []Value{row[1], row[2], row[3]})
	want = `INSERT INTO "public"."users" ("name", "note", "blob") VALUES ('Ada', NULL, '\x00ff');`
	if got != want {
		t.Fatalf("pg insert = %q, want %q", got, want)
	}
	got = FormatInsert(MySQL, "`shop`.`users`", []string{"name", "note"}, []Value{{Text: "O'Brien", Raw: "O'Brien"}, row[2]})
	want = "INSERT INTO `shop`.`users` (`name`, `note`) VALUES ('O\\'Brien', NULL);"
	if got != want {
		t.Fatalf("mysql insert = %q, want %q", got, want)
	}
}

func TestDumpProgressAndCancel(t *testing.T) {
	ctx := context.Background()
	src, err := Open(ctx, Config{Kind: SQLite, File: filepath.Join(t.TempDir(), "p.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	seed := `CREATE TABLE a (id INTEGER PRIMARY KEY, v TEXT);
INSERT INTO a (v) VALUES ('one'), ('two'), ('three');
CREATE TABLE b (id INTEGER PRIMARY KEY, n INTEGER);
INSERT INTO b (n) VALUES (1), (2);`
	if res := src.Execute(ctx, seed, 0); res.Err != nil {
		t.Fatal(res.Err)
	}
	var events []DumpProgress
	var buf bytes.Buffer
	stats, err := src.DumpSQL(ctx, &buf, DumpOptions{
		IncludeSchema: true, IncludeData: true,
		Progress: func(p DumpProgress) { events = append(events, p) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Rows != 5 || len(events) == 0 {
		t.Fatalf("stats=%+v events=%+v", stats, events)
	}
	sawA, sawB := false, false
	for _, p := range events {
		if p.Table == "a" {
			sawA = true
		}
		if p.Table == "b" {
			sawB = true
		}
		if p.Tables != 2 && p.TablesDone < 2 {
			t.Fatalf("bad progress totals: %+v", p)
		}
	}
	last := events[len(events)-1]
	if !sawA || !sawB || last.TablesDone != 2 || last.Rows != 5 {
		t.Fatalf("progress events = %+v", events)
	}

	// A canceled context stops the dump with context.Canceled.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	buf.Reset()
	if _, err := src.DumpSQL(cctx, &buf, DumpOptions{IncludeSchema: true, IncludeData: true}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled dump err = %v", err)
	}
}
