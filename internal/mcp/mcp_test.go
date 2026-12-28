package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"mydb/internal/database"
	"mydb/internal/store"
)

func seedMCP(t *testing.T) (string, store.SecretStore) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "mcp.db")
	sess, err := database.Open(context.Background(), database.Config{Kind: database.SQLite, File: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	res := sess.Execute(context.Background(), `CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT NOT NULL);
		INSERT INTO users(name) VALUES ('Ada'),('Grace');`, 0)
	_ = sess.Close()
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	secrets := store.NewMemorySecrets()
	st, err := store.Open(dir, secrets)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveConnection(store.Connection{Name: "Demo", Kind: "sqlite", File: dbPath}); err != nil {
		t.Fatal(err)
	}
	return dir, secrets
}

type testRPC struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  map[string]any  `json:"result"`
	Error   *rpcError       `json:"error"`
}

func serveMessages(t *testing.T, dir string, secrets store.SecretStore, allowWrite bool, messages ...any) []testRPC {
	t.Helper()
	var in bytes.Buffer
	for _, m := range messages {
		data, _ := json.Marshal(m)
		in.Write(data)
		in.WriteByte('\n')
	}
	var out bytes.Buffer
	st, err := store.Open(dir, secrets)
	if err != nil {
		t.Fatal(err)
	}
	s := New(Options{Store: st, Dir: dir, Version: "0.6.0", AllowWrite: allowWrite, In: &in, Out: &out, Err: &bytes.Buffer{}})
	if err := s.Serve(context.Background()); err != nil {
		t.Fatal(err)
	}
	var responses []testRPC
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var r testRPC
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("response %q: %v", line, err)
		}
		responses = append(responses, r)
	}
	return responses
}

func request(id int, method string, params any) map[string]any {
	m := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		m["params"] = params
	}
	return m
}

func call(t *testing.T, name string, args map[string]any) map[string]any {
	t.Helper()
	return map[string]any{"name": name, "arguments": args}
}

func resultContent(t *testing.T, r testRPC) (string, bool) {
	t.Helper()
	if r.Error != nil {
		t.Fatalf("RPC error: %+v", r.Error)
	}
	content, _ := r.Result["content"].([]any)
	if len(content) == 0 {
		t.Fatalf("missing content: %+v", r.Result)
	}
	item, _ := content[0].(map[string]any)
	text, _ := item["text"].(string)
	isErr, _ := r.Result["isError"].(bool)
	return text, isErr
}

func TestMCPInitializeToolsAndReadOnly(t *testing.T) {
	dir, secrets := seedMCP(t)
	resps := serveMessages(t, dir, secrets, false,
		request(1, "initialize", map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "1"}}),
		map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"},
		request(2, "tools/list", map[string]any{}),
		request(3, "tools/call", call(t, "list_connections", map[string]any{})),
		request(4, "tools/call", call(t, "list_objects", map[string]any{"connection": "Demo"})),
		request(5, "tools/call", call(t, "query", map[string]any{"connection": "Demo", "sql": "SELECT name FROM users ORDER BY id"})),
		request(6, "tools/call", call(t, "query", map[string]any{"connection": "Demo", "sql": "DELETE FROM users WHERE id=1"})),
		request(7, "tools/call", call(t, "sample_table", map[string]any{"connection": "Demo", "table": "users", "namespace": "main", "limit": 1})),
		request(8, "tools/call", call(t, "explain", map[string]any{"connection": "Demo", "sql": "SELECT * FROM users WHERE id=1"})),
	)
	if len(resps) != 8 {
		t.Fatalf("expected 8 responses, got %d", len(resps))
	}
	if resps[0].Result["protocolVersion"] != "2024-11-05" {
		t.Fatalf("initialize: %+v", resps[0].Result)
	}
	tools, _ := resps[1].Result["tools"].([]any)
	if len(tools) < 4 {
		t.Fatalf("tools: %+v", resps[1].Result)
	}
	text, isErr := resultContent(t, resps[2])
	if isErr || !strings.Contains(text, `"name": "Demo"`) {
		t.Fatalf("connections: %q err=%v", text, isErr)
	}
	text, isErr = resultContent(t, resps[3])
	if isErr || !strings.Contains(text, `"tables"`) || !strings.Contains(text, `"users"`) || !strings.Contains(text, `"columns"`) {
		t.Fatalf("objects: %q err=%v", text, isErr)
	}
	text, isErr = resultContent(t, resps[4])
	if isErr || !strings.Contains(text, `"Ada"`) || !strings.Contains(text, `"Grace"`) {
		t.Fatalf("query: %q err=%v", text, isErr)
	}
	text, isErr = resultContent(t, resps[5])
	if !isErr || !strings.Contains(text, "--allow-write") {
		t.Fatalf("write should be rejected: %q err=%v", text, isErr)
	}
	text, isErr = resultContent(t, resps[6])
	if isErr || !strings.Contains(text, "Ada") || strings.Contains(text, "Grace") {
		t.Fatalf("sample: %q err=%v", text, isErr)
	}
	text, isErr = resultContent(t, resps[7])
	if isErr || !strings.Contains(text, "results") {
		t.Fatalf("explain: %q err=%v", text, isErr)
	}
}

