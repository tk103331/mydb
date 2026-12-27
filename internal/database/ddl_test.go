package database

import "testing"

func TestTableDDLHelpers(t *testing.T) {
	cases := []struct {
		kind  Kind
		ns    string
		table string
		want  string
	}{
		{SQLite, "main", "users", `DELETE FROM "users"`},
		{Postgres, "public", "users", `TRUNCATE TABLE "public"."users"`},
		{MySQL, "shop", "users", "TRUNCATE TABLE `shop`.`users`"},
		{TiDB, "shop", "users", "TRUNCATE TABLE `shop`.`users`"},
		{CockroachDB, "public", "users", `TRUNCATE TABLE "public"."users"`},
		{SQLServer, "dbo", "users", `TRUNCATE TABLE [dbo].[users]`},
		{Oracle, "HR", "USERS", `TRUNCATE TABLE "HR"."USERS"`},
		{ClickHouse, "default", "events", "TRUNCATE TABLE `default`.`events`"},
	}
	for _, tc := range cases {
		got, err := TruncateTableSQL(tc.kind, tc.ns, tc.table)
		if err != nil || got != tc.want {
			t.Errorf("%s truncate = %q, %v; want %q", tc.kind, got, err, tc.want)
		}
	}
	drop, _ := DropTableSQL(Postgres, "public", "v", true)
	if drop != `DROP VIEW "public"."v"` {
		t.Errorf("drop view = %q", drop)
	}
	drop, _ = DropTableSQL(SQLServer, "dbo", "t", false)
	if drop != `DROP TABLE [dbo].[t]` {
		t.Errorf("drop sqlserver = %q", drop)
	}

	renames := []struct {
		kind Kind
		ns   string
		want string
	}{
		{SQLite, "main", `ALTER TABLE "old" RENAME TO "new"`},
		{Postgres, "public", `ALTER TABLE "public"."old" RENAME TO "new"`},
		{CockroachDB, "public", `ALTER TABLE "public"."old" RENAME TO "new"`},
		{MySQL, "shop", "RENAME TABLE `shop`.`old` TO `shop`.`new`"},
		{TiDB, "shop", "RENAME TABLE `shop`.`old` TO `shop`.`new`"},
		{SQLServer, "dbo", `EXEC sp_rename N'dbo.old', N'new'`},
		{Oracle, "HR", `ALTER TABLE "HR"."old" RENAME TO "new"`},
		{ClickHouse, "default", "ALTER TABLE `default`.`old` RENAME TO `new`"},
	}
	for _, tc := range renames {
		stmts, err := RenameTableSQL(tc.kind, tc.ns, "old", "new")
		if err != nil || len(stmts) != 1 || stmts[0] != tc.want {
			t.Errorf("%s rename = %v, %v; want %q", tc.kind, stmts, err, tc.want)
		}
	}
	if _, err := RenameTableSQL(SQLite, "main", "old", "OLD"); err == nil {
		t.Error("same-name rename should fail")
	}
	if _, err := RenameTableSQL(MongoDB, "", "a", "b"); err == nil {
		t.Error("mongo rename should fail")
	}

	col := ColumnDef{Name: "note", Type: "TEXT", NotNull: true, Default: "'x'"}
	adds := []struct {
		kind Kind
		want string
	}{
		{SQLite, `ALTER TABLE "t" ADD COLUMN "note" TEXT NOT NULL DEFAULT 'x'`},
		{Postgres, `ALTER TABLE "public"."t" ADD COLUMN "note" TEXT NOT NULL DEFAULT 'x'`},
		{MySQL, "ALTER TABLE `shop`.`t` ADD COLUMN `note` TEXT NOT NULL DEFAULT 'x'"},
		{SQLServer, `ALTER TABLE [dbo].[t] ADD [note] TEXT NOT NULL DEFAULT 'x'`},
		{Oracle, `ALTER TABLE "HR"."T" ADD ("note" TEXT NOT NULL DEFAULT 'x')`},
		{ClickHouse, "ALTER TABLE `default`.`t` ADD COLUMN `note` TEXT DEFAULT 'x'"},
	}
	nsFor := map[Kind]string{SQLite: "main", Postgres: "public", MySQL: "shop", TiDB: "shop", SQLServer: "dbo", Oracle: "HR", ClickHouse: "default"}
	for _, tc := range adds {
		tbl := "t"
		if tc.kind == Oracle {
			tbl = "T"
		}
		got, err := AddColumnSQL(tc.kind, nsFor[tc.kind], tbl, col)
		if err != nil || got != tc.want {
			t.Errorf("%s add column = %q, %v; want %q", tc.kind, got, err, tc.want)
		}
	}
	if _, err := AddColumnSQL(SQLite, "main", "t", ColumnDef{Name: "", Type: "TEXT"}); err == nil {
		t.Error("empty column name should fail")
	}
	if _, err := AddColumnSQL(SQLite, "main", "t", ColumnDef{Name: "x"}); err == nil {
		t.Error("empty column type should fail")
	}
	got, err := DropColumnSQL(Postgres, "public", "t", "old")
	if err != nil || got != `ALTER TABLE "public"."t" DROP COLUMN "old"` {
		t.Errorf("drop column = %q, %v", got, err)
	}
	got, err = RenameColumnSQL(SQLServer, "dbo", "t", "a", "b")
	if err != nil || got != `EXEC sp_rename N'dbo.t.a', N'b', N'COLUMN'` {
		t.Errorf("sqlserver rename column = %q, %v", got, err)
	}
	got, err = RenameColumnSQL(SQLite, "main", "t", "a", "b")
	if err != nil || got != `ALTER TABLE "t" RENAME COLUMN "a" TO "b"` {
		t.Errorf("sqlite rename column = %q, %v", got, err)
	}
	if _, err := RenameColumnSQL(TiDB, "shop", "t", "a", "b"); err == nil {
		t.Error("tidb rename column should fail")
	}

	// Index helpers.
	got, err = CreateIndexSQL(Postgres, "public", "orders", "", []string{"user_id", "status"}, false)
	if err != nil || got != `CREATE INDEX "idx_orders_user_id_status" ON "public"."orders" ("user_id", "status")` {
		t.Errorf("pg create index = %q, %v", got, err)
	}
	got, err = CreateIndexSQL(MySQL, "shop", "orders", "uq_email", []string{"email"}, true)
	if err != nil || got != "CREATE UNIQUE INDEX `uq_email` ON `shop`.`orders` (`email`)" {
		t.Errorf("mysql create index = %q, %v", got, err)
	}
	got, err = CreateIndexSQL(SQLServer, "dbo", "orders", "ix_status", []string{"status"}, false)
	if err != nil || got != `CREATE INDEX [ix_status] ON [dbo].[orders] ([status])` {
		t.Errorf("sqlserver create index = %q, %v", got, err)
	}
	got, err = CreateIndexSQL(Oracle, "HR", "ORDERS", "IX_STATUS", []string{"STATUS"}, false)
	if err != nil || got != `CREATE INDEX "HR"."IX_STATUS" ON "HR"."ORDERS" ("STATUS")` {
		t.Errorf("oracle create index = %q, %v", got, err)
	}
	if _, err := CreateIndexSQL(ClickHouse, "default", "t", "x", []string{"a"}, false); err == nil {
		t.Error("clickhouse create index should fail")
	}
	if _, err := CreateIndexSQL(SQLite, "main", "t", "", nil, false); err == nil {
		t.Error("empty index columns should fail")
	}
	drops := []struct {
		kind Kind
		want string
	}{
		{SQLServer, `DROP INDEX [ix] ON [dbo].[t]`},
		{MySQL, "DROP INDEX `ix` ON `shop`.`t`"},
		{TiDB, "DROP INDEX `ix` ON `shop`.`t`"},
		{Postgres, `DROP INDEX "public"."ix"`},
		{SQLite, `DROP INDEX "ix"`},
		{Oracle, `DROP INDEX "HR"."IX"`},
	}
	idxFor := map[Kind]string{SQLServer: "ix", MySQL: "ix", TiDB: "ix", Postgres: "ix", SQLite: "ix", Oracle: "IX"}
	for _, tc := range drops {
		tbl := "t"
		if tc.kind == Oracle {
			tbl = "T"
		}
		got, err := DropIndexSQL(tc.kind, nsFor[tc.kind], tbl, idxFor[tc.kind])
		if err != nil || got != tc.want {
			t.Errorf("%s drop index = %q, %v; want %q", tc.kind, got, err, tc.want)
		}
	}
}
