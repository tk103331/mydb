package app

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
	"mydb/internal/store"
)

const demoSQL = `
CREATE TABLE users (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  email TEXT UNIQUE,
  age INTEGER,
  active INTEGER NOT NULL DEFAULT 1,
  bio TEXT,
  created_at TEXT DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE orders (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id INTEGER NOT NULL REFERENCES users(id),
  product TEXT NOT NULL,
  quantity INTEGER NOT NULL DEFAULT 1,
  price REAL NOT NULL,
  status TEXT NOT NULL DEFAULT 'pending',
  note TEXT
);
CREATE INDEX idx_orders_user ON orders(user_id);
CREATE VIEW active_users AS SELECT id, name, email, age FROM users WHERE active = 1;
INSERT INTO users (name, email, age, active, bio) VALUES
  ('Ada Lovelace', 'ada@example.com', 36, 1, 'First programmer; wrote the first algorithm intended for a machine.'),
  ('Grace Hopper', 'grace@example.com', 85, 0, NULL),
  ('Alan Turing', 'alan@example.com', 41, 1, 'Mathematician, logician, cryptanalyst.'),
  ('Linus Torvalds', 'linus@example.com', 54, 1, NULL),
  ('Margaret Hamilton', 'margaret@example.com', 87, 1, 'Led the Apollo flight software team.');
INSERT INTO orders (user_id, product, quantity, price, status, note) VALUES
  (1, 'Mechanical Engine Kit', 1, 249.00, 'paid', 'gift wrap'),
  (1, 'Punch Cards (100)', 3, 12.50, 'shipped', NULL),
  (3, 'Enigma Lamp', 1, 89.90, 'pending', 'fragile'),
  (4, 'Kernel Mug', 2, 14.00, 'paid', NULL),
  (5, 'Apollo Patch Set', 5, 6.25, 'shipped', NULL),
  (2, 'Compiler Notes', 1, 19.99, 'cancelled', 'out of stock');
`

