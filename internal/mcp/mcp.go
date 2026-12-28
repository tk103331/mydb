// Package mcp implements MyDB's stdio Model Context Protocol server.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"mydb/internal/connect"
	"mydb/internal/database"
	"mydb/internal/sqlutil"
	"mydb/internal/store"
)

type Options struct {
	Store      *store.Store
	Dir        string
	Version    string
	AllowWrite bool
	In         io.Reader
	Out        io.Writer
	Err        io.Writer
}

type Server struct {
	opts Options
}

func New(opts Options) *Server { return &Server{opts: opts} }

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// Serve reads newline-delimited JSON-RPC messages (and Content-Length framed
// messages) until EOF.
func (s *Server) Serve(ctx context.Context) error {
	r := bufio.NewReaderSize(s.opts.In, 1<<20)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		payload, err := readMessage(r)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if len(bytes.TrimSpace(payload)) == 0 {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			s.write(rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{Code: -32700, Message: "parse error"}})
			continue
		}
		if len(req.ID) == 0 {
			// Notification: notifications/initialized and unknown notifications
			// produce no response.
			continue
		}
		resp := s.handle(ctx, req)
		if err := s.write(resp); err != nil {
			return err
		}
	}
}

func readMessage(r *bufio.Reader) ([]byte, error) {
	for {
		line, err := r.ReadString('\n')
		if err != nil && len(line) == 0 {
			return nil, err
		}
		trim := strings.TrimSpace(line)
		if trim == "" {
			if err == io.EOF {
				return nil, io.EOF
			}
			continue
		}
		if strings.HasPrefix(strings.ToLower(trim), "content-length:") {
			n, perr := strconv.Atoi(strings.TrimSpace(strings.SplitN(trim, ":", 2)[1]))
			if perr != nil || n < 0 || n > 16<<20 {
				return nil, errors.New("invalid Content-Length")
			}
			for {
				h, herr := r.ReadString('\n')
				if herr != nil {
					return nil, herr
				}
				if strings.TrimSpace(h) == "" {
					break
				}
			}
			buf := make([]byte, n)
			if _, rerr := io.ReadFull(r, buf); rerr != nil {
				return nil, rerr
			}
			return buf, nil
		}
		return []byte(trim), nil
	}
}

func (s *Server) write(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	_, err = s.opts.Out.Write(data)
	return err
}

func (s *Server) handle(ctx context.Context, req rpcRequest) rpcResponse {
	resp := rpcResponse{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		version := params.ProtocolVersion
		if version == "" {
			version = "2024-11-05"
		}
		resp.Result = map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "mydb", "version": s.opts.Version},
			"instructions":    "MyDB database tools. Use read-only SQL by default. Writes require the server to be started with --allow-write and allow_write=true on the call.",
		}
	case "ping":
		resp.Result = map[string]any{}
	case "tools/list":
		resp.Result = map[string]any{"tools": s.tools()}
	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			resp.Error = &rpcError{Code: -32602, Message: "invalid params: " + err.Error()}
			return resp
		}
		text, isErr := s.callTool(ctx, params.Name, params.Arguments)
		resp.Result = map[string]any{
			"content": []map[string]any{{"type": "text", "text": text}},
			"isError": isErr,
		}
	default:
		resp.Error = &rpcError{Code: -32601, Message: "method not found: " + req.Method}
	}
	return resp
}

func schema(properties map[string]any, required ...string) map[string]any {
	m := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		m["required"] = required
	}
	return m
}

