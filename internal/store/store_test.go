package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSnippetPersistenceAndRollback(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, NewMemorySecrets())
	if err != nil {
		t.Fatal(err)
	}
	if s.SaveSnippet(Snippet{Name: "  ", SQL: "SELECT 1"}) == nil || s.SaveSnippet(Snippet{Name: "test", SQL: " \n"}) == nil {
		t.Fatal("blank snippet accepted")
	}
	if err := s.SaveSnippet(Snippet{Name: "  report  ", SQL: "SELECT 1", ConnectionID: "local"}); err != nil {
		t.Fatal(err)
	}
	items := s.Snippets()
	items[0].SQL = "SELECT 2"
	if s.Snippets()[0].SQL != "SELECT 1" || items[0].Name != "report" || items[0].ID == "" {
		t.Fatal(items)
	}
	if err := s.SaveSnippet(items[0]); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearHistory(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir, NewMemorySecrets())
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Snippets(); len(got) != 1 || got[0] != items[0] {
		t.Fatalf("reopened: %+v", got)
	}
	path := s.path
	s.path = filepath.Join(path, "impossible")
	if s.DeleteSnippet(items[0].ID) == nil || s.SaveSnippet(Snippet{Name: "another", SQL: "SELECT 3"}) == nil {
		t.Fatal("write unexpectedly succeeded")
	}
	if got := s.Snippets(); len(got) != 1 || got[0] != items[0] {
		t.Fatalf("rollback: %+v", got)
	}
	s.path = path
	if err := s.DeleteSnippet(items[0].ID); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir, NewMemorySecrets())
	if err != nil || len(s.Snippets()) != 0 {
		t.Fatal("delete failed", err)
	}
}

func TestStorePersistenceAndSecrets(t *testing.T) {
	dir := t.TempDir()
	secrets := NewMemorySecrets()
	s, err := Open(dir, secrets)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Connections()) != 0 {
		t.Fatalf("new store has connections")
	}
	c, err := s.SaveConnection(Connection{Name: "Local", Kind: "sqlite", File: "/tmp/a.db", Password: "s3cret"})
	if err != nil {
		t.Fatal(err)
	}
	if c.ID == "" || c.Name != "Local" {
		t.Fatalf("saved = %+v", c)
	}
	// The JSON file must never hold the password.
	raw, err := os.ReadFile(filepath.Join(dir, fileName))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "s3cret") {
		t.Fatalf("password leaked into data file: %s", raw)
	}
	var df dataFile
	if err := json.Unmarshal(raw, &df); err != nil {
		t.Fatal(err)
	}
	if len(df.Connections) != 1 || df.Connections[0].Password != "" {
		t.Fatalf("data file connections = %+v", df.Connections)
	}

	// Reloading returns the connection; passwords come from secrets on demand.
	s2, err := Open(dir, secrets)
	if err != nil {
		t.Fatal(err)
	}
	conns := s2.Connections()
	if len(conns) != 1 || conns[0].ID != c.ID || conns[0].Password != "" {
		t.Fatalf("reloaded = %+v", conns)
	}
	if pw := s2.Password(c.ID); pw != "s3cret" {
		t.Fatalf("password = %q", pw)
	}

	// Updating without a password clears the stored one.
	c.Name = "Local 2"
	c.Password = ""
	if _, err := s2.SaveConnection(c); err != nil {
		t.Fatal(err)
	}
	if pw := s2.Password(c.ID); pw != "" {
		t.Fatalf("password after clear = %q", pw)
	}
	if got, _ := s2.Connection(c.ID); got.Name != "Local 2" {
		t.Fatalf("updated name = %q", got.Name)
	}

	// Name defaults from the file for SQLite.
	c2, err := s2.SaveConnection(Connection{Kind: "sqlite", File: "/data/shop.sqlite"})
	if err != nil || c2.Name != "shop" || c2.ID == c.ID {
		t.Fatalf("default name = %+v, %v", c2, err)
	}

	if err := s2.DeleteConnection(c.ID); err != nil {
		t.Fatal(err)
	}
	if len(s2.Connections()) != 1 {
		t.Fatalf("after delete = %+v", s2.Connections())
	}
	if pw := s2.Password(c.ID); pw != "" {
		t.Fatalf("secret not deleted: %q", pw)
	}
}

func TestHistoryAndSettings(t *testing.T) {
	s, _ := Open(t.TempDir(), NewMemorySecrets())
	for i := 0; i < maxHistory+5; i++ {
		s.AddHistory(HistoryEntry{ConnectionID: "c1", SQL: "SELECT 1", Success: true, Rows: 1})
	}
	h := s.History()
	if len(h) != maxHistory {
		t.Fatalf("history len = %d", len(h))
	}
	if h[0].ID == "" || h[0].At.IsZero() {
		t.Fatalf("entry not filled: %+v", h[0])
	}
	if err := s.DeleteHistory(h[0].ID); err != nil {
		t.Fatal(err)
	}
	if len(s.History()) != maxHistory-1 {
		t.Fatalf("after delete = %d", len(s.History()))
	}
	if err := s.ClearHistory(); err != nil || len(s.History()) != 0 {
		t.Fatalf("clear: %v, %d", err, len(s.History()))
	}
	if err := s.SaveSettings(Settings{SidebarWidth: 280, ResultPercent: 42, Locale: "zh-Hans"}); err != nil {
		t.Fatal(err)
	}
	if got := s.Settings(); got.SidebarWidth != 280 || got.ResultPercent != 42 || got.Locale != "zh-Hans" {
		t.Fatalf("settings = %+v", got)
	}
}

