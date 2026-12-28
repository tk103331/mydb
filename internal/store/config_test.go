package store

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestExportAndParseConfig(t *testing.T) {
	secrets := NewMemorySecrets()
	dir := t.TempDir()
	s, err := Open(dir, secrets)
	if err != nil {
		t.Fatal(err)
	}
	c1, err := s.SaveConnection(Connection{
		Name: "Local SQLite", Kind: "sqlite", File: "/tmp/demo.db", Production: true,
		Password: "db-secret", SSHHost: "jump.example", SSHPort: 22, SSHUser: "ops",
		SSHKeyPath: "/tmp/id_ed25519", SSHPassword: "ssh-secret", SSHPassphrase: "ssh-phrase",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveConnection(Connection{
		Name: "Analytics", Kind: "postgres", Host: "db.local", Port: 5432,
		User: "reader", Database: "app", SSLMode: "require", ReadOnly: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSettings(Settings{Locale: "zh-Hans", Theme: "dark", TablePageSize: 500, SkipConfirm: true}); err != nil {
		t.Fatal(err)
	}

	cfg := s.ExportConfig(false)
	if cfg.Format != ConfigFormat || cfg.Version != ConfigVersion {
		t.Fatalf("config header = %q v%d", cfg.Format, cfg.Version)
	}
	if len(cfg.Connections) != 2 || cfg.Settings == nil || cfg.Settings.Locale != "zh-Hans" {
		t.Fatalf("export config = %+v", cfg)
	}
	if cfg.Connections[0].ID != c1.ID || cfg.Connections[0].Password != "" || cfg.Connections[0].SSHPassword != "" || cfg.Connections[0].SSHPassphrase != "" {
		t.Fatalf("exported secrets = %+v", cfg.Connections[0])
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"db-secret", "ssh-secret", "ssh-phrase"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("export leaked %q: %s", secret, data)
		}
	}
	parsed, err := ParseConfig(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.Connections) != 2 || parsed.Connections[0].Host != "" || parsed.Connections[1].Kind != "postgres" || parsed.Settings == nil || parsed.Settings.TablePageSize != 500 {
		t.Fatalf("parsed = %+v", parsed)
	}
	if parsed.Connections[0].Connection().Production != true || parsed.Connections[1].Connection().ReadOnly != true {
		t.Fatalf("connection flags lost: %+v", parsed.Connections)
	}

	withSecrets := s.ExportConfig(true)
	if withSecrets.Connections[0].Password != "db-secret" || withSecrets.Connections[0].SSHPassword != "ssh-secret" || withSecrets.Connections[0].SSHPassphrase != "ssh-phrase" {
		t.Fatalf("included secrets = %+v", withSecrets.Connections[0])
	}
	rawSecrets, err := json.Marshal(withSecrets)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"password":"db-secret"`, `"sshPassword":"ssh-secret"`, `"sshPassphrase":"ssh-phrase"`} {
		if !strings.Contains(string(rawSecrets), want) {
			t.Fatalf("missing %s in %s", want, rawSecrets)
		}
	}
}

func TestParseConfigVariants(t *testing.T) {
	// Full data file / mydb.json style object.
	full := []byte(`{"connections":[{"id":"a1","name":"Demo","kind":"sqlite","file":"/tmp/a.db"}],"settings":{"theme":"light","locale":"en"}}`)
	cfg, err := ParseConfig(full)
	if err != nil || len(cfg.Connections) != 1 || cfg.Settings == nil || cfg.Settings.Theme != "light" {
		t.Fatalf("full parse cfg=%+v err=%v", cfg, err)
	}
	// Plain array of connections.
	cfg, err = ParseConfig([]byte(`[{"name":"PG","kind":"postgres","host":"db.local","port":5432,"user":"app","database":"app"}]`))
	if err != nil || len(cfg.Connections) != 1 || cfg.Connections[0].Kind != "postgres" {
		t.Fatalf("array parse cfg=%+v err=%v", cfg, err)
	}
	// Single connection object; the common "password" alias is accepted.
	cfg, err = ParseConfig([]byte(`{"name":"Cache","kind":"redis","host":"cache.local","password":"pw"}`))
	if err != nil || len(cfg.Connections) != 1 || cfg.Connections[0].Host != "cache.local" || cfg.Connections[0].Password != "pw" {
		t.Fatalf("single parse cfg=%+v err=%v", cfg, err)
	}
	// BOM tolerated.
	if _, err := ParseConfig(append([]byte{0xEF, 0xBB, 0xBF}, full...)); err != nil {
		t.Fatalf("BOM parse: %v", err)
	}
	// Settings-only object.
	cfg, err = ParseConfig([]byte(`{"settings":{"tablePageSize":100}}`))
	if err != nil || len(cfg.Connections) != 0 || cfg.Settings == nil || cfg.Settings.TablePageSize != 100 {
		t.Fatalf("settings parse cfg=%+v err=%v", cfg, err)
	}
	// Invalid inputs are rejected.
	for _, bad := range []string{
		``, `   `, `[]`, `{}`, `null`, `hello`,
		`{"format":"other","connections":[]}`,
		`{"format":"mydb-config","version":99,"connections":[{"name":"x","kind":"sqlite","file":"/tmp/x"}]}`,
	} {
		if _, err := ParseConfig([]byte(bad)); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}

func TestSaveImportedConnectionPreservesSecrets(t *testing.T) {
	secrets := NewMemorySecrets()
	s, err := Open(t.TempDir(), secrets)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.SaveConnection(Connection{Name: "PG", Kind: "postgres", Host: "old", Port: 5432, User: "app", Database: "app", Password: "keep-me"})
	if err != nil {
		t.Fatal(err)
	}
	// Importing an updated entry without passwords keeps the local secret.
	updated, err := s.SaveImportedConnection(Connection{ID: saved.ID, Name: "PG Updated", Kind: "postgres", Host: "new", Port: 5432, User: "app", Database: "app"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "PG Updated" || updated.Host != "new" || saved.ID != updated.ID {
		t.Fatalf("updated = %+v", updated)
	}
	if got := s.Password(saved.ID); got != "keep-me" {
		t.Fatalf("preserved password = %q", got)
	}
	// A password present in the imported entry replaces it.
	if _, err := s.SaveImportedConnection(Connection{ID: saved.ID, Name: "PG", Kind: "postgres", Host: "new", Port: 5432, User: "app", Database: "app", Password: "new-secret"}); err != nil {
		t.Fatal(err)
	}
	if got := s.Password(saved.ID); got != "new-secret" {
		t.Fatalf("replaced password = %q", got)
	}
	// Ordinary SaveConnection still clears a password when empty.
	if _, err := s.SaveConnection(Connection{ID: saved.ID, Name: "PG", Kind: "postgres", Host: "new", Port: 5432, User: "app", Database: "app"}); err != nil {
		t.Fatal(err)
	}
	if got := s.Password(saved.ID); got != "" {
		t.Fatalf("cleared password = %q", got)
	}
	// A connection without an ID gets a fresh one.
	added, err := s.SaveImportedConnection(Connection{Name: "SQLite", Kind: "sqlite", File: "/tmp/new.db"})
	if err != nil || added.ID == "" || len(s.Connections()) != 2 {
		t.Fatalf("added = %+v err=%v conns=%d", added, err, len(s.Connections()))
	}
}