func (s *Server) tools() []map[string]any {
	return []map[string]any{
		{
			"name":        "list_connections",
			"description": "List saved MyDB connections without passwords or secrets.",
			"inputSchema": schema(map[string]any{}),
		},
		{
			"name":        "list_users",
			"description": "List database users and roles without password or credential data (SQL connections).",
			"inputSchema": schema(map[string]any{
				"connection": map[string]any{"type": "string", "description": "Connection name or ID"},
			}, "connection"),
		},
		{
			"name":        "list_objects",
			"description": "Inspect databases/schemas, tables, views, columns, primary keys, foreign keys, CHECK constraints and programmable objects.",
			"inputSchema": schema(map[string]any{
				"connection": map[string]any{"type": "string", "description": "Connection name or ID"},
				"namespace":  map[string]any{"type": "string", "description": "Optional database/schema filter"},
			}, "connection"),
		},
		{
			"name":        "query",
			"description": "Execute SQL on a saved connection. Read-only SQL is allowed by default; non-read-only SQL requires --allow-write on the server and allow_write=true here.",
			"inputSchema": schema(map[string]any{
				"connection":      map[string]any{"type": "string"},
				"sql":             map[string]any{"type": "string"},
				"limit":           map[string]any{"type": "integer", "minimum": 1, "maximum": 1000},
				"timeout_seconds": map[string]any{"type": "integer", "minimum": 1, "maximum": 300},
				"allow_write":     map[string]any{"type": "boolean"},
			}, "connection", "sql"),
		},
		{
			"name":        "explain",
			"description": "Return the database execution plan for one SQL statement without committing it.",
			"inputSchema": schema(map[string]any{
				"connection": map[string]any{"type": "string"},
				"sql":        map[string]any{"type": "string"},
			}, "connection", "sql"),
		},
		{
			"name":        "sample_table",
			"description": "Read a small page of rows from a table using its primary-key order when available.",
			"inputSchema": schema(map[string]any{
				"connection": map[string]any{"type": "string"},
				"namespace":  map[string]any{"type": "string"},
				"table":      map[string]any{"type": "string"},
				"limit":      map[string]any{"type": "integer", "minimum": 1, "maximum": 200},
			}, "connection", "table"),
		},
	}
}