// newTestApp creates an app backed by a temporary directory and a seeded
// SQLite database, with background work running synchronously so tests are
// deterministic.
func newTestApp(t *testing.T, withSeed bool) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "demo.db")
	if withSeed {
		sess, err := database.Open(context.Background(), database.Config{Kind: database.SQLite, File: dbPath})
		if err != nil {
			t.Fatal(err)
		}
		if res := sess.Execute(context.Background(), demoSQL, 0); res.Err != nil {
			t.Fatalf("seed: %v", res.Err)
		}
		_ = sess.Close()
	}
	secrets := store.NewMemorySecrets()
	st, err := store.Open(dir, secrets)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := st.SaveConnection(store.Connection{Name: "Demo SQLite", Kind: "sqlite", File: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	a, err := New(Options{
		Dir:     dir,
		Secrets: secrets,
		Version: "0.4.0",
		Async:   func(f func()) { f() },
		Post:    func(f func()) { f() },
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = saved
	a.lang = "en"
	return a, dbPath
}

func saveShot(t *testing.T, name string, view func(*ui.Context), w, h int) {
	t.Helper()
	if os.Getenv("MYDB_SHOTS") == "" {
		return
	}
	img := ui.Render(view, w, h, 1)
	dir := os.Getenv("MYDB_SHOT_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func saveTesterShot(t *testing.T, name string, tt *ui.Tester) {
	t.Helper()
	if os.Getenv("MYDB_SHOTS") == "" {
		return
	}
	dir := os.Getenv("MYDB_SHOT_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestWelcomeAndConnect(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	saveShot(t, "01-welcome", a.view, 1360, 860)
	if !tt.HasText("Welcome to MyDB") {
		t.Fatalf("welcome missing; texts: %v", tt.Texts())
	}
	if !tt.HasText("Demo SQLite") {
		t.Fatalf("connection missing")
	}
	// Connect the selected connection synchronously.
	a.connect(a.selected())
	tt.Frame()
	if a.selected().status != ConnReady {
		t.Fatalf("status = %v, err = %s", a.selected().status, a.selected().errMsg)
	}
	if !tt.HasText("users") {
		t.Fatalf("schema tree missing tables; texts: %v", tt.Texts())
	}
	saveShot(t, "02-connected", a.view, 1360, 860)
}

func TestNewQueryRunAndResults(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())
	tab := a.newQueryTabWithSQL(a.selectedConn, "SELECT id, name, email, age, active, bio FROM users ORDER BY id;")
	tt.Frame()
	saveShot(t, "03-query-editor", a.view, 1360, 860)
	a.runActiveQuery()
	tt.Frame()
	if tab.Query.running {
		t.Fatal("query should have finished synchronously")
	}
	if tab.Query.exec == nil || tab.Query.exec.Err != nil {
		t.Fatalf("exec = %+v", tab.Query.exec)
	}
	if got := len(tab.Query.grid.res.Rows); got != 5 {
		t.Fatalf("rows = %d", got)
	}
	if !tt.HasText("Ada Lovelace") || !tt.HasText("5 rows") {
		t.Fatalf("results missing; texts: %v", tt.Texts())
	}
	saveShot(t, "04-query-results", a.view, 1360, 860)

	// A second run with a table-returning INSERT ... RETURNING and error.
	tab.Query.ed.Buffer.Reset("INSERT INTO users (name, email, age) VALUES ('Test User', 'test@example.com', 30) RETURNING id, name;")
	a.runActiveQuery()
	tt.Frame()
	if tab.Query.exec.Err != nil {
		t.Fatalf("returning failed: %v", tab.Query.exec.Err)
	}
	if !tt.HasText("Test User") {
		t.Fatalf("returning row missing; texts: %v", tt.Texts())
	}

	// Error display.
	tab.Query.ed.Buffer.Reset("SELECT * FROM missing_table;")
	a.runActiveQuery()
	tt.Frame()
	if tab.Query.exec.Err == nil {
		t.Fatal("expected error")
	}
	if !tt.HasText("no such table: missing_table") {
		t.Fatalf("error text missing; texts: %v", tt.Texts())
	}
	saveShot(t, "05-query-error", a.view, 1360, 860)
}

func applyStaged(t *testing.T, a *App, tab *Tab) {
	t.Helper()
	a.openChangePreview(tab)
	if a.changePreview == nil {
		t.Fatal("change preview not opened")
	}
	a.applyChanges(a.changePreview)
	if tab.Table.pending() != 0 || a.changePreview != nil {
		t.Fatalf("staged changes not applied: %s", func() string {
			if a.changePreview != nil {
				return a.changePreview.err
			}
			return ""
		}())
	}
}

func TestTableDataEditFlow(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())
	tab := a.openTableTab(a.selectedConn, "main", "users")
	tt.Frame()
	if tab.Table.rows == nil || len(tab.Table.rows.Rows) != 5 {
		t.Fatalf("table rows = %+v", tab.Table.rows)
	}
	if !tt.HasText("Ada Lovelace") || !tt.HasText("1–5 of 5") {
		t.Fatalf("data view texts missing: %v", tt.Texts())
	}
	saveShot(t, "06-table-data", a.view, 1360, 860)

	// Edit a cell through the modal.
	a.openCellEdit(tab, 0, 1) // name of Ada
	tt.Frame()
	if a.cellEdit == nil {
		t.Fatal("cell edit modal not opened")
	}
	saveShot(t, "07-cell-edit", a.view, 1360, 860)
	a.cellEdit.text = "Ada Byron"
	a.saveCellEdit(a.cellEdit)
	tt.Frame()
	if a.cellEdit != nil {
		t.Fatalf("cell edit should have closed: %s", a.cellEdit.errMsg)
	}
	applyStaged(t, a, tab)
	if tab.Table.rows == nil || len(tab.Table.rows.Rows) != 5 {
		t.Fatal("table did not reload")
	}
	// Check the database directly.
	conn := a.selected()
	got, err := conn.sess.Query(context.Background(), "SELECT name FROM users WHERE id = 1")
	if err != nil || got.Rows[0][0].Text != "Ada Byron" {
		t.Fatalf("updated value = %+v, %v", got, err)
	}

	// Add a row through the modal.
	a.openRowAdd(tab)
	tt.Frame()
	if a.rowAdd == nil {
		t.Fatal("row add modal not opened")
	}
	saveShot(t, "08a-add-row", a.view, 1360, 860)
	a.rowAdd.vals[1] = "New Person" // name (id is index 0 auto)
	a.saveRowAdd(a.rowAdd)
	tt.Frame()
	if a.rowAdd != nil {
		t.Fatalf("row add should have closed: %s", a.rowAdd.errMsg)
	}
	applyStaged(t, a, tab)
	got, err = conn.sess.Query(context.Background(), "SELECT COUNT(*) FROM users")
	if err != nil || got.Rows[0][0].Text != "6" {
		t.Fatalf("count after insert = %+v, %v", got, err)
	}
	saveShot(t, "08-table-after-add", a.view, 1360, 860)

	// Delete the first row via the confirm alert.
	tab.Table.grid.row = 0
	tab.Table.grid.rows.Clear()
	tab.Table.grid.rows.Add(0)
	tt.Frame()
	a.askDeleteRows(tab)
	tt.Frame()
	if tab.Table.pending() == 0 {
		t.Fatal("delete was not staged")
	}
	applyStaged(t, a, tab)
	tt.Frame()
	got, err = conn.sess.Query(context.Background(), "SELECT COUNT(*) FROM users")
	if err != nil || got.Rows[0][0].Text != "5" {
		t.Fatalf("count after delete = %+v, %v", got, err)
	}

	// Structure view with DDL.
	tab.Table.subview = 1
	a.loadDDL(tab)
	tt.Frame()
	if !tt.HasText("created_at") || !tt.HasText("DDL") {
		t.Fatalf("structure texts missing: %v", tt.Texts())
	}
	saveShot(t, "10-table-structure", a.view, 1360, 860)
}

func TestConnectionDialogAndHistory(t *testing.T) {
	a, dbPath := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	saveShot(t, "11-dialogs", a.view, 1360, 860)

	// New connection validation and save.
	a.openConnDialog("")
	tt.Frame()
	if a.connDlg == nil {
		t.Fatal("connection dialog not opened")
	}
	a.connDlg.conn.Kind = "sqlite"
	a.connDlg.conn.File = dbPath
	a.connDlg.conn.Name = "Second"
	a.saveConnDialog(a.connDlg)
	tt.Frame()
	if a.connDlg != nil {
		t.Fatalf("dialog should close: %s", a.connDlg.errMsg)
	}
	if len(a.order) != 2 {
		t.Fatalf("connections = %d", len(a.order))
	}
	if a.selected().cfg.Name != "Second" || a.selected().status != ConnReady {
		t.Fatalf("new connection not selected/connected: %+v", a.selected())
	}
	saveShot(t, "12-connected-second", a.view, 1360, 860)

	// Test a bad connection shows an error.
	a.openConnDialog("")
	tt.Frame()
	a.connDlg.conn.Kind = "postgres"
	a.connDlg.kindLabel = "PostgreSQL"
	a.connDlg.conn.Host = "127.0.0.1"
	a.connDlg.portStr = "1"
	a.connDlg.conn.User = "nobody"
	a.connDlg.conn.Database = "nope"
	a.connDlg.conn.Password = ""
	a.testConnDialog(a.connDlg)
	tt.Frame()
	if a.connDlg == nil || a.connDlg.testOK || a.connDlg.testMsg == "" {
		t.Fatalf("expected failed test message, got %+v", a.connDlg)
	}
	saveShot(t, "13-connection-error", a.view, 1360, 860)
	a.connDlg = nil

	// Run a query to record history, then open the history dialog.
	a.connect(a.conns[a.order[0]])
	tab := a.newQueryTabWithSQL(a.order[0], "SELECT name, email FROM users WHERE active = 1;")
	tt.Frame()
	a.runActiveQuery()
	tt.Frame()
	a.openHistory()
	tt.Frame()
	if !a.historyOpen || len(a.store.History()) != 1 {
		t.Fatalf("history = %d", len(a.store.History()))
	}
	if !tt.HasText("Query History") {
		t.Fatalf("history dialog missing")
	}
	saveShot(t, "14-history", a.view, 1360, 860)
	// Click the first history entry to open it in a new tab.
	a.openHistoryEntry(a.store.History()[0])
	tt.Frame()
	if len(a.tabs) != 2 || a.activeTabRef().Query == nil {
		t.Fatalf("history entry did not open a tab")
	}
	_ = tab
}

func TestDestructiveGuard(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())
	tab := a.newQueryTabWithSQL(a.selectedConn, "DELETE FROM users;")
	tt.Frame()
	a.runActiveQuery()
	tt.Frame()
	if a.confirm == nil {
		t.Fatal("expected destructive confirmation")
	}
	if tab.Query.exec != nil {
		t.Fatal("query ran before confirmation")
	}
	saveShot(t, "15-destructive-confirm", a.view, 1360, 860)
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()
	if tab.Query.exec == nil || tab.Query.exec.Err != nil {
		t.Fatalf("query did not run after confirm: %+v", tab.Query.exec)
	}
	got, _ := a.selected().sess.Query(context.Background(), "SELECT COUNT(*) FROM users")
	if got.Rows[0][0].Text != "0" {
		t.Fatalf("users left = %s", got.Rows[0][0].Text)
	}
}

func TestLanguageSwitch(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	if a.lang != "zh" {
		t.Fatalf("lang = %s", a.lang)
	}
	if !tt.HasText("欢迎使用 MyDB") || !tt.HasText("连接") {
		t.Fatalf("zh texts missing: %v", tt.Texts())
	}
	saveTesterShot(t, "16-zh-welcome", tt)
	a.connect(a.selected())
	a.openTableTab(a.selectedConn, "main", "users")
	tt.Frame()
	saveTesterShot(t, "17-zh-table", tt)
	a.openRowAdd(a.tabs[0])
	tt.Frame()
	saveTesterShot(t, "18-zh-add-row", tt)
}

func TestDarkThemeShots(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTesterWith(a.view, 1360, 860, ui.TesterOptions{Dark: true})
	a.connect(a.selected())
	a.newQueryTabWithSQL(a.selectedConn, "SELECT id, name, email, age, active, bio FROM users ORDER BY id;")
	tt.Frame()
	a.runActiveQuery()
	tt.Frame()
	saveTesterShot(t, "20-dark-query", tt)
	tab := a.openTableTab(a.selectedConn, "main", "orders")
	tt.Frame()
	saveTesterShot(t, "21-dark-table", tt)
	a.openRowAdd(tab)
	tt.Frame()
	saveTesterShot(t, "22-dark-add-row", tt)
}
