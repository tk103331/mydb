package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"mydb/internal/store"
)

type fakeESState struct {
	mu       sync.Mutex
	requests []string
	deleted  []string
	bodies   []string
}

func newFakeESAppServer(t *testing.T) (*httptest.Server, *fakeESState) {
	t.Helper()
	st := &fakeESState{}
	usersDoc := func(id, userID, name, email, city string, age int) map[string]any {
		return map[string]any{
			"_index": "users", "_id": id, "_score": nil,
			"_source": map[string]any{
				"user_id": userID, "name": name, "email": email, "age": age,
				"city": city, "active": true,
			},
		}
	}
	writeSearch := func(w http.ResponseWriter, body string) {
		hits := []map[string]any{
			usersDoc("1", "1", "Alice Chen", "alice@example.com", "Shanghai", 28),
			usersDoc("2", "2", "Bob Li", "bob@example.com", "Beijing", 34),
		}
		if strings.Contains(body, "Shanghai") {
			hits = hits[:1]
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"took": 3,
			"hits": map[string]any{
				"total": map[string]any{"value": len(hits), "relation": "eq"},
				"hits":  hits,
			},
		})
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		st.mu.Lock()
		st.requests = append(st.requests, r.Method+" "+r.URL.RequestURI())
		st.bodies = append(st.bodies, string(body))
		st.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/":
			_, _ = io.WriteString(w, `{"name":"node-1","cluster_name":"demo","version":{"number":"8.15.3"},"tagline":"You Know, for Search"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/_cat/indices":
			_, _ = io.WriteString(w, `[{"index":"users","health":"green","status":"open","docs.count":"10","store.size":"8192","uuid":"u1"},{"index":"orders","health":"yellow","status":"open","docs.count":"15","store.size":"12288","uuid":"u2"}]`)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/_search"):
			writeSearch(w, string(body))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/_mapping"):
			_, _ = io.WriteString(w, `{"users":{"mappings":{"properties":{"name":{"type":"text"},"email":{"type":"keyword"}}}}}`)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/_doc"):
			_, _ = io.WriteString(w, `{"_index":"users","_id":"created-1","result":"created"}`)
		case r.Method == http.MethodPut && strings.Contains(r.URL.Path, "/_doc/"):
			id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
			_, _ = io.WriteString(w, `{"_index":"users","_id":"`+id+`","result":"updated"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/_bulk":
			_, _ = io.WriteString(w, `{"took":1,"errors":false,"items":[{"delete":{"_id":"1","status":200}}]}`)
		case r.Method == http.MethodPut && r.URL.Path == "/new-index":
			_, _ = io.WriteString(w, `{"acknowledged":true,"index":"new-index"}`)
		case r.Method == http.MethodDelete && r.URL.Path == "/users":
			_, _ = io.WriteString(w, `{"acknowledged":true}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"type":"resource_not_found_exception","reason":"missing"}}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, st
}

func newFakeESApp(t *testing.T) (*App, *ui.Tester, *httptest.Server, *fakeESState) {
	t.Helper()
	srv, state := newFakeESAppServer(t)
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	dir := t.TempDir()
	secrets := store.NewMemorySecrets()
	st, err := store.Open(dir, secrets)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveConnection(store.Connection{
		Name: "Local Elasticsearch", Kind: "elasticsearch", Host: u.Hostname(), Port: port,
		User: "elastic", Password: "secret", SSLMode: "disable",
	}); err != nil {
		t.Fatal(err)
	}
	a, err := New(Options{Dir: dir, Secrets: secrets, Version: "test", Async: func(f func()) { f() }, Post: func(f func()) { f() }})
	if err != nil {
		t.Fatal(err)
	}
	a.lang = "en"
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())
	tt.Frame()
	return a, tt, srv, state
}

func TestElasticsearchBrowserUI(t *testing.T) {
	a, tt, _, state := newFakeESApp(t)
	conn := a.selected()
	if conn.status != ConnReady || conn.es == nil || conn.version != "Elasticsearch 8.15.3" {
		t.Fatalf("connect = status:%v version=%q err=%q", conn.status, conn.version, conn.errMsg)
	}
	if len(conn.esIndices) != 2 || conn.esIndices[0].Name != "orders" || conn.esIndices[1].Name != "users" {
		t.Fatalf("indices = %+v", conn.esIndices)
	}
	tt.Frame()
	if !tt.HasText("users") || !tt.HasText("orders") || !tt.HasText("2 indices") {
		t.Fatalf("sidebar texts missing: %v", tt.Texts())
	}
	if err := tt.Click("users"); err != nil {
		t.Fatalf("click users index: %v", err)
	}
	tt.Frame()
	tab := a.activeTabRef()
	if tab == nil || tab.ES == nil || tab.ES.index != "users" || tab.ES.result == nil || len(tab.ES.result.Docs) != 2 || tab.ES.total != 2 {
		t.Fatalf("ES tab = %+v", tab)
	}
	if !tt.HasText("Alice Chen") || !tt.HasText("Bob Li") {
		t.Fatalf("document grid missing rows: %v", tt.Texts())
	}
	saveTesterShot(t, "es-documents", tt)

	// Query DSL filter.
	et := tab.ES
	et.filter = `{"term":{"city.keyword":"Shanghai"}}`
	a.applyESFilter(tab)
	tt.Frame()
	if et.errMsg != "" || et.result == nil || len(et.result.Docs) != 1 || et.total != 1 || et.result.Docs[0].ID != "1" {
		t.Fatalf("filtered result = %+v err=%q", et.result, et.errMsg)
	}
	saveTesterShot(t, "es-filtered", tt)
	et.filter = ""
	a.applyESFilter(tab)
	tt.Frame()

	// Mapping sub-view.
	if err := tt.Click("Mapping"); err != nil {
		t.Fatalf("click Mapping: %v", err)
	}
	tt.Frame()
	if et.subview != 1 || et.mappingErr != "" || !strings.Contains(et.mapping, "properties") {
		t.Fatalf("mapping subview=%d mapping=%q err=%q", et.subview, et.mapping, et.mappingErr)
	}
	saveTesterShot(t, "es-mapping", tt)
	et.subview = 0
	tt.Frame()

	// Add document.
	a.openESAddDoc(tab)
	tt.Frame()
	if a.esDoc == nil || a.esDoc.editing {
		t.Fatalf("add dialog = %+v", a.esDoc)
	}
	a.esDoc.text = `{"name":"New User","age":20}`
	a.saveESDoc(a.esDoc)
	tt.Frame()
	if a.esDoc != nil {
		t.Fatalf("add dialog stayed open: %+v", a.esDoc)
	}
	// Edit first document.
	a.openESEditDoc(tab, 0)
	tt.Frame()
	if a.esDoc == nil || !a.esDoc.editing || a.esDoc.origID != "1" || !strings.Contains(a.esDoc.text, "_id") || !strings.Contains(a.esDoc.text, "Alice Chen") {
		t.Fatalf("edit dialog = %+v", a.esDoc)
	}
	a.esDoc.text = strings.Replace(a.esDoc.text, "Alice Chen", "Alice Updated", 1)
	a.saveESDoc(a.esDoc)
	tt.Frame()
	if a.esDoc != nil {
		t.Fatalf("edit dialog stayed open: %+v", a.esDoc)
	}
	// Delete selected document.
	et.grid.rows.Clear()
	et.grid.rows.Add(0)
	tt.Frame()
	a.askDeleteESDocs(tab)
	tt.Frame()
	if a.confirm == nil {
		t.Fatal("delete confirmation missing")
	}
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()

	// Create and delete index.
	a.openESIndexDialog(conn)
	tt.Frame()
	if a.esIndexDlg == nil {
		t.Fatal("index dialog missing")
	}
	a.esIndexDlg.name = "new-index"
	a.esIndexDlg.body = `{"settings":{"number_of_shards":1}}`
	a.createESIndex(a.esIndexDlg)
	tt.Frame()
	if a.esIndexDlg != nil {
		t.Fatalf("index dialog stayed open: %+v", a.esIndexDlg)
	}
	a.askDeleteESIndex(conn, "users")
	tt.Frame()
	if a.confirm == nil {
		t.Fatal("delete index confirmation missing")
	}
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()

	state.mu.Lock()
	reqs := strings.Join(state.requests, "\n")
	state.mu.Unlock()
	for _, want := range []string{
		"POST /users/_search",
		"POST /users/_doc?refresh=true",
		"PUT /users/_doc/1?refresh=true",
		"POST /_bulk?refresh=true",
		"GET /users/_mapping",
		"PUT /new-index",
		"DELETE /users",
	} {
		if !strings.Contains(reqs, want) {
			t.Errorf("missing request %q in:\n%s", want, reqs)
		}
	}
	for _, tab := range a.tabs {
		if tab.ES != nil && tab.ES.index == "users" {
			t.Fatal("deleted index tab should be closed")
		}
	}
}
