package sqlutil

import (
	"strings"
	"testing"
)

func TestFormatSelect(t *testing.T) {
	in := "select id, name, count(*) as n from users u left join orders o on o.user_id = u.id where u.active = true and (u.age > 18 or u.role = 'admin') group by id, name order by n desc limit 10;"
	want := `SELECT id, name, count(*) AS n
FROM users u
LEFT JOIN orders o
  ON o.user_id = u.id
WHERE u.active = TRUE
  AND (u.age > 18 OR u.role = 'admin')
GROUP BY id, name
ORDER BY n DESC
LIMIT 10;`
	if got := strings.TrimSpace(Format(in, Postgres)); got != want {
		t.Fatalf("format select:\n%s\n--- want ---\n%s", got, want)
	}
}

func TestFormatPreservesLiteralsAndComments(t *testing.T) {
	in := "select 'a  b', \"weird  col\", `tick  col` from t -- keep this  comment\nwhere x = 'select  from' and y = E'line\\n';"
	got := strings.TrimSpace(Format(in, Postgres))
	for _, want := range []string{"'a  b'", "\"weird  col\"", "`tick  col`", "-- keep this  comment", "'select  from'", "E'line\\n'"} {
		if !strings.Contains(got, want) {
			t.Errorf("output lost %q:\n%s", want, got)
		}
	}
	if !strings.Contains(got, "SELECT 'a  b', \"weird  col\", `tick  col`\nFROM t\n-- keep this  comment\nWHERE x = 'select  from'\n  AND y = E'line\\n';") {
		t.Fatalf("unexpected layout:\n%s", got)
	}
}

func TestFormatCreateTableAndMultiStatement(t *testing.T) {
	in := "create table if not exists users (id integer primary key autoincrement, name varchar(120) not null, email text unique, active boolean default true);insert into users (name, email) values ('Ada', 'ada@example.com');update users set active = false where id = 1;"
	got := strings.TrimSpace(Format(in, SQLite))
	want := `CREATE TABLE IF NOT EXISTS users (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name VARCHAR(120) NOT NULL,
  email TEXT UNIQUE,
  active BOOLEAN DEFAULT TRUE
);
INSERT INTO users (name, email)
VALUES ('Ada', 'ada@example.com');
UPDATE users
SET active = FALSE
WHERE id = 1;`
	if got != want {
		t.Fatalf("format create:\n%s\n--- want ---\n%s", got, want)
	}
}

func TestFormatSubqueryAndDollarQuote(t *testing.T) {
	in := `select u.id, (select count(*) from orders o where o.user_id = u.id) as total from users u where exists (select 1 from flags f where f.user_id = u.id and f.on = TRUE);`
	got := strings.TrimSpace(Format(in, Postgres))
	for _, want := range []string{
		"SELECT u.id, (SELECT count(*) FROM orders o WHERE o.user_id = u.id) AS total",
		"FROM users u",
		"WHERE EXISTS (SELECT 1 FROM flags f WHERE f.user_id = u.id AND f.on = TRUE);",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q:\n%s", want, got)
		}
	}
	fn := "create function f() returns int as $$ begin select 1 from t; end; $$ language plpgsql;"
	fgot := Format(fn, Postgres)
	if !strings.Contains(fgot, "$$ begin select 1 from t; end; $$") {
		t.Fatalf("dollar body changed:\n%s", fgot)
	}
	if !strings.HasPrefix(fgot, "CREATE FUNCTION f() RETURNS INT AS ") {
		t.Fatalf("function header:\n%s", fgot)
	}
	// Empty and comment-only input stay safe.
	if got := Format("  \n", Postgres); got != "" {
		t.Fatalf("empty format = %q", got)
	}
	if got := strings.TrimSpace(Format("-- only a comment\n", Postgres)); got != "-- only a comment" {
		t.Fatalf("comment format = %q", got)
	}
}
