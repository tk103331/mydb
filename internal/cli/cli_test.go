package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mydb/internal/database"
	"mydb/internal/store"
)

func seedCLIStore(t *testing.T) (dir string, secrets *store.MemorySecrets, conn store.Connection) {
	t.Helper()
	dir = t.TempDir()
	dbPath := filepath.Join(dir, "app.db")
	sess, err := database.Open(context.Background(), database.Config{Kind: database.SQLite, File: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	res := sess.Execute(context.Background(), `CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT NOT NULL, age INTEGER CHECK(age >= 0));
		CREATE TABLE notes (id INTEGER PRIMARY KEY, user_id INTEGER REFERENCES users(id), body TEXT);
		INSERT INTO users(name, age) VALUES ('Ada',36),('Grace',85);
		INSERT INTO notes(user_id, body) VALUES (1,'hello');`, 0)
	_ = sess.Close()
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	secrets = store.NewMemorySecrets()
	st, err := store.Open(dir, secrets)
	if err != nil {
		t.Fatal(err)
	}
	conn, err = st.SaveConnection(store.Connection{Name: "Demo SQLite", Kind: "sqlite", File: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	return dir, secrets, conn
}

func runCLI(dir string, secrets store.SecretStore, stdin string, args ...string) (string, string, int) {
	var out, errBuf bytes.Buffer
	code := Run(args, Options{Dir: dir, Secrets: secrets, Version: "1.2.3", In: strings.NewReader(stdin), Out: &out, Err: &errBuf})
	return out.String(), errBuf.String(), code
}

func TestCLIQuerySchemaAndDump(t *testing.T) {
	dir, secrets, conn := seedCLIStore(t)
	out, _, code := runCLI(dir, secrets, "", "version")
	if code != 0 || !strings.Contains(out, "MyDB 1.2.3") {
		t.Fatalf("version: %q %d", out, code)
	}
	out, _, code = runCLI(dir, secrets, "", "connections", "--json")
	if code != 0 || !strings.Contains(out, conn.ID) || strings.Contains(out, "password") {
		t.Fatalf("connections: %q %d", out, code)
	}
	out, _, code = runCLI(dir, secrets, "", "schema", "Demo SQLite", "--json")
	if code != 0 {
		t.Fatalf("schema code %d", code)
	}
	var schema struct {
		Namespaces []database.Namespace               `json:"namespaces"`
		Objects    map[string][]database.SchemaObject `json:"objects"`
	}
	if err := json.Unmarshal([]byte(out), &schema); err != nil {
		t.Fatal(err)
	}
	var notes *database.Table
	for _, tb := range schema.Namespaces[0].Tables {
		if tb.Name == "notes" {
			notes = tb
		}
	}
	if notes == nil || len(notes.ForeignKeys) != 1 || notes.ForeignKeys[0].RefTable != "users" {
		t.Fatalf("schema constraints missing: %+v", notes)
	}
	// Query via flag and stdin, in JSON and CSV formats.
	out, _, code = runCLI(dir, secrets, "", "query", "Demo SQLite", "--sql", "SELECT name, age FROM users ORDER BY id", "--format", "json")
	if code != 0 || !strings.Contains(out, `"Ada"`) || !strings.Contains(out, `"36"`) {
		t.Fatalf("query json: %q code=%d", out, code)
	}
	out, _, code = runCLI(dir, secrets, "SELECT COUNT(*) AS n FROM users", "query", conn.ID, "--format", "csv")
	if code != 0 || strings.TrimSpace(out) != "n\n2" {
		t.Fatalf("query csv stdin: %q code=%d", out, code)
	}
	// Non-read-only SQL requires --write.
	_, errOut, code := runCLI(dir, secrets, "", "query", "Demo SQLite", "--sql", "UPDATE users SET age=37 WHERE id=1")
	if code == 0 || !strings.Contains(errOut, "--write") {
		t.Fatalf("write guard: %q %d", errOut, code)
	}
	out, _, code = runCLI(dir, secrets, "", "query", "Demo SQLite", "--sql", "UPDATE users SET age=37 WHERE id=1", "--write")
	if code != 0 || !strings.Contains(out, "1 row(s) affected") {
		t.Fatalf("write query: %q %d", out, code)
	}
	// Read-only connection blocks even with --write, but allows SELECT.
	st, _ := store.Open(dir, secrets)
	conn.ReadOnly = true
	conn.Name = "Read Only"
	if _, err := st.SaveConnection(conn); err != nil {
		t.Fatal(err)
	}
	_, errOut, code = runCLI(dir, secrets, "", "query", "Read Only", "--sql", "DELETE FROM users WHERE id=1", "--write")
	if code == 0 || !strings.Contains(errOut, "read-only") {
		t.Fatalf("read-only guard: %q %d", errOut, code)
	}
	_, _, code = runCLI(dir, secrets, "", "query", "Read Only", "--sql", "SELECT COUNT(*) FROM users")
	if code != 0 {
		t.Fatal("read-only SELECT failed")
	}
	// Dump to file.
	dumpPath := filepath.Join(dir, "backup.sql")
	_, errOut, code = runCLI(dir, secrets, "", "dump", conn.ID, "--out", dumpPath)
	if code != 0 {
		t.Fatalf("dump code %d: %s", code, errOut)
	}
	data, err := os.ReadFile(dumpPath)
	if err != nil || !strings.Contains(string(data), "CREATE TABLE") || !strings.Contains(string(data), "INSERT INTO") {
		t.Fatalf("dump file: %q %v", data, err)
	}
	// Restore the dump into a fresh SQLite database.
	st, _ = store.Open(dir, secrets)
	restorePath := filepath.Join(dir, "restored.db")
	if _, err := st.SaveConnection(store.Connection{Name: "Restored", Kind: "sqlite", File: restorePath}); err != nil {
		t.Fatal(err)
	}
	_, errOut, code = runCLI(dir, secrets, "", "restore", "Restored", "--file", dumpPath)
	if code != 0 || !strings.Contains(errOut, "restored") {
		t.Fatalf("restore: %q code=%d", errOut, code)
	}
	out, _, code = runCLI(dir, secrets, "", "query", "Restored", "--sql", "SELECT COUNT(*) FROM users", "--format", "csv")
	if code != 0 || strings.TrimSpace(out) != "COUNT(*)\n2" {
		t.Fatalf("restored count: %q code=%d", out, code)
	}
}

func TestCLIUnixStyleRejectsUnknownCommand(t *testing.T) {
	dir, secrets, _ := seedCLIStore(t)
	_, errOut, code := runCLI(dir, secrets, "", "no-such-command")
	if code != 2 || !strings.Contains(errOut, "unknown command") {
		t.Fatalf("unknown command: %q %d", errOut, code)
	}
	out, _, code := runCLI(dir, secrets, "", "--help")
	if code != 0 || !strings.Contains(out, "mydb mcp") || !strings.Contains(out, "mydb query") {
		t.Fatalf("help: %q %d", out, code)
	}
}

func TestCLIConfigExportImport(t *testing.T) {
	dir, secrets, _ := seedCLIStore(t)
	st, err := store.Open(dir, secrets)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveConnection(store.Connection{
		Name: "Analytics", Kind: "postgres", Host: "db.local", Port: 5432,
		User: "reader", Database: "app", SSLMode: "disable", Password: "db-secret",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveSettings(store.Settings{Locale: "zh-Hans", Theme: "dark", TablePageSize: 300}); err != nil {
		t.Fatal(err)
	}

	exportBase := filepath.Join(dir, "backup-config")
	out, errOut, code := runCLI(dir, secrets, "", "config", "export", "--out", exportBase)
	if code != 0 || !strings.Contains(out, "Exported 2 connection(s)") {
		t.Fatalf("config export: %q %q code=%d", out, errOut, code)
	}
	exportPath := exportBase + ".json"
	data, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"format": "mydb-config"`) || !strings.Contains(string(data), `"locale": "zh-Hans"`) || strings.Contains(string(data), "db-secret") {
		t.Fatalf("export file = %s", data)
	}
	// Stdout export is valid JSON.
	out, _, code = runCLI(dir, secrets, "", "config", "export")
	if code != 0 {
		t.Fatalf("config export stdout code %d", code)
	}
	cfg, err := store.ParseConfig([]byte(out))
	if err != nil || len(cfg.Connections) != 2 || cfg.Settings == nil || cfg.Settings.Theme != "dark" {
		t.Fatalf("stdout config = %+v err=%v", cfg, err)
	}

	freshDir := t.TempDir()
	freshSecrets := store.NewMemorySecrets()
	out, errOut, code = runCLI(freshDir, freshSecrets, "", "config", "import", exportPath)
	if code != 0 || !strings.Contains(out, "Imported 2 connection(s) and preferences") {
		t.Fatalf("config import: %q %q code=%d", out, errOut, code)
	}
	fresh, err := store.Open(freshDir, freshSecrets)
	if err != nil {
		t.Fatal(err)
	}
	conns := fresh.Connections()
	if len(conns) != 2 {
		t.Fatalf("imported connections = %+v", conns)
	}
	var foundSQLite, foundPG bool
	for _, c := range conns {
		switch c.Kind {
		case "sqlite":
			foundSQLite = c.File != ""
		case "postgres":
			foundPG = c.Host == "db.local" && c.Port == 5432 && c.User == "reader" && c.Database == "app"
			if fresh.Password(c.ID) != "" {
				t.Fatalf("import without password got secret %q", fresh.Password(c.ID))
			}
		}
	}
	if !foundSQLite || !foundPG {
		t.Fatalf("imported connections incomplete: %+v", conns)
	}
	if got := fresh.Settings(); got.Locale != "zh-Hans" || got.Theme != "dark" || got.TablePageSize != 300 {
		t.Fatalf("imported settings = %+v", got)
	}

	// Export with --include-secrets and import into another store.
	secretExport := filepath.Join(t.TempDir(), "with-secrets")
	out, errOut, code = runCLI(dir, secrets, "", "config", "export", "--out", secretExport, "--include-secrets")
	if code != 0 {
		t.Fatalf("secret export: %q %q %d", out, errOut, code)
	}
	secretData, err := os.ReadFile(secretExport + ".json")
	if err != nil || !strings.Contains(string(secretData), `"db-secret"`) {
		t.Fatalf("secret export data = %s err=%v", secretData, err)
	}
	secretDir := t.TempDir()
	secretStore := store.NewMemorySecrets()
	out, errOut, code = runCLI(secretDir, secretStore, "", "config", "import", secretExport+".json")
	if code != 0 {
		t.Fatalf("secret import: %q %q %d", out, errOut, code)
	}
	reopened, _ := store.Open(secretDir, secretStore)
	for _, c := range reopened.Connections() {
		if c.Kind == "postgres" && reopened.Password(c.ID) != "db-secret" {
			t.Fatalf("imported password = %q", reopened.Password(c.ID))
		}
	}

	// Unknown kinds, missing files and unknown subcommands are errors.
	badPath := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(badPath, []byte(`[{"name":"X","kind":"marsdb","host":"x"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, errOut, code = runCLI(freshDir, freshSecrets, "", "config", "import", badPath)
	if code == 0 || !strings.Contains(errOut, "unknown kind") {
		t.Fatalf("bad kind import: %q %d", errOut, code)
	}
	_, errOut, code = runCLI(freshDir, freshSecrets, "", "config", "import", filepath.Join(freshDir, "missing.json"))
	if code == 0 || !strings.Contains(errOut, "no such file") {
		t.Fatalf("missing config: %q %d", errOut, code)
	}
	_, errOut, code = runCLI(freshDir, freshSecrets, "", "config", "bogus")
	if code == 0 || !strings.Contains(errOut, "unknown config command") {
		t.Fatalf("unknown config command: %q %d", errOut, code)
	}
}
