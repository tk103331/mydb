// Package cli implements MyDB's headless command line and MCP entry points.
package cli

import (
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"mydb/internal/connect"
	"mydb/internal/database"
	"mydb/internal/mcp"
	"mydb/internal/sqlutil"
	"mydb/internal/store"
)

type Options struct {
	Dir     string
	Secrets store.SecretStore
	Version string
	In      io.Reader
	Out     io.Writer
	Err     io.Writer
}

func (o *Options) defaults() {
	if o.Dir == "" {
		o.Dir = store.DefaultDir()
	}
	if o.Secrets == nil {
		o.Secrets = store.KeychainSecrets{Fallback: store.NewFileSecrets(filepath.Join(o.Dir, "secrets.json"))}
	}
	if o.Version == "" {
		o.Version = "dev"
	}
	if o.In == nil {
		o.In = os.Stdin
	}
	if o.Out == nil {
		o.Out = os.Stdout
	}
	if o.Err == nil {
		o.Err = os.Stderr
	}
}

// Run executes one CLI invocation and returns the process exit status.
func Run(args []string, opts Options) int {
	opts.defaults()
	if len(args) == 0 {
		usage(opts.Err)
		return 2
	}
	switch args[0] {
	case "version", "--version", "-v":
		fmt.Fprintf(opts.Out, "MyDB %s\n", opts.Version)
		return 0
	case "help", "--help", "-h":
		usage(opts.Out)
		return 0
	}
	st, err := store.Open(opts.Dir, opts.Secrets)
	if err != nil {
		fmt.Fprintln(opts.Err, "mydb:", err)
		return 1
	}
	var runErr error
	switch args[0] {
	case "connections":
		runErr = cmdConnections(args[1:], opts, st)
	case "config":
		runErr = cmdConfig(args[1:], opts, st)
	case "schema":
		runErr = cmdSchema(args[1:], opts, st)
	case "query":
		runErr = cmdQuery(args[1:], opts, st)
	case "dump":
		runErr = cmdDump(args[1:], opts, st)
	case "restore":
		runErr = cmdRestore(args[1:], opts, st)
	case "users":
		runErr = cmdUsers(args[1:], opts, st)
	case "mcp":
		runErr = cmdMCP(args[1:], opts, st)
	default:
		fmt.Fprintf(opts.Err, "mydb: unknown command %q\n\n", args[0])
		usage(opts.Err)
		return 2
	}
	if runErr != nil {
		fmt.Fprintln(opts.Err, "mydb:", runErr)
		return 1
	}
	return 0
}

func usage(w io.Writer) {
	fmt.Fprint(w, `MyDB — database client CLI

Usage:
  mydb [--version] [--help]
  mydb connections [--json]
  mydb config export [--out FILE] [--include-secrets]
  mydb config import <FILE>
  mydb schema <connection> [--namespace NAME] [--json]
  mydb query <connection> [--sql SQL | SQL] [--limit N] [--timeout SECONDS]
                   [--format table|json|csv] [--write]
  mydb dump <connection> [--namespace NAME] [--schema] [--data] [--out FILE]
  mydb restore <connection> --file FILE
  mydb users <connection> [--json]
  mydb mcp [--allow-write]

Connections are referenced by saved name or ID. Pass SQL on stdin when omitted.
Non-read-only SQL requires --write and is always rejected for read-only connections.
`)
}

func findConnection(st *store.Store, ref string) (store.Connection, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return store.Connection{}, errors.New("connection name or ID is required")
	}
	conns := st.Connections()
	var matches []store.Connection
	for _, c := range conns {
		if c.ID == ref || strings.EqualFold(c.Name, ref) {
			matches = append(matches, c)
		}
	}
	if len(matches) == 0 {
		return store.Connection{}, fmt.Errorf("connection %q not found", ref)
	}
	if len(matches) > 1 {
		var names []string
		for _, c := range matches {
			names = append(names, c.ID)
		}
		return store.Connection{}, fmt.Errorf("connection %q is ambiguous; use an ID: %s", ref, strings.Join(names, ", "))
	}
	return matches[0], nil
}

