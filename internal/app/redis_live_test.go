package app

import (
	"context"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/redis/go-redis/v9"

	"mydb/internal/database"
	"mydb/internal/store"
)

// newRedisTestApp builds an app with one Redis connection from MYDB_TEST_REDIS
// redis://[user:password@]host:port[/db]. It skips when the variable is unset.
func newRedisTestApp(t *testing.T) (*App, *database.RedisSession) {
	t.Helper()
	raw := os.Getenv("MYDB_TEST_REDIS")
	if strings.TrimSpace(raw) == "" {
		t.Skip("MYDB_TEST_REDIS not set; skipping live Redis UI test")
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("MYDB_TEST_REDIS: %v", err)
	}
	port, _ := strconv.Atoi(u.Port())
	pw, _ := u.User.Password()
	db := strings.TrimPrefix(u.Path, "/")
	dir := t.TempDir()
	secrets := store.NewMemorySecrets()
	st, err := store.Open(dir, secrets)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := st.SaveConnection(store.Connection{
		Name: "Live Redis", Kind: "redis",
		Host: u.Hostname(), Port: port, User: u.User.Username(), Password: pw, Database: db, SSLMode: "disable",
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = saved
	a, err := New(Options{
		Dir: dir, Secrets: secrets, Version: "0.1.0",
		Async: func(f func()) { f() },
		Post:  func(f func()) { f() },
	})
	if err != nil {
		t.Fatal(err)
	}
	a.lang = "en"
	a.connect(a.selected())
	if a.selected() == nil || a.selected().redis == nil {
		t.Fatalf("redis connection failed: %+v", a.selected())
	}
	sess := a.selected().redis
	if err := sess.Client().FlushDB(context.Background()).Err(); err != nil {
		t.Fatalf("flush test db: %v", err)
	}
	t.Cleanup(func() {
		_ = sess.Client().FlushDB(context.Background()).Err()
	})
	return a, sess
}

func seedRedis(t *testing.T, a *App, sess *database.RedisSession) {
	t.Helper()
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(sess.SetString(ctx, "user:1", "Ada Lovelace"))
	must(sess.Expire(ctx, "user:1", 3600*time.Second))
	must(sess.HashSet(ctx, "user:1:profile", "name", "Ada"))
	must(sess.HashSet(ctx, "user:1:profile", "role", "Engineer"))
	for _, v := range []string{"a", "b", "c"} {
		must(sess.ListPush(ctx, "queue:tags", v))
	}
	must(sess.SetAdd(ctx, "set:flags", "x", "y"))
	must(sess.ZAdd(ctx, "zset:board", 10, "ada"))
	must(sess.ZAdd(ctx, "zset:board", 20, "grace"))
	must(sess.Client().XAdd(ctx, &redis.XAddArgs{Stream: "events:stream", Values: map[string]any{"event": "login", "user": "ada"}}).Err())
	// Reload the key browser so the sidebar shows the seeded keys.
	mov := a.selected()
	a.loadRedisKeys(mov, false)
}

func TestLiveRedisBrowserUI(t *testing.T) {
	a, sess := newRedisTestApp(t)
	ctx := context.Background()
	tt := ui.NewTester(a.view, 1360, 860)
	seedRedis(t, a, sess)
	tt.Frame()
	conn := a.selected()
	if conn.status != ConnReady || !strings.HasPrefix(conn.version, "Redis ") {
		t.Fatalf("status=%v version=%q", conn.status, conn.version)
	}
	if len(conn.redisKeys) != 6 {
		t.Fatalf("keys = %+v", conn.redisKeys)
	}
	if !tt.HasText("user:1") || !tt.HasText("user:1:profile") {
		t.Fatalf("key list missing: %v", tt.Texts())
	}
	saveTesterShot(t, "40-redis-keys", tt)

	// Clicking a key in the sidebar opens its tab.
	if err := tt.Click("user:1"); err != nil {
		t.Fatalf("click key: %v", err)
	}
	tt.Frame()
	tab := a.activeTabRef()
	if tab == nil || tab.Redis == nil || tab.Redis.key != "user:1" {
		t.Fatalf("key tab not opened: %+v", tab)
	}
	rk := tab.Redis
	if rk.info == nil || rk.info.Type != "string" || rk.editText != "Ada Lovelace" {
		t.Fatalf("string info = %+v edit=%q err=%q", rk.info, rk.editText, rk.errMsg)
	}
	if !tt.HasText("12 bytes") || !tt.HasText("STRING") {
		t.Fatalf("string view texts missing: %v", tt.Texts())
	}
	saveTesterShot(t, "41-redis-string", tt)

	// Edit and save the string value.
	rk.editText = "Ada Byron"
	tt.Frame()
	a.saveRedisString(tab)
	tt.Frame()
	if rk.saving {
		t.Fatal("still saving")
	}
	val, err := sess.GetValue(ctx, "user:1", 10)
	if err != nil || val.StringValue.Text != "Ada Byron" || rk.editText != "Ada Byron" {
		t.Fatalf("after save: db=%+v rk=%q err=%v", val, rk.editText, err)
	}

	// TTL modal: validation, set 120s, then remove expiry.
	a.openRedisTTLOp(tab)
	tt.Frame()
	if a.redisOp == nil || a.redisOp.kind != "ttl" || a.redisOp.noExpiry {
		t.Fatalf("ttl op = %+v", a.redisOp)
	}
	saveTesterShot(t, "42-redis-ttl", tt)
	a.redisOp.ttl = "not-a-number"
	a.runRedisOp(a.redisOp)
	if a.redisOp == nil || a.redisOp.errMsg == "" {
		t.Fatal("invalid ttl should show an error in the modal")
	}
	a.redisOp.ttl = "120"
	a.redisOp.errMsg = ""
	a.runRedisOp(a.redisOp)
	tt.Frame()
	if a.redisOp != nil {
		t.Fatalf("ttl op should close: %s", a.redisOp.errMsg)
	}
	if rk.info == nil || rk.info.TTL <= 0 || rk.info.TTL > 120*time.Second {
		t.Fatalf("ttl after set = %+v", rk.info)
	}
	// The sidebar badge was updated in place.
	foundTTL := false
	for _, k := range conn.redisKeys {
		if k.Key == "user:1" && k.TTL > 0 {
			foundTTL = true
		}
	}
	if !foundTTL {
		t.Fatalf("sidebar ttl not updated: %+v", conn.redisKeys)
	}
	a.openRedisTTLOp(tab)
	a.redisOp.noExpiry = true
	a.runRedisOp(a.redisOp)
	tt.Frame()
	if rk.info == nil || rk.info.TTL >= 0 {
		t.Fatalf("ttl after persist = %+v", rk.info)
	}

	// Hash: add, edit, delete fields through the modal state and confirm.
	htab := a.openRedisKeyTab(conn.cfg.ID, "user:1:profile")
	tt.Frame()
	hrk := htab.Redis
	if hrk.info == nil || hrk.info.Type != "hash" || len(hrk.info.Hash) != 2 {
		t.Fatalf("hash info = %+v %q", hrk.info, hrk.errMsg)
	}
	a.openRedisHashAdd(htab)
	tt.Frame()
	if a.redisOp == nil || a.redisOp.kind != "hash-add" {
		t.Fatal("hash add op missing")
	}
	saveTesterShot(t, "43-redis-hash-add", tt)
	a.redisOp.field = "city"
	a.redisOp.value = "London"
	a.runRedisOp(a.redisOp)
	tt.Frame()
	if hrk.info == nil || len(hrk.info.Hash) != 3 || hrk.info.Hash[0].Field != "city" {
		t.Fatalf("hash after add = %+v", hrk.info)
	}
	a.openRedisHashEdit(htab, "role", "Engineer")
	a.redisOp.value = "Principal"
	a.runRedisOp(a.redisOp)
	tt.Frame()
	if hrk.info.Hash[2].Field != "role" || hrk.info.Hash[2].Value != "Principal" {
		t.Fatalf("hash after edit = %+v", hrk.info.Hash)
	}
	tt.Frame()
	saveTesterShot(t, "44-redis-hash", tt)
	// Delete through the toolbar selection + confirm alert.
	hrk.grid.rows.Add(0) // "city"
	tt.Frame()
	if !tt.HasText("Fields (3)") {
		t.Fatalf("hash count missing: %v", tt.Texts())
	}
	a.askDeleteRedisHashFields(htab, []string{"city"})
	tt.Frame()
	if a.confirm == nil {
		t.Fatal("delete fields confirmation missing")
	}
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()
	if hrk.info == nil || len(hrk.info.Hash) != 2 || hrk.info.Hash[0].Field != "name" {
		t.Fatalf("hash after delete = %+v", hrk.info)
	}

	// List: push, edit at index, delete exact index.
	ltab := a.openRedisKeyTab(conn.cfg.ID, "queue:tags")
	tt.Frame()
	lrk := ltab.Redis
	if lrk.info == nil || strings.Join(lrk.info.List, ",") != "a,b,c" {
		t.Fatalf("list info = %+v", lrk.info)
	}
	a.openRedisListAdd(ltab)
	a.redisOp.value = "d"
	a.runRedisOp(a.redisOp)
	tt.Frame()
	a.openRedisListEdit(ltab, 1, "b")
	a.redisOp.value = "B"
	a.runRedisOp(a.redisOp)
	tt.Frame()
	if strings.Join(lrk.info.List, ",") != "a,B,c,d" {
		t.Fatalf("list after push/edit = %v", lrk.info.List)
	}
	a.askDeleteRedisListItems(ltab, []int{1})
	tt.Frame()
	if a.confirm == nil {
		t.Fatal("delete items confirmation missing")
	}
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()
	if strings.Join(lrk.info.List, ",") != "a,c,d" {
		t.Fatalf("list after delete = %v", lrk.info.List)
	}

	// Set: add and remove members.
	sttab := a.openRedisKeyTab(conn.cfg.ID, "set:flags")
	tt.Frame()
	srk := sttab.Redis
	if srk.info == nil || strings.Join(srk.info.Set, ",") != "x,y" {
		t.Fatalf("set info = %+v", srk.info)
	}
	a.openRedisSetAdd(sttab)
	a.redisOp.field = "z"
	a.runRedisOp(a.redisOp)
	tt.Frame()
	if strings.Join(srk.info.Set, ",") != "x,y,z" {
		t.Fatalf("set after add = %v", srk.info.Set)
	}
	a.askDeleteRedisSetMembers(sttab, []string{"y"})
	tt.Frame()
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()
	if strings.Join(srk.info.Set, ",") != "x,z" {
		t.Fatalf("set after delete = %v", srk.info.Set)
	}

	// Sorted set: add with score, edit score, remove member.
	ztab := a.openRedisKeyTab(conn.cfg.ID, "zset:board")
	tt.Frame()
	zrk := ztab.Redis
	if zrk.info == nil || len(zrk.info.ZSet) != 2 || zrk.info.ZSet[0].Member != "ada" {
		t.Fatalf("zset info = %+v", zrk.info)
	}
	a.openRedisZAdd(ztab)
	a.redisOp.field = "linus"
	a.redisOp.score = "bad"
	a.runRedisOp(a.redisOp)
	if a.redisOp == nil || a.redisOp.errMsg == "" {
		t.Fatal("bad score should show an error")
	}
	a.redisOp.score = "15.5"
	a.redisOp.errMsg = ""
	a.runRedisOp(a.redisOp)
	tt.Frame()
	if len(zrk.info.ZSet) != 3 || zrk.info.ZSet[1].Member != "linus" || zrk.info.ZSet[1].Score != 15.5 {
		t.Fatalf("zset after add = %+v", zrk.info.ZSet)
	}
	a.openRedisZEdit(ztab, "ada", 10)
	a.redisOp.score = "30"
	a.runRedisOp(a.redisOp)
	tt.Frame()
	if zrk.info.ZSet[2].Member != "ada" || zrk.info.ZSet[2].Score != 30 {
		t.Fatalf("zset after score edit = %+v", zrk.info.ZSet)
	}
	tt.Frame()
	saveTesterShot(t, "45-redis-zset", tt)
	a.askDeleteRedisZSetMembers(ztab, []string{"linus"})
	tt.Frame()
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()
	if len(zrk.info.ZSet) != 2 {
		t.Fatalf("zset after delete = %+v", zrk.info.ZSet)
	}

	// Stream viewer shows entries and offers adding and deleting them.
	xtab := a.openRedisKeyTab(conn.cfg.ID, "events:stream")
	tt.Frame()
	xrk := xtab.Redis
	if xrk.info == nil || xrk.info.Type != "stream" || len(xrk.info.Stream) != 1 || len(xrk.info.Stream[0].Fields) != 2 {
		t.Fatalf("stream info = %+v", xrk.info)
	}
	if !tt.HasText("Add Entry") || !tt.HasText("event=login, user=ada") || !tt.HasText("Entries (1)") {
		t.Fatalf("stream texts missing: %v", tt.Texts())
	}

	// Deleting a key closes its tab and removes it from the sidebar.
	before := len(a.tabs)
	a.askDeleteRedisKey(conn.cfg.ID, "queue:tags")
	tt.Frame()
	if a.confirm == nil {
		t.Fatal("delete key confirmation missing")
	}
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()
	if len(a.tabs) != before-1 || a.findTab(ltab.ID) != nil {
		t.Fatalf("deleted key tab still open: tabs=%d", len(a.tabs))
	}
	if _, err := sess.GetValue(ctx, "queue:tags", 10); err == nil {
		t.Fatal("key still exists in Redis")
	}
	for _, k := range conn.redisKeys {
		if k.Key == "queue:tags" {
			t.Fatalf("deleted key still listed: %+v", conn.redisKeys)
		}
	}
}

func TestRedisConnectionValidation(t *testing.T) {
	a, _ := newTestApp(t, true)
	dlg := a.seedConnDialog(store.Connection{Name: "Cache", Kind: "redis", Host: "127.0.0.1", Database: "abc"}, "", "")
	if dlg.kindLabel != "Redis" || dlg.portStr != "6379" || dlg.conn.SSLMode != "disable" {
		t.Fatalf("redis seed = %+v", dlg)
	}
	if _, msg := a.validateConn(dlg); msg != a.T("conn_redis_bad_db") {
		t.Fatalf("bad index msg = %q", msg)
	}
	dlg.conn.Database = "3"
	conn, msg := a.validateConn(dlg)
	if msg != "" || conn.Database != "3" || conn.Port != 6379 || conn.Kind != "redis" {
		t.Fatalf("valid redis conn = %+v msg=%q", conn, msg)
	}
	// The connection dialog renders Redis fields.
	tt := ui.NewTester(a.view, 1360, 860)
	a.connDlg = dlg
	tt.Frame()
	if !tt.HasText("Database index") || !tt.HasText("SSL mode") {
		t.Fatalf("redis dialog fields missing: %v", tt.Texts())
	}
	saveTesterShot(t, "46-redis-connection-dialog", tt)
}

func TestLiveRedisCommandConsole(t *testing.T) {
	a, sess := newRedisTestApp(t)
	ctx := context.Background()
	tt := ui.NewTester(a.view, 1360, 860)
	tt.Frame()

	// The sidebar's terminal button opens a Redis command console even
	// though the selected connection is Redis.
	if err := tt.Click("New Redis Command Tab"); err != nil {
		t.Fatalf("click new console: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	tab := a.activeTabRef()
	if tab == nil || tab.RedisCmd == nil || tab.Kind != tabRedisConsole {
		t.Fatalf("console tab not opened: %+v", tab)
	}
	if !tt.HasText("Redis command console") {
		t.Fatalf("empty console hint missing: %v", tt.Texts())
	}
	saveTesterShot(t, "50-redis-console-empty", tt)

	rc := tab.RedisCmd
	rc.text = "# seed data\nSET console:key \"hello world\"\nGET console:key\nHSET console:hash f1 v1 f2 v2\nHGETALL console:hash\nGET\n"
	tt.Frame()
	a.runActiveQuery() // Cmd+Enter dispatches to the console when active
	tt.Frame()
	if rc.running {
		t.Fatal("console still running")
	}
	if len(rc.entries) != 5 {
		t.Fatalf("entries = %d: %+v", len(rc.entries), rc.entries)
	}
	if rc.entries[0].Output != "OK" || rc.entries[0].IsError {
		t.Fatalf("SET output = %+v", rc.entries[0])
	}
	if rc.entries[0].Command != `SET console:key "hello world"` {
		t.Fatalf("echoed command = %q", rc.entries[0].Command)
	}
	if rc.entries[1].Output != "hello world" {
		t.Fatalf("GET output = %+v", rc.entries[1])
	}
	if rc.entries[2].Output != "(integer) 2" {
		t.Fatalf("HSET output = %+v", rc.entries[2])
	}
	if !strings.Contains(rc.entries[3].Output, "f1") || !strings.Contains(rc.entries[3].Output, "v2") || !strings.Contains(rc.entries[3].Output, "1) ") {
		t.Fatalf("HGETALL output = %q", rc.entries[3].Output)
	}
	if !rc.entries[4].IsError || !strings.Contains(rc.entries[4].Output, "arguments") {
		t.Fatalf("bad arity output = %+v", rc.entries[4])
	}
	v, err := sess.GetValue(ctx, "console:key", 10)
	if err != nil || v.StringValue.Text != "hello world" {
		t.Fatalf("redis value after console = %+v, %v", v, err)
	}
	allText := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(allText, "(integer) 2") || !strings.Contains(allText, "hello world") {
		t.Fatalf("console output not rendered: %v", tt.Texts())
	}
	saveTesterShot(t, "51-redis-console-output", tt)

	// A parse error is shown as a failed entry without running anything.
	before := len(rc.entries)
	rc.text = "GET \"unterminated"
	tt.Frame()
	a.runActiveQuery()
	tt.Frame()
	if len(rc.entries) != before+1 || !rc.entries[before].IsError || !strings.Contains(rc.entries[before].Output, "unterminated") {
		t.Fatalf("parse error entry = %+v", rc.entries[len(rc.entries)-1])
	}

	// FLUSHDB asks before running and leaves data alone while confirming.
	rc.text = "FLUSHDB"
	tt.Frame()
	a.runActiveQuery()
	tt.Frame()
	if a.confirm == nil {
		t.Fatal("FLUSHDB should ask for confirmation")
	}
	if _, err := sess.GetValue(ctx, "console:key", 10); err != nil {
		t.Fatal("FLUSHDB ran before confirmation")
	}
	saveTesterShot(t, "52-redis-console-confirm", tt)
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()
	if _, err := sess.GetValue(ctx, "console:key", 10); err == nil {
		t.Fatal("FLUSHDB did not run after confirmation")
	}
	if got := rc.entries[len(rc.entries)-1]; got.Output != "OK" || got.IsError {
		t.Fatalf("FLUSHDB output = %+v", got)
	}

	// The Clear button empties the output.
	if err := tt.Click("Clear"); err != nil {
		t.Fatalf("click Clear: %v", err)
	}
	tt.Frame()
	if len(rc.entries) != 0 || !tt.HasText("Redis command console") {
		t.Fatalf("entries after clear = %d", len(rc.entries))
	}
}

func TestLiveRedisRenameKey(t *testing.T) {
	a, sess := newRedisTestApp(t)
	ctx := context.Background()
	tt := ui.NewTester(a.view, 1360, 860)
	seedRedis(t, a, sess)
	tt.Frame()
	conn := a.selected()

	tab := a.openRedisKeyTab(conn.cfg.ID, "user:1")
	tt.Frame()
	if tab.Redis.info == nil || tab.Redis.info.StringValue.Text != "Ada Lovelace" {
		t.Fatalf("key not loaded: %+v", tab.Redis.info)
	}

	a.openRedisRenameOp(tab)
	tt.Frame()
	op := a.redisOp
	if op == nil || op.kind != "rename" || op.key != "user:1" || op.field != "user:1" || op.tabID != tab.ID {
		t.Fatalf("rename op = %+v", op)
	}
	for _, want := range []string{"Rename Key", "New key name", "The value and its TTL", "Rename"} {
		if !tt.HasText(want) {
			t.Fatalf("rename dialog missing %q: %v", want, tt.Texts())
		}
	}
	saveTesterShot(t, "90-redis-rename-dialog", tt)

	// Validation: empty name, same name.
	op.field = "  "
	a.runRedisOp(op)
	if op.errMsg != a.T("redis_rename_required") || op.saving {
		t.Fatalf("empty name: err=%q", op.errMsg)
	}
	op.field = "user:1"
	a.runRedisOp(op)
	if op.errMsg != a.T("redis_rename_same") || a.redisOp != op {
		t.Fatalf("same name: err=%q op=%v", op.errMsg, a.redisOp)
	}
	tt.Frame()
	if !tt.HasText("same as the current key") {
		t.Fatalf("same-name message missing: %v", tt.Texts())
	}

	// An existing destination is refused and left untouched.
	op.field = "user:1:profile"
	a.runRedisOp(op)
	tt.Frame()
	if a.redisOp != op || !strings.Contains(op.errMsg, "user:1:profile") {
		t.Fatalf("existing destination: op=%v err=%q", a.redisOp, op.errMsg)
	}
	if v, err := sess.GetValue(ctx, "user:1:profile", 10); err != nil || v.Type != "hash" {
		t.Fatalf("destination damaged: %+v %v", v, err)
	}
	if v, err := sess.GetValue(ctx, "user:1", 10); err != nil || v.StringValue.Text != "Ada Lovelace" {
		t.Fatalf("source damaged: %+v %v", v, err)
	}

	// Rename to a fresh name through the dialog button.
	op.field = "user:primary"
	tt.Frame()
	if err := tt.Click("Rename"); err != nil {
		t.Fatalf("click Rename: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if a.redisOp != nil {
		t.Fatalf("dialog still open after rename: %+v", a.redisOp)
	}
	if tab.Redis.key != "user:primary" || tab.Title != "user:primary" {
		t.Fatalf("tab not renamed: key=%q title=%q", tab.Redis.key, tab.Title)
	}
	if tab.Redis.info == nil || tab.Redis.info.StringValue.Text != "Ada Lovelace" {
		t.Fatalf("renamed tab content = %+v", tab.Redis.info)
	}
	if _, err := sess.GetValue(ctx, "user:1", 10); err == nil {
		t.Fatal("old key still exists")
	}
	v, err := sess.GetValue(ctx, "user:primary", 10)
	if err != nil || v.StringValue.Text != "Ada Lovelace" {
		t.Fatalf("renamed value = %+v %v", v, err)
	}
	foundNew, foundOld := false, false
	for _, k := range conn.redisKeys {
		if k.Key == "user:primary" {
			foundNew = true
		}
		if k.Key == "user:1" {
			foundOld = true
		}
	}
	if !foundNew || foundOld {
		t.Fatalf("sidebar keys not updated: %+v", conn.redisKeys)
	}
	if !tt.HasText("Renamed user:1 to user:primary") {
		t.Fatalf("rename toast missing: %v", tt.Texts())
	}
	saveTesterShot(t, "91-redis-renamed", tt)

	// Renaming from the sidebar (no key tab id) updates the open tab too.
	a.openRedisRenameKey(conn.cfg.ID, "user:primary")
	tt.Frame()
	op = a.redisOp
	if op == nil || op.kind != "rename" || op.tabID != "" || op.field != "user:primary" {
		t.Fatalf("sidebar rename op = %+v", op)
	}
	op.field = "user:1"
	tt.Frame()
	if err := tt.Click("Rename"); err != nil {
		t.Fatalf("click Rename (sidebar): %v", err)
	}
	tt.Frame()
	if a.redisOp != nil || tab.Redis.key != "user:1" || tab.Title != "user:1" {
		t.Fatalf("sidebar rename: op=%v key=%q title=%q", a.redisOp, tab.Redis.key, tab.Title)
	}
	if v, err := sess.GetValue(ctx, "user:1", 10); err != nil || v.StringValue.Text != "Ada Lovelace" {
		t.Fatalf("renamed back value = %+v %v", v, err)
	}
}

func TestLiveRedisStreamEdit(t *testing.T) {
	a, sess := newRedisTestApp(t)
	ctx := context.Background()
	tt := ui.NewTester(a.view, 1360, 880)
	seedRedis(t, a, sess)
	tt.Frame()
	conn := a.selected()
	tab := a.openRedisKeyTab(conn.cfg.ID, "events:stream")
	tt.Frame()
	if tab.Redis.info == nil || tab.Redis.info.Type != "stream" || len(tab.Redis.info.Stream) != 1 {
		t.Fatalf("stream info = %+v", tab.Redis.info)
	}

	// Add an entry through the dialog.
	if err := tt.Click("Add Entry"); err != nil {
		t.Fatalf("click Add Entry: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	op := a.redisOp
	if op == nil || op.kind != "stream-add" || op.key != "events:stream" {
		t.Fatalf("stream op = %+v", op)
	}
	for _, want := range []string{"Add Stream Entry", "Fields (one field=value per line)"} {
		if !tt.HasText(want) {
			t.Fatalf("stream dialog missing %q: %v", want, tt.Texts())
		}
	}
	// Validation errors stay in the dialog.
	op.value = "not-a-pair"
	a.runRedisOp(op)
	if op.errMsg == "" || a.redisOp != op || op.saving {
		t.Fatalf("bad fields: err=%q op=%v", op.errMsg, a.redisOp != nil)
	}
	op.value = "event=logout\nuser=grace"
	tt.Frame()
	saveTesterShot(t, "100-redis-stream-add", tt)
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("click Save: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if a.redisOp != nil {
		t.Fatalf("dialog still open: %+v", a.redisOp)
	}
	rk := tab.Redis
	if rk.info == nil || len(rk.info.Stream) != 2 {
		t.Fatalf("entries after add = %+v", rk.info)
	}
	last := rk.info.Stream[1]
	if last.Fields[0].Field != "event" || last.Fields[0].Value != "logout" || last.Fields[1].Field != "user" || last.Fields[1].Value != "grace" {
		t.Fatalf("new entry fields = %+v", last.Fields)
	}
	if !tt.HasText("Stream entry added") {
		t.Fatalf("add toast missing: %v", tt.Texts())
	}

	// Delete the selected entry through the confirmation dialog.
	rk.grid.rows.Add(1)
	tt.Frame()
	a.askDeleteRedisStreamEntries(tab, []string{last.ID})
	tt.Frame()
	if a.confirm == nil || !strings.Contains(a.confirm.Title, "1") {
		t.Fatalf("delete confirm = %+v", a.confirm)
	}
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()
	rk = tab.Redis
	if rk.info == nil || len(rk.info.Stream) != 1 || rk.info.Stream[0].ID == last.ID {
		t.Fatalf("entries after delete = %+v", rk.info)
	}
	if !tt.HasText("Stream entries deleted") {
		t.Fatalf("delete toast missing: %v", tt.Texts())
	}
	saveTesterShot(t, "101-redis-stream-after-edit", tt)
	// The key type is still a stream with one entry in Redis.
	n, _ := sess.Client().XLen(ctx, "events:stream").Result()
	if n != 1 {
		t.Fatalf("XLEN = %d", n)
	}
}

func TestLiveRedisAdminTools(t *testing.T) {
	a, sess := newRedisTestApp(t)
	seedRedis(t, a, sess)
	conn := a.selected()
	tt := ui.NewTester(a.view, 1360, 860)
	// Memory analysis.
	a.openRedisAdmin(conn, "memory")
	d := a.redisAdminDlg
	if d == nil || d.busy {
		t.Fatalf("memory dialog not ready: %+v", d)
	}
	d.pattern = "user:*"
	a.loadRedisAdmin(d)
	if d.busy || d.errMsg != "" || len(d.memory) == 0 {
		t.Fatalf("memory analysis: %+v err=%q", d.memory, d.errMsg)
	}
	for i := 1; i < len(d.memory); i++ {
		if d.memory[i-1].Size < d.memory[i].Size {
			t.Fatalf("memory analysis not sorted: %+v", d.memory)
		}
	}
	tt.Frame()
	if !tt.HasText("Memory Analysis") {
		t.Fatalf("memory dialog missing: %v", tt.Texts())
	}
	a.redisAdminDlg = nil
	// Slow log loads without error (entries depend on server threshold).
	a.openRedisAdmin(conn, "slowlog")
	d = a.redisAdminDlg
	a.loadRedisAdmin(d)
	if d.busy || d.errMsg != "" {
		t.Fatalf("slow log: %+v err=%q", d.slow, d.errMsg)
	}
	a.redisAdminDlg = nil
	// Batch delete matching keys with confirmation.
	a.openRedisAdmin(conn, "delete")
	d = a.redisAdminDlg
	d.pattern = "user:*"
	a.confirmRedisBatchDelete(d)
	if a.confirm == nil {
		t.Fatal("batch delete confirmation missing")
	}
	a.confirm.OnConfirm()
	a.confirm = nil
	if a.redisAdminDlg != nil {
		t.Fatalf("batch delete dialog remains: %+v", d)
	}
	keys, _, _, err := sess.ScanKeys(context.Background(), "user:*", 0, 50)
	if err != nil || len(keys) != 0 {
		t.Fatalf("keys matching user:* remain: %+v %v", keys, err)
	}
	// Non-matching keys are preserved.
	keys, _, _, _ = sess.ScanKeys(context.Background(), "zset:*", 0, 50)
	if len(keys) == 0 {
		t.Fatal("unrelated keys were deleted")
	}
	// Read-only connection blocks batch delete.
	conn.cfg.ReadOnly = true
	a.openRedisAdmin(conn, "delete")
	d = a.redisAdminDlg
	d.pattern = "zset:*"
	a.confirmRedisBatchDelete(d)
	keys, _, _, _ = sess.ScanKeys(context.Background(), "zset:*", 0, 50)
	if len(keys) == 0 {
		t.Fatal("read-only connection deleted keys")
	}
	a.redisAdminDlg = nil
}