func TestMCPWriteOptInAndReadOnlyConnection(t *testing.T) {
	dir, secrets := seedMCP(t)
	resps := serveMessages(t, dir, secrets, true,
		request(1, "tools/call", call(t, "query", map[string]any{"connection": "Demo", "sql": "UPDATE users SET name='A' WHERE id=1", "allow_write": false})),
		request(2, "tools/call", call(t, "query", map[string]any{"connection": "Demo", "sql": "UPDATE users SET name='A' WHERE id=1", "allow_write": true})),
		request(3, "tools/call", call(t, "query", map[string]any{"connection": "Demo", "sql": "SELECT name FROM users WHERE id=1"})),
	)
	text, isErr := resultContent(t, resps[0])
	if !isErr || !strings.Contains(text, "allow_write") {
		t.Fatalf("allow_write required: %q err=%v", text, isErr)
	}
	text, isErr = resultContent(t, resps[1])
	if isErr || !strings.Contains(text, "rowsAffected") {
		t.Fatalf("write failed: %q err=%v", text, isErr)
	}
	text, isErr = resultContent(t, resps[2])
	if isErr || !strings.Contains(text, `"A"`) {
		t.Fatalf("write did not persist: %q err=%v", text, isErr)
	}
	// Mark connection read-only and confirm write rejection even with server flag.
	st, _ := store.Open(dir, secrets)
	conns := st.Connections()
	conns[0].ReadOnly = true
	if _, err := st.SaveConnection(conns[0]); err != nil {
		t.Fatal(err)
	}
	resps = serveMessages(t, dir, secrets, true,
		request(1, "tools/call", call(t, "query", map[string]any{"connection": "Demo", "sql": "DELETE FROM users WHERE id=2", "allow_write": true})),
	)
	text, isErr = resultContent(t, resps[0])
	if !isErr || !strings.Contains(text, "read-only") {
		t.Fatalf("read-only connection allowed write: %q err=%v", text, isErr)
	}
}

func TestMCPContentLengthAndUnknownMethod(t *testing.T) {
	dir, secrets := seedMCP(t)
	st, _ := store.Open(dir, secrets)
	body := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	in := strings.NewReader("Content-Length: " + itoa(len(body)) + "\r\n\r\n" + body + "\n")
	var out bytes.Buffer
	s := New(Options{Store: st, Dir: dir, In: in, Out: &out, Err: &bytes.Buffer{}})
	if err := s.Serve(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"result"`) {
		t.Fatalf("content-length response: %q", out.String())
	}
	resps := serveMessages(t, dir, secrets, false, request(2, "missing/method", nil))
	if resps[0].Error == nil || resps[0].Error.Code != -32601 {
		t.Fatalf("unknown method: %+v", resps[0])
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