func cmdConnections(args []string, opts Options, st *store.Store) error {
	fs := flag.NewFlagSet("connections", flag.ContinueOnError)
	fs.SetOutput(opts.Err)
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	conns := st.Connections()
	if *asJSON {
		return writeJSON(opts.Out, conns)
	}
	tw := tabwriter.NewWriter(opts.Out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tNAME\tKIND\tTARGET\tMODE")
	for _, c := range conns {
		target := c.Host
		if c.File != "" {
			target = c.File
		} else if c.Database != "" {
			target += "/" + c.Database
		}
		mode := "read-write"
		if c.ReadOnly {
			mode = "read-only"
		}
		if c.Production {
			mode += ",production"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", c.ID, c.Name, database.ParseKind(c.Kind).Label(), target, mode)
	}
	return tw.Flush()
}

func cmdConfig(args []string, opts Options, st *store.Store) error {
	if len(args) == 0 {
		return errors.New("config requires export or import")
	}
	switch args[0] {
	case "export":
		fs := flag.NewFlagSet("config export", flag.ContinueOnError)
		fs.SetOutput(opts.Err)
		outPath := fs.String("out", "-", "output file (use - for stdout)")
		includeSecrets := fs.Bool("include-secrets", false, "include passwords in plain text")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		cfg := st.ExportConfig(*includeSecrets)
		data, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return err
		}
		data = append(data, '\n')
		if *outPath == "" || *outPath == "-" {
			_, err = opts.Out.Write(data)
			return err
		}
		path := *outPath
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		if filepath.Ext(path) == "" {
			path += ".json"
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return err
		}
		fmt.Fprintf(opts.Out, "Exported %d connection(s) to %s\n", len(cfg.Connections), path)
		return nil
	case "import":
		fs := flag.NewFlagSet("config import", flag.ContinueOnError)
		fs.SetOutput(opts.Err)
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("config import requires a JSON file")
		}
		data, err := os.ReadFile(fs.Arg(0))
		if err != nil {
			return err
		}
		if len(data) > 8<<20 {
			return errors.New("configuration file is too large (limit 8 MB)")
		}
		cfg, err := store.ParseConfig(data)
		if err != nil {
			return err
		}
		conns := make([]store.Connection, 0, len(cfg.Connections))
		for _, cc := range cfg.Connections {
			conn, err := normalizeCLIConnection(cc)
			if err != nil {
				return err
			}
			conns = append(conns, conn)
		}
		for _, conn := range conns {
			if _, err := st.SaveImportedConnection(conn); err != nil {
				return err
			}
		}
		if cfg.Settings != nil {
			if err := st.SaveSettings(*cfg.Settings); err != nil {
				return err
			}
		}
		if len(conns) > 0 && cfg.Settings != nil {
			fmt.Fprintf(opts.Out, "Imported %d connection(s) and preferences\n", len(conns))
		} else if len(conns) > 0 {
			fmt.Fprintf(opts.Out, "Imported %d connection(s)\n", len(conns))
		} else {
			fmt.Fprintln(opts.Out, "Imported preferences")
		}
		return nil
	default:
		return fmt.Errorf("unknown config command %q (use export or import)", args[0])
	}
}

func normalizeCLIConnection(cc store.ConfigConnection) (store.Connection, error) {
	conn := cc.Connection()
	name := strings.TrimSpace(conn.Name)
	if name == "" {
		name = conn.Kind
	}
	kind, ok := database.ParseKnownKind(conn.Kind)
	if !ok {
		return conn, fmt.Errorf("connection %q has unknown kind %q", name, conn.Kind)
	}
	conn.Kind = string(kind)
	if kind == database.SQLite {
		conn.File = strings.TrimSpace(conn.File)
		if conn.File == "" {
			return conn, fmt.Errorf("connection %q requires a file", name)
		}
	} else {
		conn.Host = strings.TrimSpace(conn.Host)
		if conn.Host == "" {
			return conn, fmt.Errorf("connection %q requires a host", name)
		}
		if conn.Port == 0 {
			conn.Port = kind.DefaultPort()
		}
	}
	if conn.SSLMode == "" {
		conn.SSLMode = kind.DefaultSSLMode()
	}
	switch {
	case database.IsRedisKind(kind):
		conn.Params = ""
		if db := strings.TrimSpace(conn.Database); db != "" {
			n, err := strconv.Atoi(db)
			if err != nil || n < 0 || n > 65535 {
				return conn, fmt.Errorf("connection %q has invalid Redis database %q", name, db)
			}
			conn.Database = strconv.Itoa(n)
		}
	case database.IsMongoKind(kind):
		conn.Params = strings.TrimPrefix(strings.TrimSpace(conn.Params), "?")
	default:
		conn.Params = strings.TrimPrefix(strings.TrimSpace(conn.Params), "?")
	}
	return conn, nil
}