func argString(args map[string]any, key string) string {
	if v, ok := args[key]; ok {
		if s, ok := v.(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func argInt(args map[string]any, key string, def, lo, hi int) int {
	v, ok := args[key]
	if !ok {
		return def
	}
	var n int
	switch x := v.(type) {
	case float64:
		n = int(x)
	case int:
		n = x
	case json.Number:
		iv, _ := x.Int64()
		n = int(iv)
	default:
		return def
	}
	if n < lo {
		return lo
	}
	if n > hi {
		return hi
	}
	return n
}

func argBool(args map[string]any, key string) bool {
	v, ok := args[key]
	if !ok {
		return false
	}
	b, _ := v.(bool)
	return b
}

func (s *Server) callTool(ctx context.Context, name string, args map[string]any) (string, bool) {
	switch name {
	case "list_connections":
		conns := s.opts.Store.Connections()
		data, err := json.MarshalIndent(conns, "", "  ")
		if err != nil {
			return err.Error(), true
		}
		return string(data), false
	case "list_users":
		return s.toolListUsers(ctx, args)
	case "list_objects":
		return s.toolListObjects(ctx, args)
	case "query":
		return s.toolQuery(ctx, args)
	case "explain":
		return s.toolExplain(ctx, args)
	case "sample_table":
		return s.toolSampleTable(ctx, args)
	default:
		return "unknown tool: " + name, true
	}
}

func (s *Server) findConnection(ref string) (store.Connection, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return store.Connection{}, errors.New("connection is required")
	}
	var matches []store.Connection
	for _, c := range s.opts.Store.Connections() {
		if c.ID == ref || strings.EqualFold(c.Name, ref) {
			matches = append(matches, c)
		}
	}
	if len(matches) == 0 {
		return store.Connection{}, fmt.Errorf("connection %q not found", ref)
	}
	if len(matches) > 1 {
		return store.Connection{}, fmt.Errorf("connection %q is ambiguous; use an ID", ref)
	}
	return matches[0], nil
}

func jsonText(v any, err error) (string, bool) {
	if err != nil {
		return err.Error(), true
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err.Error(), true
	}
	return string(data), false
}

func (s *Server) toolListUsers(ctx context.Context, args map[string]any) (string, bool) {
	cfg, err := s.findConnection(argString(args, "connection"))
	if err != nil {
		return err.Error(), true
	}
	kind := database.ParseKind(cfg.Kind)
	if database.IsMongoKind(kind) || database.IsRedisKind(kind) || kind == database.Elasticsearch {
		return "list_users supports SQL connections only", true
	}
	qctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	sess, closeFn, err := connect.SQL(qctx, cfg, s.opts.Store, s.opts.Dir)
	if err != nil {
		return err.Error(), true
	}
	defer closeFn()
	users, err := sess.ListUsers(qctx)
	if err != nil {
		return err.Error(), true
	}
	return jsonText(users, nil)
}

func (s *Server) toolListObjects(ctx context.Context, args map[string]any) (string, bool) {
	cfg, err := s.findConnection(argString(args, "connection"))
	if err != nil {
		return err.Error(), true
	}
	nsFilter := argString(args, "namespace")
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	kind := database.ParseKind(cfg.Kind)
	if database.IsMongoKind(kind) {
		sess, closeFn, err := connect.Mongo(ctx, cfg, s.opts.Store, s.opts.Dir)
		if err != nil {
			return err.Error(), true
		}
		defer closeFn()
		dbs := []string{nsFilter}
		if nsFilter == "" {
			dbs, err = sess.ListDatabases(ctx)
			if err != nil {
				return err.Error(), true
			}
		}
		out := []map[string]any{}
		for _, db := range dbs {
			if db == "" {
				continue
			}
			cols, err := sess.ListCollections(ctx, db)
			if err != nil {
				return err.Error(), true
			}
			out = append(out, map[string]any{"namespace": db, "collections": cols})
		}
		return jsonText(out, nil)
	}
	if database.IsRedisKind(kind) {
		sess, closeFn, err := connect.Redis(ctx, cfg, s.opts.Store, s.opts.Dir)
		if err != nil {
			return err.Error(), true
		}
		defer closeFn()
		keys, _, _, err := sess.ScanKeys(ctx, "*", 0, 1000)
		return jsonText(keys, err)
	}
	if kind == database.Elasticsearch {
		sess, closeFn, err := connect.ES(ctx, cfg, s.opts.Store, s.opts.Dir)
		if err != nil {
			return err.Error(), true
		}
		defer closeFn()
		indices, err := sess.ListIndices(ctx)
		if err != nil {
			return err.Error(), true
		}
		return jsonText(indices, nil)
	}
	sess, closeFn, err := connect.SQL(ctx, cfg, s.opts.Store, s.opts.Dir)
	if err != nil {
		return err.Error(), true
	}
	defer closeFn()
	nss, err := sess.Inspect(ctx)
	if err != nil {
		return err.Error(), true
	}
	if nsFilter != "" {
		var filtered []database.Namespace
		for _, n := range nss {
			if strings.EqualFold(n.Name, nsFilter) {
				filtered = append(filtered, n)
			}
		}
		nss = filtered
	}
	type nsOut struct {
		Namespace string                  `json:"namespace"`
		Tables    []*database.Table       `json:"tables"`
		Objects   []database.SchemaObject `json:"objects,omitempty"`
	}
	var out []nsOut
	for _, n := range nss {
		objs, _ := sess.ListObjects(ctx, n.Name)
		out = append(out, nsOut{Namespace: n.Name, Tables: n.Tables, Objects: objs})
	}
	if out == nil {
		out = []nsOut{}
	}
	return jsonText(out, nil)
}

func resultPayload(r database.StatementResult) map[string]any {
	rows := make([][]any, 0, len(r.Rows))
	for _, row := range r.Rows {
		vals := make([]any, len(row))
		for i, v := range row {
			if v.Null {
				vals[i] = nil
			} else {
				vals[i] = v.Display()
			}
		}
		rows = append(rows, vals)
	}
	out := map[string]any{
		"sql": r.SQL, "columns": r.Columns, "columnTypes": r.ColumnTypes,
		"rows": rows, "rowsAffected": r.RowsAffected, "lastInsertId": r.LastInsertID,
		"truncated": r.Truncated, "durationMs": r.Duration.Milliseconds(),
	}
	if r.Err != nil {
		out["error"] = r.Err.Error()
	}
	return out
}

func (s *Server) toolQuery(ctx context.Context, args map[string]any) (string, bool) {
	cfg, err := s.findConnection(argString(args, "connection"))
	if err != nil {
		return err.Error(), true
	}
	if database.IsMongoKind(database.ParseKind(cfg.Kind)) || database.IsRedisKind(database.ParseKind(cfg.Kind)) || database.ParseKind(cfg.Kind) == database.Elasticsearch {
		return "query tool supports SQL connections; use list_objects for MongoDB/Redis/Elasticsearch", true
	}
	script := argString(args, "sql")
	if script == "" {
		return "sql is required", true
	}
	kind := database.ParseKind(cfg.Kind)
	readOnly := sqlutil.ReadOnly(script, kind.Dialect())
	if !readOnly {
		if !s.opts.AllowWrite {
			return "write SQL is disabled; start `mydb mcp --allow-write` and pass allow_write=true", true
		}
		if !argBool(args, "allow_write") {
			return "non-read-only SQL requires allow_write=true on the tool call", true
		}
		if cfg.ReadOnly {
			return "connection is marked read-only", true
		}
	}
	limit := argInt(args, "limit", 100, 1, 1000)
	timeout := argInt(args, "timeout_seconds", 30, 1, 300)
	qctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	sess, closeFn, err := connect.SQL(qctx, cfg, s.opts.Store, s.opts.Dir)
	if err != nil {
		return err.Error(), true
	}
	defer closeFn()
	res := sess.Execute(qctx, script, limit)
	payload := map[string]any{
		"results": []map[string]any{}, "error": nil,
	}
	var results []map[string]any
	for _, r := range res.Results {
		results = append(results, resultPayload(r))
	}
	payload["results"] = results
	payload["elapsedMs"] = res.Elapsed.Milliseconds()
	payload["cancelled"] = res.Cancelled
	payload["timedOut"] = res.TimedOut
	if res.Err != nil {
		payload["error"] = res.Err.Error()
	}
	text, bad := jsonText(payload, nil)
	if bad {
		return text, true
	}
	return text, res.Err != nil
}

func (s *Server) toolExplain(ctx context.Context, args map[string]any) (string, bool) {
	cfg, err := s.findConnection(argString(args, "connection"))
	if err != nil {
		return err.Error(), true
	}
	script := argString(args, "sql")
	if script == "" {
		return "sql is required", true
	}
	if database.IsMongoKind(database.ParseKind(cfg.Kind)) || database.IsRedisKind(database.ParseKind(cfg.Kind)) || database.ParseKind(cfg.Kind) == database.Elasticsearch {
		return "explain supports SQL connections only", true
	}
	qctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	sess, closeFn, err := connect.SQL(qctx, cfg, s.opts.Store, s.opts.Dir)
	if err != nil {
		return err.Error(), true
	}
	defer closeFn()
	stmts := sqlutil.Split(script, database.ParseKind(cfg.Kind).Dialect())
	if len(stmts) == 0 {
		return "sql is required", true
	}
	res := sess.ExplainQuery(qctx, stmts[0], 100)
	var results []map[string]any
	for _, r := range res.Results {
		results = append(results, resultPayload(r))
	}
	payload := map[string]any{"results": results}
	if res.Err != nil {
		payload["error"] = res.Err.Error()
	}
	text, bad := jsonText(payload, nil)
	if bad {
		return text, true
	}
	return text, res.Err != nil
}

func (s *Server) toolSampleTable(ctx context.Context, args map[string]any) (string, bool) {
	cfg, err := s.findConnection(argString(args, "connection"))
	if err != nil {
		return err.Error(), true
	}
	tableName := argString(args, "table")
	if tableName == "" {
		return "table is required", true
	}
	ns := argString(args, "namespace")
	if database.IsMongoKind(database.ParseKind(cfg.Kind)) || database.IsRedisKind(database.ParseKind(cfg.Kind)) || database.ParseKind(cfg.Kind) == database.Elasticsearch {
		return "sample_table supports SQL connections only", true
	}
	limit := argInt(args, "limit", 20, 1, 200)
	qctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	sess, closeFn, err := connect.SQL(qctx, cfg, s.opts.Store, s.opts.Dir)
	if err != nil {
		return err.Error(), true
	}
	defer closeFn()
	nss, err := sess.Inspect(qctx)
	if err != nil {
		return err.Error(), true
	}
	var table *database.Table
	for _, n := range nss {
		if ns != "" && !strings.EqualFold(n.Name, ns) {
			continue
		}
		for _, t := range n.Tables {
			if strings.EqualFold(t.Name, tableName) {
				table = t
				ns = n.Name
				break
			}
		}
		if table != nil {
			break
		}
	}
	if table == nil {
		return fmt.Sprintf("table %q not found", tableName), true
	}
	orderBy := sess.OrderByPrimaryKey(table.PrimaryKey)
	res, err := sess.SelectRows(qctx, table.Qualified(database.ParseKind(cfg.Kind)), "", orderBy, limit, 0)
	if err != nil {
		return err.Error(), true
	}
	payload := map[string]any{
		"namespace": ns, "table": table.Name, "columns": res.Columns,
		"rows": res.Rows, "elapsedMs": res.Elapsed.Milliseconds(),
	}
	return jsonText(payload, nil)
}
