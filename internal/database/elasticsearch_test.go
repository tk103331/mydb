package database

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func newFakeESServer(t *testing.T) (*httptest.Server, *[]string, *[]string) {
	t.Helper()
	var requests []string
	var bodies []string
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		bodies = append(bodies, string(body))
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/":
			if u, p, ok := r.BasicAuth(); !ok || u != "elastic" || p != "secret" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"error":{"type":"security_exception","reason":"missing authentication credentials"}}`)
				return
			}
			_, _ = io.WriteString(w, `{"name":"node-1","cluster_name":"demo","version":{"number":"8.15.3","build_flavor":"default"},"tagline":"You Know, for Search"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/_cat/indices":
			_, _ = io.WriteString(w, `[{"index":"users","health":"yellow","status":"open","docs.count":"10","store.size":"8192","uuid":"u1"},{"index":"orders","health":"green","status":"open","docs.count":"15","store.size":"12288","uuid":"u2"},{"index":".system","health":"green","status":"open","docs.count":"1","store.size":"1024","uuid":"u3"}]`)
		case r.Method == http.MethodGet && r.URL.Path == "/users/_mapping":
			_, _ = io.WriteString(w, `{"users":{"mappings":{"properties":{"name":{"type":"text"}}}}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/users/_search":
			_, _ = io.WriteString(w, `{"took":2,"timed_out":false,"hits":{"total":{"value":10,"relation":"eq"},"hits":[{"_index":"users","_id":"1","_score":null,"_source":{"user_id":1,"name":"Alice Chen","email":"alice@example.com","age":28,"active":true,"address":{"city":"Shanghai"},"tags":["vip"]}},{"_index":"users","_id":"2","_score":null,"_source":{"user_id":2,"name":"Bob Li","email":"bob@example.com","age":34,"active":true,"address":{"city":"Beijing"},"tags":["b2b"]}}]}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/users/_doc":
			_, _ = io.WriteString(w, `{"_index":"users","_id":"generated-id","result":"created"}`)
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/users/_doc/"):
			id := strings.TrimPrefix(r.URL.Path, "/users/_doc/")
			_, _ = io.WriteString(w, `{"_index":"users","_id":"`+id+`","result":"updated"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/_bulk":
			_, _ = io.WriteString(w, `{"took":1,"errors":false,"items":[{"delete":{"_id":"1","status":200}},{"delete":{"_id":"2","status":200}}]}`)
		case r.Method == http.MethodPut && r.URL.Path == "/new-index":
			_, _ = io.WriteString(w, `{"acknowledged":true,"shards_acknowledged":true,"index":"new-index"}`)
		case r.Method == http.MethodDelete && r.URL.Path == "/users":
			_, _ = io.WriteString(w, `{"acknowledged":true}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"type":"index_not_found_exception","reason":"no such index"}}`)
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &requests, &bodies
}

func TestESSessionLiveHTTP(t *testing.T) {
	srv, requests, bodies := newFakeESServer(t)
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	ctx := context.Background()
	sess, err := OpenES(ctx, Config{Kind: Elasticsearch, Host: u.Hostname(), Port: port, User: "elastic", Password: "secret", SSLMode: "disable"})
	if err != nil {
		t.Fatalf("open es: %v", err)
	}
	defer sess.Close()
	if v := sess.Version(ctx); v != "Elasticsearch 8.15.3" {
		t.Fatalf("version = %q", v)
	}
	idxs, err := sess.ListIndices(ctx)
	if err != nil || len(idxs) != 2 || idxs[0].Name != "orders" || idxs[1].Name != "users" || idxs[1].DocsCount != 10 || idxs[1].StoreSize != "8.0 KB" {
		t.Fatalf("indices = %+v err=%v", idxs, err)
	}
	mapping, err := sess.IndexMapping(ctx, "users")
	if err != nil || !strings.Contains(mapping, `"properties"`) || !strings.Contains(mapping, "\n") {
		t.Fatalf("mapping = %q err=%v", mapping, err)
	}
	// Full search body preserves user sort; bare query is wrapped.
	res, err := sess.SearchDocuments(ctx, "users", `{"query":{"match":{"name":"Alice"}},"sort":[{"age":"desc"}]}`, 0, 2)
	if err != nil || res.Total != 10 || !res.TotalKnown || len(res.Docs) != 2 || len(res.Rows) != 2 {
		t.Fatalf("search = %+v err=%v", res, err)
	}
	if strings.Join(res.Columns, ",") != "_id,user_id,name,email,age,active,address,tags" {
		t.Fatalf("columns = %v", res.Columns)
	}
	if res.Rows[0][0].Text != "1" || res.Rows[0][1].Text != "1" || res.Rows[0][2].Text != "Alice Chen" || res.Rows[0][4].Text != "28" || res.Rows[1][0].Text != "2" {
		t.Fatalf("rows = %+v", res.Rows)
	}
	_, err = sess.SearchDocuments(ctx, "users", `{"term":{"active":true}}`, 10, 5)
	if err != nil {
		t.Fatalf("bare users query: %v", err)
	}
	lastBody := (*bodies)[len(*bodies)-1]
	var sent map[string]any
	if err := json.Unmarshal([]byte(lastBody), &sent); err != nil {
		t.Fatalf("search body invalid: %v", err)
	}
	if _, ok := sent["query"]; !ok || sent["from"].(float64) != 10 || sent["size"].(float64) != 5 || sent["track_total_hits"] != true {
		t.Fatalf("sent search body = %s", lastBody)
	}
	// Create with generated id, create with explicit _id, and replace.
	id, err := sess.SaveDocument(ctx, "users", "", `{"name":"New User","age":20}`)
	if err != nil || id != "generated-id" {
		t.Fatalf("create doc = %q %v", id, err)
	}
	id, err = sess.SaveDocument(ctx, "users", "", `{"_id":"custom-1","name":"Custom"}`)
	if err != nil || id != "custom-1" {
		t.Fatalf("create with id = %q %v", id, err)
	}
	if !strings.Contains((*requests)[len(*requests)-1], "PUT /users/_doc/custom-1?refresh=true") || strings.Contains((*bodies)[len(*bodies)-1], `"_id"`) {
		t.Fatalf("explicit id request = %s body=%s", (*requests)[len(*requests)-1], (*bodies)[len(*bodies)-1])
	}
	if _, err := sess.SaveDocument(ctx, "users", "1", `{"name":"Alice"}`); err != nil {
		t.Fatalf("save replace: %v", err)
	}
	n, err := sess.DeleteDocuments(ctx, "users", []string{"1", "2"})
	if err != nil || n != 2 {
		t.Fatalf("delete docs = %d %v", n, err)
	}
	if !strings.Contains((*bodies)[len(*bodies)-1], `{"delete":{"_id":"1","_index":"users"}}`) {
		t.Fatalf("bulk body = %s", (*bodies)[len(*bodies)-1])
	}
	if err := sess.CreateIndex(ctx, "new-index", `{"settings":{"number_of_shards":1}}`); err != nil {
		t.Fatalf("create index: %v", err)
	}
	if err := sess.CreateIndex(ctx, "", ""); err == nil {
		t.Fatal("empty index accepted")
	}
	if err := sess.DeleteIndex(ctx, "users"); err != nil {
		t.Fatalf("delete index: %v", err)
	}
	if err := sess.DeleteIndex(ctx, "missing"); err == nil || !strings.Contains(err.Error(), "index_not_found_exception") {
		t.Fatalf("missing index error = %v", err)
	}
	_ = requests
}