func cmdSchema(args []string, opts Options, st *store.Store) error {
	if len(args) == 0 {
		return errors.New("schema requires a connection")
	}
	ref := args[0]
	fs := flag.NewFlagSet("schema", flag.ContinueOnError)
	fs.SetOutput(opts.Err)
	nsFilter := fs.String("namespace", "", "only this database/schema")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	cfg, err := findConnection(st, ref)
	if err != nil {
		return err
	}
	kind := database.ParseKind(cfg.Kind)
	if database.IsMongoKind(kind) || database.IsRedisKind(kind) || kind == database.Elasticsearch {
		return schemaNonSQL(cfg, kind, *nsFilter, *asJSON, opts, st)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	sess, closeFn, err := connect.SQL(ctx, cfg, st, opts.Dir)
	if err != nil {
		return err
	}
	defer closeFn()
	nss, err := sess.Inspect(ctx)
	if err != nil {
		return err
	}
	if *nsFilter != "" {
		var filtered []database.Namespace
		for _, n := range nss {
			if strings.EqualFold(n.Name, *nsFilter) {
				filtered = append(filtered, n)
			}
		}
		nss = filtered
	}
	for i := range nss {
		objects, _ := sess.ListObjects(ctx, nss[i].Name)
		// Keep the schema JSON useful without a second top-level field.
		if *asJSON {
			type nsOut struct {
				database.Namespace
				Objects []database.SchemaObject `json:"objects,omitempty"`
			}
			// Printed below with the collected objects.
			_ = objects
		}
		_ = objects
	}
	if *asJSON {
		type out struct {
			Namespaces []database.Namespace               `json:"namespaces"`
			Objects    map[string][]database.SchemaObject `json:"objects"`
		}
		value := out{Namespaces: nss, Objects: map[string][]database.SchemaObject{}}
		for _, n := range nss {
			value.Objects[n.Name], _ = sess.ListObjects(ctx, n.Name)
		}
		return writeJSON(opts.Out, value)
	}
	for _, n := range nss {
		fmt.Fprintf(opts.Out, "%s\n", n.Name)
		for _, t := range n.Tables {
			typ := "table"
			if t.IsView {
				typ = "view"
			}
			fmt.Fprintf(opts.Out, "  %s (%s)\n", t.Name, typ)
			for _, c := range t.Columns {
				var notes []string
				if c.PrimaryKey {
					notes = append(notes, "PK")
				}
				if !c.Nullable {
					notes = append(notes, "NOT NULL")
				}
				if c.HasDefault && c.Default != "" {
					notes = append(notes, "DEFAULT "+c.Default)
				}
				line := "    " + c.Name + " " + c.Type
				if len(notes) > 0 {
					line += "  [" + strings.Join(notes, ", ") + "]"
				}
				fmt.Fprintln(opts.Out, line)
			}
			for _, fk := range t.ForeignKeys {
				fmt.Fprintf(opts.Out, "    FK (%s) -> %s (%s)\n", strings.Join(fk.Columns, ","), fk.RefTable, strings.Join(fk.RefColumns, ","))
			}
			for _, ck := range t.Checks {
				fmt.Fprintf(opts.Out, "    CHECK %s\n", ck.Expression)
			}
		}
		objs, _ := sess.ListObjects(ctx, n.Name)
		for _, o := range objs {
			fmt.Fprintf(opts.Out, "  [%s] %s\n", o.Kind, o.Name)
		}
	}
	return nil
}

func schemaNonSQL(cfg store.Connection, kind database.Kind, ns string, asJSON bool, opts Options, st *store.Store) error {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	if kind == database.Elasticsearch {
		sess, closeFn, err := connect.ES(ctx, cfg, st, opts.Dir)
		if err != nil {
			return err
		}
		defer closeFn()
		indices, err := sess.ListIndices(ctx)
		if err != nil {
			return err
		}
		if asJSON {
			return writeJSON(opts.Out, indices)
		}
		for _, idx := range indices {
			if idx.StoreSize != "" {
				fmt.Fprintf(opts.Out, "%s  %d docs  %s  %s\n", idx.Name, idx.DocsCount, idx.StoreSize, idx.Health)
			} else {
				fmt.Fprintf(opts.Out, "%s  %d docs\n", idx.Name, idx.DocsCount)
			}
		}
		return nil
	}
	if database.IsMongoKind(kind) {
		sess, closeFn, err := connect.Mongo(ctx, cfg, st, opts.Dir)
		if err != nil {
			return err
		}
		defer closeFn()
		dbs := []string{ns}
		if ns == "" {
			dbs, err = sess.ListDatabases(ctx)
			if err != nil {
				return err
			}
		}
		type dbInfo struct {
			Name        string                     `json:"name"`
			Collections []database.MongoCollection `json:"collections"`
		}
		var out []dbInfo
		for _, db := range dbs {
			if db == "" {
				continue
			}
			cols, err := sess.ListCollections(ctx, db)
			if err != nil {
				return err
			}
			out = append(out, dbInfo{Name: db, Collections: cols})
		}
		if asJSON {
			return writeJSON(opts.Out, out)
		}
		for _, d := range out {
			fmt.Fprintln(opts.Out, d.Name)
			for _, c := range d.Collections {
				fmt.Fprintf(opts.Out, "  %s (%s)\n", c.Name, c.Type)
			}
		}
		return nil
	}
	sess, closeFn, err := connect.Redis(ctx, cfg, st, opts.Dir)
	if err != nil {
		return err
	}
	defer closeFn()
	keys, _, _, err := sess.ScanKeys(ctx, "*", 0, 500)
	if err != nil {
		return err
	}
	if asJSON {
		return writeJSON(opts.Out, keys)
	}
	for _, k := range keys {
		fmt.Fprintf(opts.Out, "%s  %s\n", k.Type, k.Key)
	}
	return nil
}

type jsonResult struct {
	SQL         string   `json:"sql"`
	Columns     []string `json:"columns,omitempty"`
	ColumnTypes []string `json:"columnTypes,omitempty"`
	Rows        [][]any  `json:"rows,omitempty"`
	Affected    int64    `json:"affectedRows,omitempty"`
	LastID      int64    `json:"lastInsertId,omitempty"`
	Truncated   bool     `json:"truncated,omitempty"`
	DurationMS  int64    `json:"durationMs"`
	Error       string   `json:"error,omitempty"`
}

func valueJSON(v database.Value) any {
	if v.Null {
		return nil
	}
	if v.Binary {
		return "base64:" + base64.StdEncoding.EncodeToString([]byte(v.Text))
	}
	return v.Text
}

func resultJSON(r database.StatementResult) jsonResult {
	out := jsonResult{
		SQL: r.SQL, Columns: r.Columns, ColumnTypes: r.ColumnTypes,
		Affected: r.RowsAffected, LastID: r.LastInsertID,
		Truncated: r.Truncated, DurationMS: r.Duration.Milliseconds(),
	}
	if r.Err != nil {
		out.Error = r.Err.Error()
	}
	for _, row := range r.Rows {
		vals := make([]any, len(row))
		for i, v := range row {
			vals[i] = valueJSON(v)
		}
		out.Rows = append(out.Rows, vals)
	}
	return out
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func cmdQuery(args []string, opts Options, st *store.Store) error {
	if len(args) == 0 {
		return errors.New("query requires a connection")
	}
	ref := args[0]
	fs := flag.NewFlagSet("query", flag.ContinueOnError)
	fs.SetOutput(opts.Err)
	sqlFlag := fs.String("sql", "", "SQL to execute")
	limit := fs.Int("limit", 200, "maximum rows per result set")
	timeout := fs.Int("timeout", 30, "timeout in seconds")
	format := fs.String("format", "table", "output format: table, json or csv")
	write := fs.Bool("write", false, "allow non-read-only SQL")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	script := *sqlFlag
	if script == "" && fs.NArg() > 0 {
		script = strings.Join(fs.Args(), " ")
	}
	if script == "" {
		data, err := io.ReadAll(opts.In)
		if err != nil {
			return err
		}
		script = string(data)
	}
	if strings.TrimSpace(script) == "" {
		return errors.New("no SQL supplied")
	}
	cfg, err := findConnection(st, ref)
	if err != nil {
		return err
	}
	kind := database.ParseKind(cfg.Kind)
	if database.IsMongoKind(kind) || database.IsRedisKind(kind) || kind == database.Elasticsearch {
		return errors.New("query command currently supports SQL connections only; use the desktop UI for MongoDB, Redis and Elasticsearch")
	}
	if *limit <= 0 {
		return errors.New("--limit must be positive")
	}
	if *timeout < 0 {
		return errors.New("--timeout must not be negative")
	}
	if cfg.ReadOnly && !sqlutil.ReadOnly(script, kind.Dialect()) {
		return errors.New("connection is read-only; only read-only SQL is allowed")
	}
	if !*write && !sqlutil.ReadOnly(script, kind.Dialect()) {
		return errors.New("non-read-only SQL requires --write")
	}
	ctx := context.Background()
	var cancel context.CancelFunc
	if *timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, time.Duration(*timeout)*time.Second)
		defer cancel()
	}
	sess, closeFn, err := connect.SQL(ctx, cfg, st, opts.Dir)
	if err != nil {
		return err
	}
	defer closeFn()
	res := sess.Execute(ctx, script, *limit)
	switch strings.ToLower(*format) {
	case "json":
		type payload struct {
			Results   []jsonResult `json:"results"`
			Error     string       `json:"error,omitempty"`
			Cancelled bool         `json:"cancelled,omitempty"`
			TimedOut  bool         `json:"timedOut,omitempty"`
		}
		p := payload{Results: make([]jsonResult, 0, len(res.Results)), Cancelled: res.Cancelled, TimedOut: res.TimedOut}
		if res.Err != nil {
			p.Error = res.Err.Error()
		}
		for _, r := range res.Results {
			p.Results = append(p.Results, resultJSON(r))
		}
		if err := writeJSON(opts.Out, p); err != nil {
			return err
		}
	case "csv":
		for idx, r := range res.Results {
			if idx > 0 {
				fmt.Fprintln(opts.Out)
			}
			if len(r.Columns) > 0 {
				w := csv.NewWriter(opts.Out)
				_ = w.Write(r.Columns)
				for _, row := range r.Rows {
					rec := make([]string, len(row))
					for i, v := range row {
						if v.Null {
							rec[i] = ""
						} else {
							rec[i] = v.Display()
						}
					}
					_ = w.Write(rec)
				}
				w.Flush()
				if err := w.Error(); err != nil {
					return err
				}
			} else {
				fmt.Fprintf(opts.Out, "%d row(s) affected\n", r.RowsAffected)
			}
		}
	case "table":
		for idx, r := range res.Results {
			if idx > 0 {
				fmt.Fprintln(opts.Out)
			}
			if r.Err != nil {
				fmt.Fprintf(opts.Err, "error: %v\n", r.Err)
				continue
			}
			if len(r.Columns) > 0 {
				tw := tabwriter.NewWriter(opts.Out, 0, 4, 2, ' ', 0)
				fmt.Fprintln(tw, strings.Join(r.Columns, "\t"))
				for _, row := range r.Rows {
					cells := make([]string, len(row))
					for i, v := range row {
						if v.Null {
							cells[i] = "NULL"
						} else {
							cells[i] = sanitizeCell(v.Display())
						}
					}
					fmt.Fprintln(tw, strings.Join(cells, "\t"))
				}
				if err := tw.Flush(); err != nil {
					return err
				}
				if r.Truncated {
					fmt.Fprintf(opts.Out, "(truncated at %d rows)\n", *limit)
				}
			} else {
				fmt.Fprintf(opts.Out, "%d row(s) affected\n", r.RowsAffected)
			}
		}
	default:
		return fmt.Errorf("unknown format %q (use table, json or csv)", *format)
	}
	if res.Err != nil {
		return res.Err
	}
	return nil
}

