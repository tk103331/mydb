package database

import (
	"strings"
	"testing"
)

func TestUserAndPrivilegeSQL(t *testing.T) {
	cases := []struct {
		kind           Kind
		name, host, pw string
		want           string
	}{
		{MySQL, "app", "%", "p'w", "CREATE USER 'app'@'%' IDENTIFIED BY 'p''w'"},
		{Postgres, "app", "", "pw", `CREATE USER "app" WITH PASSWORD 'pw'`},
		{SQLServer, "app", "", "", `CREATE USER [app] WITHOUT LOGIN`},
		{Oracle, "app", "", "pw", `CREATE USER "APP" IDENTIFIED BY 'pw'`},
		{ClickHouse, "app", "", "pw", "CREATE USER `app` IDENTIFIED WITH sha256_password BY 'pw'"},
	}
	for _, tc := range cases {
		got, err := CreateUserSQL(tc.kind, tc.name, tc.host, tc.pw)
		if err != nil || got != tc.want {
			t.Errorf("%s create: %q %v, want %q", tc.kind, got, err, tc.want)
		}
	}
	if _, err := CreateUserSQL(MySQL, "bad\nname", "", ""); err == nil {
		t.Fatal("invalid user name accepted")
	}
	if _, err := CreateUserSQL(Oracle, "app", "", ""); err == nil {
		t.Fatal("Oracle user without password accepted")
	}
	drop, err := DropUserSQL(MySQL, "app", "localhost")
	if err != nil || drop != "DROP USER 'app'@'localhost'" {
		t.Fatalf("mysql drop: %q %v", drop, err)
	}
	drop, err = DropUserSQL(Oracle, "app", "")
	if err != nil || drop != `DROP USER "APP" CASCADE` {
		t.Fatalf("oracle drop: %q %v", drop, err)
	}
	// Grants are quoted and validated per engine.
	g, err := PrivilegeSQL(MySQL, "grant", "select", "table", "db", "users", "app", "localhost")
	if err != nil || g != "GRANT SELECT ON `db`.`users` TO 'app'@'localhost'" {
		t.Fatalf("mysql grant: %q %v", g, err)
	}
	g, err = PrivilegeSQL(Postgres, "grant", "ALL PRIVILEGES", "all_tables", "public", "", "readonly", "")
	if err != nil || g != `GRANT ALL PRIVILEGES ON ALL TABLES IN SCHEMA "public" TO "readonly"` {
		t.Fatalf("pg grant: %q %v", g, err)
	}
	r, err := PrivilegeSQL(SQLServer, "revoke", "UPDATE", "table", "dbo", "orders", "app", "")
	if err != nil || r != `REVOKE UPDATE ON OBJECT::[dbo].[orders] FROM [app]` {
		t.Fatalf("sqlserver revoke: %q %v", r, err)
	}
	g, err = PrivilegeSQL(Oracle, "grant", "SELECT", "table", "hr", "employees", "app", "")
	if err != nil || g != `GRANT SELECT ON "HR"."EMPLOYEES" TO "APP"` {
		t.Fatalf("oracle grant: %q %v", g, err)
	}
	if _, err := PrivilegeSQL(Postgres, "grant", "SELECT; DROP", "table", "public", "users", "u", ""); err == nil || !strings.Contains(err.Error(), "invalid privilege") {
		t.Fatal("privilege injection not rejected")
	}
	if _, err := PrivilegeSQL(Postgres, "grant", "SELECT", "table", "public", "", "u", ""); err == nil {
		t.Fatal("missing table accepted")
	}
	if _, err := CreateUserSQL(SQLite, "app", "", ""); err == nil {
		t.Fatal("SQLite user create should be unsupported")
	}
	pw, err := SetUserPasswordSQL(MySQL, "app", "localhost", "n'ew")
	if err != nil || pw != `ALTER USER 'app'@'localhost' IDENTIFIED BY 'n''ew'` {
		t.Fatalf("mysql password: %q %v", pw, err)
	}
	pw, err = SetUserPasswordSQL(Oracle, "app", "", "pw")
	if err != nil || pw != `ALTER USER "APP" IDENTIFIED BY 'pw'` {
		t.Fatalf("oracle password: %q %v", pw, err)
	}
	if _, err := SetUserPasswordSQL(SQLServer, "app", "", "pw"); err == nil {
		t.Fatal("SQLServer local password change should be unsupported")
	}
}