func TestFileSecrets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.json")
	f := NewFileSecrets(path)
	if err := f.Set("k", "v"); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.Get("k"); got != "v" {
		t.Fatalf("got %q", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Errorf("secrets file mode = %v, want owner-only", info.Mode().Perm())
	}
	if err := f.Delete("k"); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.Get("k"); got != "" {
		t.Fatalf("after delete %q", got)
	}
}

func TestCorruptFileIsMovedAside(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, fileName), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, NewMemorySecrets())
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Connections()) != 0 {
		t.Fatal("expected empty store")
	}
	if _, err := os.Stat(filepath.Join(dir, fileName+".bak")); err != nil {
		t.Fatalf("backup missing: %v", err)
	}
}

func TestStoreSSHSecrets(t *testing.T) {
	dir := t.TempDir()
	secrets := NewMemorySecrets()
	s, err := Open(dir, secrets)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.SaveConnection(Connection{
		Name: "Tunneled", Kind: "postgres", Host: "db.internal", Port: 5432, User: "dbuser", Database: "app",
		Password: "dbsecret1", SSHHost: "bastion.example.com", SSHPort: 2222, SSHUser: "jump",
		SSHPassword: "sshsecret2", SSHKeyPath: "/keys/id_ed25519", SSHPassphrase: "keysecret3",
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, fileName))
	for _, secret := range []string{"dbsecret1", "sshsecret2", "keysecret3"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("secret %q leaked into data file: %s", secret, raw)
		}
	}
	for _, want := range []string{"bastion.example.com", "/keys/id_ed25519", `"sshPort": 2222`} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("non-secret SSH field %q missing from data file: %s", want, raw)
		}
	}
	// Reloaded connections carry no secrets; the store returns each on demand.
	s2, err := Open(dir, secrets)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := s2.Connection(c.ID)
	if !ok {
		t.Fatal("connection missing after reload")
	}
	if got.Password != "" || got.SSHPassword != "" || got.SSHPassphrase != "" {
		t.Fatalf("secrets leaked into Connection: %+v", got)
	}
	if got.SSHHost != "bastion.example.com" || got.SSHPort != 2222 || got.SSHUser != "jump" || got.SSHKeyPath != "/keys/id_ed25519" {
		t.Fatalf("SSH fields = %+v", got)
	}
	if s2.Password(c.ID) != "dbsecret1" || s2.SSHPassword(c.ID) != "sshsecret2" || s2.SSHPassphrase(c.ID) != "keysecret3" {
		t.Fatalf("secrets = %q %q %q", s2.Password(c.ID), s2.SSHPassword(c.ID), s2.SSHPassphrase(c.ID))
	}
	// Updating with empty SSH secrets clears them, leaving the database
	// password alone.
	got.Password = s2.Password(c.ID) // the edit dialog fills secrets in before saving
	got.SSHPassword = ""
	got.SSHPassphrase = ""
	if _, err := s2.SaveConnection(got); err != nil {
		t.Fatal(err)
	}
	if s2.SSHPassword(c.ID) != "" || s2.SSHPassphrase(c.ID) != "" {
		t.Fatalf("SSH secrets not cleared: %q %q", s2.SSHPassword(c.ID), s2.SSHPassphrase(c.ID))
	}
	if s2.Password(c.ID) != "dbsecret1" {
		t.Fatalf("db password changed: %q", s2.Password(c.ID))
	}
	if err := s2.DeleteConnection(c.ID); err != nil {
		t.Fatal(err)
	}
	if s2.Password(c.ID) != "" || s2.SSHPassword(c.ID) != "" {
		t.Fatal("secrets not deleted with the connection")
	}
}

func TestSessionPersistence(t *testing.T) {
	dir := t.TempDir()
	secrets := NewMemorySecrets()
	s, _ := Open(dir, secrets)
	if got := s.Session(); len(got.Tabs) != 0 || got.Active != -1 {
		t.Fatalf("new store session = %+v", got)
	}
	sess := SessionState{
		Tabs: []TabState{
			{Kind: "query", ConnectionID: "c1", Title: "Query 1", SQL: "SELECT 1;", FilePath: "/tmp/a.sql"},
			{Kind: "table", ConnectionID: "c1", Title: "users", Namespace: "main", Table: "users", Subview: 1},
			{Kind: "redis", ConnectionID: "c2", Title: "user:1", Key: "user:1"},
			{Kind: "redis-console", ConnectionID: "c2", Title: "Redis Console 2", SQL: "GET user:1"},
		},
		Active:     2,
		QuerySeq:   5,
		ConsoleSeq: 2,
	}
	if err := s.SaveSession(sess); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(dir, secrets)
	if err != nil {
		t.Fatal(err)
	}
	got := s2.Session()
	if len(got.Tabs) != 4 || got.Active != 2 || got.QuerySeq != 5 || got.ConsoleSeq != 2 {
		t.Fatalf("reloaded session = %+v", got)
	}
	if got.Tabs[0].SQL != "SELECT 1;" || got.Tabs[0].FilePath != "/tmp/a.sql" || got.Tabs[1].Subview != 1 || got.Tabs[3].Kind != "redis-console" || got.Tabs[3].SQL != "GET user:1" {
		t.Fatalf("reloaded tabs = %+v", got.Tabs)
	}
	// The returned slice is a copy: mutating it does not change the store.
	got.Tabs[0].SQL = "changed"
	if s2.Session().Tabs[0].SQL != "SELECT 1;" {
		t.Fatal("Session() did not copy tabs")
	}
	if err := s2.SaveSession(SessionState{Active: -1}); err != nil {
		t.Fatal(err)
	}
	if got := s2.Session(); len(got.Tabs) != 0 || got.Active != -1 {
		t.Fatalf("cleared session = %+v", got)
	}
}