func sanitizeCell(s string) string {
	s = strings.ReplaceAll(s, "\t", " ")
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return s
}

func cmdDump(args []string, opts Options, st *store.Store) error {
	if len(args) == 0 {
		return errors.New("dump requires a connection")
	}
	ref := args[0]
	fs := flag.NewFlagSet("dump", flag.ContinueOnError)
	fs.SetOutput(opts.Err)
	ns := fs.String("namespace", "", "database/schema to dump")
	schema := fs.Bool("schema", false, "include schema")
	data := fs.Bool("data", false, "include data")
	outPath := fs.String("out", "", "output file (use - for stdout)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	cfg, err := findConnection(st, ref)
	if err != nil {
		return err
	}
	if k := database.ParseKind(cfg.Kind); database.IsMongoKind(k) || database.IsRedisKind(k) || k == database.Elasticsearch {
		return errors.New("dump supports SQL connections only")
	}
	includeSchema, includeData := *schema, *data
	if !includeSchema && !includeData {
		includeSchema, includeData = true, true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	sess, closeFn, err := connect.SQL(ctx, cfg, st, opts.Dir)
	if err != nil {
		return err
	}
	defer closeFn()
	var out io.Writer = opts.Out
	var file *os.File
	if *outPath != "" && *outPath != "-" {
		if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil && filepath.Dir(*outPath) != "." {
			return err
		}
		file, err = os.OpenFile(*outPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer file.Close()
		out = file
	}
	stats, err := sess.DumpSQL(ctx, out, database.DumpOptions{
		Namespace: *ns, IncludeSchema: includeSchema, IncludeData: includeData,
		Progress: func(p database.DumpProgress) {
			if *outPath == "" || *outPath == "-" {
				fmt.Fprintf(opts.Err, "\r[%d/%d] %s (%d rows)", p.TablesDone, p.Tables, p.Table, p.Rows)
			}
		},
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(opts.Err, "dumped %d tables, %d views, %d rows\n", stats.Tables, stats.Views, stats.Rows)
	return nil
}

func cmdRestore(args []string, opts Options, st *store.Store) error {
	if len(args) == 0 {
		return errors.New("restore requires a connection")
	}
	ref := args[0]
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	fs.SetOutput(opts.Err)
	file := fs.String("file", "", "SQL backup file")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if strings.TrimSpace(*file) == "" {
		return errors.New("--file is required")
	}
	cfg, err := findConnection(st, ref)
	if err != nil {
		return err
	}
	if cfg.ReadOnly {
		return errors.New("connection is read-only")
	}
	kind := database.ParseKind(cfg.Kind)
	if database.IsMongoKind(kind) || database.IsRedisKind(kind) || kind == database.Elasticsearch {
		return errors.New("restore supports SQL connections only")
	}
	data, err := os.ReadFile(*file)
	if err != nil {
		return err
	}
	stmts := sqlutil.SplitRestoreScript(string(data), kind.Dialect())
	if len(stmts) == 0 {
		return errors.New("backup contains no executable SQL statements")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	sess, closeFn, err := connect.SQL(ctx, cfg, st, opts.Dir)
	if err != nil {
		return err
	}
	defer closeFn()
	worker := sess.NewEditor()
	defer worker.Close()
	for i, stmt := range stmts {
		stmtCtx, stmtCancel := context.WithTimeout(ctx, 2*time.Minute)
		res, _ := worker.Run(stmtCtx, stmt, 0, false)
		stmtCancel()
		if res.Err != nil {
			return fmt.Errorf("statement %d failed: %w", i+1, res.Err)
		}
	}
	fmt.Fprintf(opts.Err, "restored %d statements\n", len(stmts))
	return nil
}

func cmdUsers(args []string, opts Options, st *store.Store) error {
	if len(args) == 0 {
		return errors.New("users requires a connection")
	}
	ref := args[0]
	fs := flag.NewFlagSet("users", flag.ContinueOnError)
	fs.SetOutput(opts.Err)
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	cfg, err := findConnection(st, ref)
	if err != nil {
		return err
	}
	if k := database.ParseKind(cfg.Kind); database.IsMongoKind(k) || database.IsRedisKind(k) || k == database.Elasticsearch {
		return errors.New("users supports SQL connections only")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	sess, closeFn, err := connect.SQL(ctx, cfg, st, opts.Dir)
	if err != nil {
		return err
	}
	defer closeFn()
	users, err := sess.ListUsers(ctx)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(opts.Out, users)
	}
	tw := tabwriter.NewWriter(opts.Out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tHOST\tTYPE\tSTATUS\tSUPERUSER")
	for _, u := range users {
		super := ""
		if u.Superuser {
			super = "yes"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", u.Name, u.Host, u.Type, u.Status, super)
	}
	return tw.Flush()
}

func cmdMCP(args []string, opts Options, st *store.Store) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(opts.Err)
	allowWrite := fs.Bool("allow-write", false, "allow write SQL and write tools")
	if err := fs.Parse(args); err != nil {
		return err
	}
	server := mcp.New(mcp.Options{
		Store: st, Dir: opts.Dir, Version: opts.Version,
		AllowWrite: *allowWrite, In: opts.In, Out: opts.Out, Err: opts.Err,
	})
	return server.Serve(context.Background())
}
