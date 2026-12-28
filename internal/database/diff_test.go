package database

import (
	"strings"
	"testing"
)

func TestDiffTableSchema(t *testing.T) {
	source := &Table{
		Namespace: "db", Name: "users",
		Columns: []Column{
			{Name: "id", Type: "BIGINT", PrimaryKey: true, AutoIncrement: true, Position: 0},
			{Name: "name", Type: "VARCHAR(80)", Nullable: false, Position: 1},
			{Name: "email", Type: "VARCHAR(200)", Nullable: true, Position: 2},
		},
		PrimaryKey: []string{"id"}, PrimaryKeyName: "PRIMARY",
		Indexes:     []Index{{Name: "idx_email", Columns: []string{"email"}, Unique: true}},
		ForeignKeys: []ForeignKey{{Name: "fk_team", Columns: []string{"team_id"}, RefTable: "teams", RefColumns: []string{"id"}, OnDelete: "CASCADE"}},
		Checks:      []CheckConstraint{{Name: "chk_name", Expression: "name <> ''"}},
	}
	target := &Table{
		Namespace: "db2", Name: "users_copy",
		Columns: []Column{
			{Name: "id", Type: "INT", PrimaryKey: true, Position: 0},
			{Name: "name", Type: "VARCHAR(20)", Nullable: true, Position: 1},
			{Name: "legacy", Type: "TEXT", Nullable: true, Position: 2},
		},
		PrimaryKey: []string{"id"},
		Indexes:    []Index{{Name: "idx_old", Columns: []string{"legacy"}}},
	}
	items := DiffTable(MySQL, source, Postgres, "public", "users_copy", target)
	joined := ""
	seen := map[string]bool{}
	for _, it := range items {
		seen[it.Kind+":"+it.Object] = true
		joined += it.Kind + ":" + it.Object + " | " + it.SQL + "\n"
	}
	for _, want := range []string{
		"add_column:column email", "alter_column:column name", "drop_column:column legacy",
		"add_index:index idx_email", "drop_index:index idx_old",
		"add_fk:foreign key fk_team", "add_check:check chk_name",
	} {
		if !seen[want] {
			t.Errorf("missing diff item %q\n%s", want, joined)
		}
	}
	if !strings.Contains(joined, `ALTER TABLE "public"."users_copy" ADD COLUMN "email" VARCHAR(200)`) {
		t.Errorf("add column SQL wrong:\n%s", joined)
	}
	if !strings.Contains(joined, "DROP COLUMN \"legacy\"") {
		t.Errorf("drop column SQL wrong:\n%s", joined)
	}
	foundDestructive := false
	for _, it := range items {
		if it.Kind == "drop_column" && it.Destructive {
			foundDestructive = true
		}
	}
	if !foundDestructive {
		t.Error("drop column should be marked destructive")
	}
	// Missing target: CREATE TABLE + indexes + constraints.
	created := DiffTable(MySQL, source, MySQL, "db", "users_new", nil)
	foundCreate := false
	for _, it := range created {
		if it.Kind == "create_table" && strings.Contains(it.SQL, "CREATE TABLE `db`.`users_new`") && strings.Contains(it.SQL, "AUTO_INCREMENT") {
			foundCreate = true
		}
	}
	if !foundCreate {
		t.Fatalf("create table diff missing: %+v", created)
	}
	if len(created) < 4 {
		t.Fatalf("expected indexes/constraints in create diff: %+v", created)
	}
	// SQLite reports rebuild-required column/constraint changes as manual.
	items = DiffTable(SQLite, source, SQLite, "main", "users_copy", target)
	manual := 0
	for _, it := range items {
		if it.Kind == "manual" {
			manual++
		}
	}
	if manual == 0 {
		t.Fatalf("expected manual items for SQLite ALTER/PK constraints: %+v", items)
	}
}

func TestDiffNamespace(t *testing.T) {
	src := []*Table{
		{Name: "users", Columns: []Column{{Name: "id", Type: "INTEGER", PrimaryKey: true}, {Name: "name", Type: "TEXT"}}, PrimaryKey: []string{"id"}},
		{Name: "grades", Columns: []Column{{Name: "id", Type: "INTEGER", PrimaryKey: true}}},
		{Name: "active_users", IsView: true, DDL: "CREATE VIEW active_users AS SELECT * FROM users"},
	}
	dst := []*Table{
		{Name: "users", Columns: []Column{{Name: "id", Type: "INTEGER", PrimaryKey: true}}},
		{Name: "legacy", Columns: []Column{{Name: "id", Type: "INTEGER"}}},
		{Name: "active_users", IsView: true, DDL: "CREATE VIEW active_users AS SELECT id FROM users"},
	}
	items := DiffNamespace(SQLite, src, SQLite, "main", dst)
	seen := map[string]SchemaDiffItem{}
	for _, it := range items {
		seen[it.Kind+":"+it.Object] = it
	}
	if _, ok := seen["add_column:users.column name"]; !ok {
		t.Fatalf("missing added column diff: %+v", items)
	}
	if it, ok := seen["create_table:grades.table"]; !ok || !strings.Contains(it.SQL, "CREATE TABLE") {
		t.Fatalf("missing create table diff: %+v", items)
	}
	if it, ok := seen["drop_table:table legacy"]; !ok || !it.Destructive {
		t.Fatalf("missing destructive extra table diff: %+v", items)
	}
	if it, ok := seen["manual:view active_users"]; !ok || !strings.Contains(it.Detail, "view definition differs") {
		t.Fatalf("missing view diff: %+v", items)
	}
}
