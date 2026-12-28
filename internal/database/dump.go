package database

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
)

// DumpOptions chooses what DumpSQL writes: the CREATE statements, the INSERT
// statements for table rows, or both. Namespace empty picks the first user
// namespace (e.g. main, public or the first database).
type DumpOptions struct {
	Namespace     string
	IncludeSchema bool
	IncludeData   bool
	// Progress, when set, is called while tables are being written so a UI
	// can show which table is being exported and how many rows were written.
	// It is called from the goroutine running DumpSQL.
	Progress func(DumpProgress)
}

// DumpProgress reports how far a running dump has got.
type DumpProgress struct {
	Table      string // table currently being written
	TablesDone int    // tables finished so far
	Tables     int    // tables in this dump
	Rows       int64  // rows written so far
}

// DumpStats summarizes a dump.
type DumpStats struct {
	Tables    int   // tables written
	Views     int   // views written
	Indexes   int   // standalone CREATE INDEX statements written
	Triggers  int   // triggers written
	Sequences int   // sequences written
	Functions int   // functions written
	Rows      int64 // rows written as INSERT values
}

// DumpSQL writes a SQL script for one namespace: CREATE statements for its
// tables and views and, when requested, INSERT statements for every table's
// rows. It streams rows across the supported SQL engines.
func (s *Session) DumpSQL(ctx context.Context, w io.Writer, opts DumpOptions) (DumpStats, error) {
	var stats DumpStats
	if !opts.IncludeSchema && !opts.IncludeData {
		return stats, errors.New("nothing to dump: enable schema, data or both")
	}
	switch s.kind {
	case SQLite, LibSQL, MySQL, MariaDB, TiDB, OceanBase, SingleStore, StarRocks, Doris, Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum, CrateDB, Materialize, RisingWave, Snowflake, Firebird, Trino, Presto, Vertica, HANA, Databricks, Exasol, MonetDB, Athena, SQLServer, Oracle, ClickHouse:
	default:
		return stats, fmt.Errorf("%s does not support SQL dumps", s.kind.Label())
	}
	nss, err := s.Inspect(ctx)
	if err != nil {
		return stats, err
	}
	nsName := strings.TrimSpace(opts.Namespace)
	if nsName == "" && len(nss) > 0 {
		nsName = nss[0].Name
		for _, ns := range nss {
			if !isSystemNamespace(ns.Name) {
				nsName = ns.Name
				break
			}
		}
	}
	var ns *Namespace
	for i := range nss {
		if nss[i].Name == nsName {
			ns = &nss[i]
			break
		}
	}
	if ns == nil {
		return stats, fmt.Errorf("namespace %q not found", nsName)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "-- MyDB SQL dump\n-- Engine: %s\n-- Namespace: %s\n\n", s.kind.Label(), ns.Name)
	if opts.IncludeData {
		switch s.kind {
		case MySQL, MariaDB, TiDB, OceanBase, SingleStore:
			b.WriteString("SET FOREIGN_KEY_CHECKS=0;\n\n")
		case SQLite, LibSQL:
			b.WriteString("PRAGMA foreign_keys=OFF;\n\n")
		}
	}
	if _, err := io.WriteString(w, b.String()); err != nil {
		return stats, err
	}

	var dataTables []*Table
	var views []*Table
	for _, t := range ns.Tables {
		if !t.IsView {
			dataTables = append(dataTables, t)
		}
	}
	report := func(table string, done int) {
		if opts.Progress != nil {
			opts.Progress(DumpProgress{Table: table, TablesDone: done, Tables: len(dataTables), Rows: stats.Rows})
		}
	}
	for ti, t := range ns.Tables {
		if t.IsView {
			views = append(views, t)
			continue
		}
		if err := ctx.Err(); err != nil {
			return stats, err
		}
		if opts.IncludeData {
			report(t.Name, ti)
		}
		if opts.IncludeSchema {
			ddl, err := s.DDL(ctx, t)
			if err != nil {
				return stats, fmt.Errorf("ddl for %s: %w", t.Name, err)
			}
			if _, err := fmt.Fprintf(w, "--\n-- Table %s\n--\n\n%s\n\n", t.Name, ensureSemicolon(ddl)); err != nil {
				return stats, err
			}
		}
		if opts.IncludeData {
			if _, err := fmt.Fprintf(w, "--\n-- Data for %s\n--\n\n", t.Name); err != nil {
				return stats, err
			}
			err := s.dumpTableData(ctx, w, t, &stats, func(rows int64) {
				if opts.Progress != nil {
					opts.Progress(DumpProgress{Table: t.Name, TablesDone: ti, Tables: len(dataTables), Rows: stats.Rows})
				}
			})
			if err != nil {
				return stats, fmt.Errorf("data for %s: %w", t.Name, err)
			}
		}
		stats.Tables++
		if opts.IncludeData {
			report("", stats.Tables)
		}
	}
	if opts.IncludeSchema {
		for _, t := range views {
			if err := ctx.Err(); err != nil {
				return stats, err
			}
			ddl, err := s.DDL(ctx, t)
			if err != nil {
				return stats, fmt.Errorf("ddl for view %s: %w", t.Name, err)
			}
			if _, err := fmt.Fprintf(w, "--\n-- View %s\n--\n\n%s\n\n", t.Name, ensureSemicolon(ddl)); err != nil {
				return stats, err
			}
			stats.Views++
		}
	}
	if opts.IncludeSchema {
		if err := s.dumpExtras(ctx, w, ns.Name, ns.Tables, &stats); err != nil {
			return stats, err
		}
	}
	if opts.IncludeData {
		switch s.kind {
		case MySQL, MariaDB, TiDB, OceanBase, SingleStore:
			if _, err := io.WriteString(w, "SET FOREIGN_KEY_CHECKS=1;\n"); err != nil {
				return stats, err
			}
		case SQLite, LibSQL:
			if _, err := io.WriteString(w, "PRAGMA foreign_keys=ON;\n"); err != nil {
				return stats, err
			}
		}
	}
	return stats, nil
}

// dumpExtras writes schema objects that are not part of a table's
// CREATE TABLE statement: sequences and functions (PostgreSQL), indexes,
// triggers and functions, depending on the engine. Indexes already included
// in a table's DDL (MySQL, MariaDB, ClickHouse) are not repeated.
func (s *Session) dumpExtras(ctx context.Context, w io.Writer, ns string, tables []*Table, stats *DumpStats) error {
	switch s.kind {
	case SQLServer, Oracle, CockroachDB:
		// Index definitions come from the catalog inspection; tables and
		// views were already written above.
		for _, t := range tables {
			if t.IsView {
				continue
			}
			for _, idx := range t.Indexes {
				if idx.Definition == "" {
					continue
				}
				if _, err := fmt.Fprintf(w, "--\n-- Index %s on %s\n--\n\n%s\n\n", idx.Name, t.Name, ensureSemicolon(idx.Definition)); err != nil {
					return err
				}
				stats.Indexes++
			}
		}
	case SQLite, LibSQL:
		for _, item := range []struct {
			typ, label string
			count      *int
		}{
			{"index", "Index", &stats.Indexes},
			{"trigger", "Trigger", &stats.Triggers},
		} {
			if err := ctx.Err(); err != nil {
				return err
			}
			q := `SELECT name, sql FROM ` + s.kind.QuoteIdent(ns) + `.sqlite_master WHERE type = ? AND sql IS NOT NULL AND name NOT LIKE 'sqlite_%' ORDER BY name`
			rows, err := s.db.QueryContext(ctx, q, item.typ)
			if err != nil {
				return fmt.Errorf("reading %ss: %w", item.typ, err)
			}
			type obj struct{ name, ddl string }
			var objs []obj
			for rows.Next() {
				var o obj
				if err := rows.Scan(&o.name, &o.ddl); err != nil {
					rows.Close()
					return err
				}
				objs = append(objs, o)
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return err
			}
			rows.Close()
			for _, o := range objs {
				if _, err := fmt.Fprintf(w, "--\n-- %s %s\n--\n\n%s\n\n", item.label, o.name, ensureSemicolon(o.ddl)); err != nil {
					return err
				}
				*item.count++
			}
		}
	case Postgres, YugabyteDB, TimescaleDB:
		if err := s.dumpPostgresSequences(ctx, w, ns, stats); err != nil {
			return err
		}
		// Functions come before triggers that reference them.
		rows, err := s.db.QueryContext(ctx, `
			SELECT p.oid::regprocedure::text, pg_get_functiondef(p.oid)
			FROM pg_proc p
			JOIN pg_namespace n ON n.oid = p.pronamespace
			WHERE n.nspname = $1 AND p.prokind = 'f'
			  AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.objid = p.oid AND d.deptype = 'e')
			ORDER BY p.proname, p.oid`, ns)
		if err != nil {
			return fmt.Errorf("reading functions: %w", err)
		}
		var funcs []struct{ name, ddl string }
		for rows.Next() {
			var f struct{ name, ddl string }
			if err := rows.Scan(&f.name, &f.ddl); err != nil {
				rows.Close()
				return err
			}
			funcs = append(funcs, f)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		for _, f := range funcs {
			if _, err := fmt.Fprintf(w, "--\n-- Function %s\n--\n\n%s\n\n", f.name, ensureSemicolon(f.ddl)); err != nil {
				return err
			}
			stats.Functions++
		}
		// Indexes that do not back a constraint (primary key, unique, ...).
		rows, err = s.db.QueryContext(ctx, `
			SELECT i.indexname, i.indexdef
			FROM pg_indexes i
			WHERE i.schemaname = $1
			  AND NOT EXISTS (
			    SELECT 1 FROM pg_constraint c
			    JOIN pg_class ic ON ic.oid = c.conindid
			    JOIN pg_namespace n ON n.oid = ic.relnamespace
			    WHERE n.nspname = i.schemaname AND ic.relname = i.indexname
			  )
			ORDER BY i.tablename, i.indexname`, ns)
		if err != nil {
			return fmt.Errorf("reading indexes: %w", err)
		}
		var idxs []struct{ name, ddl string }
		for rows.Next() {
			var x struct{ name, ddl string }
			if err := rows.Scan(&x.name, &x.ddl); err != nil {
				rows.Close()
				return err
			}
			idxs = append(idxs, x)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		for _, x := range idxs {
			if _, err := fmt.Fprintf(w, "--\n-- Index %s\n--\n\n%s\n\n", x.name, ensureSemicolon(x.ddl)); err != nil {
				return err
			}
			stats.Indexes++
		}
		// User triggers (not the internal ones that enforce constraints).
		rows, err = s.db.QueryContext(ctx, `
			SELECT t.tgname, pg_get_triggerdef(t.oid)
			FROM pg_trigger t
			JOIN pg_class c ON c.oid = t.tgrelid
			JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = $1 AND NOT t.tgisinternal
			ORDER BY c.relname, t.tgname`, ns)
		if err != nil {
			return fmt.Errorf("reading triggers: %w", err)
		}
		var trigs []struct{ name, ddl string }
		for rows.Next() {
			var x struct{ name, ddl string }
			if err := rows.Scan(&x.name, &x.ddl); err != nil {
				rows.Close()
				return err
			}
			trigs = append(trigs, x)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		for _, x := range trigs {
			if _, err := fmt.Fprintf(w, "--\n-- Trigger %s\n--\n\n%s\n\n", x.name, ensureSemicolon(x.ddl)); err != nil {
				return err
			}
			stats.Triggers++
		}
	case MySQL, MariaDB, TiDB, OceanBase, SingleStore:
		// Table indexes are already part of SHOW CREATE TABLE. Dump triggers
		// from information_schema, wrapped in DELIMITER directives for the
		// mysql command-line client when their bodies contain semicolons.
		rows, err := s.db.QueryContext(ctx, `
			SELECT TRIGGER_NAME, ACTION_TIMING, EVENT_MANIPULATION, EVENT_OBJECT_TABLE, ACTION_STATEMENT
			FROM information_schema.TRIGGERS
			WHERE TRIGGER_SCHEMA = ?
			ORDER BY EVENT_OBJECT_TABLE, ACTION_ORDER, TRIGGER_NAME`, ns)
		if err != nil {
			return fmt.Errorf("reading triggers: %w", err)
		}
		type trig struct{ name, timing, event, table, body string }
		var trigs []trig
		for rows.Next() {
			var t trig
			if err := rows.Scan(&t.name, &t.timing, &t.event, &t.table, &t.body); err != nil {
				rows.Close()
				return err
			}
			trigs = append(trigs, t)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		for _, t := range trigs {
			stmt := fmt.Sprintf("CREATE TRIGGER %s %s %s ON %s FOR EACH ROW %s",
				s.kind.QuoteIdent(t.name), t.timing, t.event, s.kind.QuoteIdent(t.table), strings.TrimSpace(t.body))
			stmt = ensureSemicolon(stmt)
			if strings.Contains(t.body, ";") {
				if _, err := fmt.Fprintf(w, "--\n-- Trigger %s\n--\n\nDELIMITER ;;\n%s;;\nDELIMITER ;\n\n", t.name, strings.TrimRight(stmt, ";\n ")); err != nil {
					return err
				}
			} else if _, err := fmt.Fprintf(w, "--\n-- Trigger %s\n--\n\n%s\n\n", t.name, stmt); err != nil {
				return err
			}
			stats.Triggers++
		}
	}
	return nil
}

// dumpPostgresSequences writes sequences that are not owned by a table
// column (identity and serial sequences are created with their table).
func (s *Session) dumpPostgresSequences(ctx context.Context, w io.Writer, ns string, stats *DumpStats) error {
	rows, err := s.db.QueryContext(ctx, `
		SELECT s.sequencename, s.data_type, s.start_value, s.min_value, s.max_value, s.increment_by, s.cycle
		FROM pg_sequences s
		WHERE s.schemaname = $1
		  AND NOT EXISTS (
		    SELECT 1 FROM pg_depend d
		    JOIN pg_class c ON c.oid = d.objid
		    JOIN pg_namespace n ON n.oid = c.relnamespace
		    WHERE c.relkind = 'S' AND c.relname = s.sequencename AND n.nspname = s.schemaname
		      AND d.deptype IN ('i', 'a')
		  )
		ORDER BY s.sequencename`, ns)
	if err != nil {
		return fmt.Errorf("reading sequences: %w", err)
	}
	defer rows.Close()
	type seq struct {
		name, dataType        string
		start, min, max, incr sql.NullInt64
		cycle                 bool
	}
	var seqs []seq
	for rows.Next() {
		var x seq
		if err := rows.Scan(&x.name, &x.dataType, &x.start, &x.min, &x.max, &x.incr, &x.cycle); err != nil {
			return err
		}
		seqs = append(seqs, x)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, x := range seqs {
		var b strings.Builder
		fmt.Fprintf(&b, "CREATE SEQUENCE %s", s.kind.QuoteQualified(ns, x.name))
		if x.dataType != "" {
			fmt.Fprintf(&b, " AS %s", x.dataType)
		}
		if x.incr.Valid {
			fmt.Fprintf(&b, " INCREMENT BY %d", x.incr.Int64)
		}
		if x.min.Valid {
			fmt.Fprintf(&b, " MINVALUE %d", x.min.Int64)
		}
		if x.max.Valid {
			fmt.Fprintf(&b, " MAXVALUE %d", x.max.Int64)
		}
		if x.start.Valid {
			fmt.Fprintf(&b, " START WITH %d", x.start.Int64)
		}
		if x.cycle {
			b.WriteString(" CYCLE")
		}
		b.WriteString(";")
		if _, err := fmt.Fprintf(w, "--\n-- Sequence %s\n--\n\n%s\n\n", x.name, b.String()); err != nil {
			return err
		}
		stats.Sequences++
	}
	return nil
}

func isSystemNamespace(name string) bool {
	switch strings.ToLower(name) {
	case "information_schema", "pg_catalog", "mysql", "performance_schema", "sys", "system", "pg_toast":
		return true
	}
	return false
}

func ensureSemicolon(ddl string) string {
	ddl = strings.TrimSpace(ddl)
	ddl = strings.TrimRight(ddl, ";")
	return ddl + ";"
}

func (s *Session) dumpTableData(ctx context.Context, w io.Writer, t *Table, stats *DumpStats, progress func(rows int64)) error {
	// Use the inspected columns as the allowlist: computed columns that the
	// driver returns from SELECT * but that cannot be inserted are left out.
	allowed := map[string]bool{}
	for _, c := range t.Columns {
		if !c.Generated {
			allowed[c.Name] = true
		}
	}
	rows, err := s.db.QueryContext(ctx, "SELECT * FROM "+t.Qualified(s.kind))
	if err != nil {
		return err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return err
	}
	var keep []int
	var names []string
	for i, name := range cols {
		if allowed[name] {
			keep = append(keep, i)
			names = append(names, name)
		}
	}
	if len(keep) == 0 {
		return nil
	}
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = s.kind.QuoteIdent(n)
	}
	header := "INSERT INTO " + t.Qualified(s.kind) + " (" + strings.Join(quoted, ", ") + ") VALUES "

	raw := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range raw {
		ptrs[i] = &raw[i]
	}
	const batchSize = 50
	var batch []string
	wrote := false
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		stmt := header + strings.Join(batch, ", ") + ";\n"
		if _, err := io.WriteString(w, stmt); err != nil {
			return err
		}
		batch = batch[:0]
		wrote = true
		return nil
	}
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return err
		}
		for i := range raw {
			raw[i] = nil
		}
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		vals := make([]string, len(keep))
		for j, idx := range keep {
			vals[j] = s.dumpLiteral(raw[idx])
		}
		batch = append(batch, "("+strings.Join(vals, ", ")+")")
		stats.Rows++
		if progress != nil && stats.Rows%100 == 0 {
			progress(stats.Rows)
		}
		if len(batch) >= batchSize {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := flush(); err != nil {
		return err
	}
	if wrote {
		if _, err := io.WriteString(w, "\n"); err != nil {
			return err
		}
	}
	return nil
}

// dumpLiteral renders one value as a SQL literal for the session's engine.
func (s *Session) dumpLiteral(raw any) string {
	if raw == nil {
		return "NULL"
	}
	switch x := raw.(type) {
	case int:
		return strconv.Itoa(x)
	case int8:
		return strconv.FormatInt(int64(x), 10)
	case int16:
		return strconv.FormatInt(int64(x), 10)
	case int32:
		return strconv.FormatInt(int64(x), 10)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint:
		return strconv.FormatUint(uint64(x), 10)
	case uint8:
		return strconv.FormatUint(uint64(x), 10)
	case uint16:
		return strconv.FormatUint(uint64(x), 10)
	case uint32:
		return strconv.FormatUint(uint64(x), 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return s.quoteString(strconv.FormatFloat(x, 'g', -1, 64))
		}
		return strconv.FormatFloat(x, 'g', -1, 64)
	case float32:
		return s.dumpLiteral(float64(x))
	case bool:
		if s.kind == Postgres || s.kind == CockroachDB || s.kind == Redshift || s.kind == YugabyteDB || s.kind == TimescaleDB || s.kind == Greenplum || s.kind == CrateDB || s.kind == Materialize || s.kind == RisingWave || s.kind == Snowflake || s.kind == Firebird || s.kind == Trino || s.kind == Presto || s.kind == Vertica || s.kind == HANA || s.kind == Databricks || s.kind == Exasol || s.kind == MonetDB || s.kind == Athena {
			if x {
				return "TRUE"
			}
			return "FALSE"
		}
		if x {
			return "1"
		}
		return "0"
	case time.Time:
		switch s.kind {
		case MySQL, MariaDB, TiDB, OceanBase, SingleStore, StarRocks, Doris, Snowflake, Firebird, Vertica, HANA, Databricks, Exasol, MonetDB:
			return s.quoteString(x.Format("2006-01-02 15:04:05.999999"))
		case Trino, Presto, Athena:
			return "TIMESTAMP " + s.quoteString(x.Format("2006-01-02 15:04:05.999999"))
		case Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum, CrateDB, Materialize, RisingWave:
			return s.quoteString(x.Format(time.RFC3339Nano))
		case ClickHouse:
			return s.quoteString(x.Format("2006-01-02 15:04:05"))
		case SQLServer, Oracle:
			return s.quoteString(x.Format("2006-01-02 15:04:05.999999999"))
		default:
			return s.quoteString(x.Format("2006-01-02 15:04:05.999999999Z07:00"))
		}
	case string:
		return s.quoteString(x)
	case []byte:
		v := makeValue(x)
		if !v.Binary {
			return s.quoteString(v.Text)
		}
		hexStr := hex.EncodeToString(x)
		switch s.kind {
		case Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum, CrateDB, Materialize, RisingWave:
			return `'\x` + hexStr + `'`
		case ClickHouse:
			return "unhex('" + hexStr + "')"
		case Oracle:
			return "hextoraw('" + hexStr + "')"
		case SQLServer:
			return "0x" + hexStr
		default:
			return "X'" + hexStr + "'"
		}
	default:
		v := makeValue(raw)
		if v.Null {
			return "NULL"
		}
		return s.quoteString(v.Text)
	}
}

// quoteString quotes text for the session's engine, escaping quotes and
// control characters.
func (s *Session) quoteString(text string) string {
	switch s.kind {
	case MySQL, MariaDB, TiDB, OceanBase, SingleStore, StarRocks, Doris, Databricks, ClickHouse:
		var b strings.Builder
		b.Grow(len(text) + 2)
		b.WriteByte('\'')
		for _, r := range text {
			switch r {
			case '\\':
				b.WriteString(`\\`)
			case '\'':
				b.WriteString(`\'`)
			case 0:
				b.WriteString(`\0`)
			case '\n':
				b.WriteString(`\n`)
			case '\r':
				b.WriteString(`\r`)
			case '\t':
				b.WriteString(`\t`)
			case 26:
				b.WriteString(`\Z`)
			default:
				b.WriteRune(r)
			}
		}
		b.WriteByte('\'')
		return b.String()
	case SQLServer:
		return "N'" + strings.ReplaceAll(text, "'", "''") + "'"
	default:
		return "'" + strings.ReplaceAll(text, "'", "''") + "'"
	}
}

// FormatInsert returns a single INSERT statement for one row using the
// engine's literal syntax. qualifiedTable must already be quoted for kind.
func FormatInsert(kind Kind, qualifiedTable string, columns []string, row []Value) string {
	s := &Session{kind: kind}
	quoted := make([]string, len(columns))
	for i, c := range columns {
		quoted[i] = kind.QuoteIdent(c)
	}
	vals := make([]string, len(row))
	for i, v := range row {
		switch {
		case v.Null:
			vals[i] = "NULL"
		case v.Raw != nil:
			vals[i] = s.dumpLiteral(v.Raw)
		default:
			vals[i] = s.quoteString(v.Text)
		}
	}
	return "INSERT INTO " + qualifiedTable + " (" + strings.Join(quoted, ", ") + ") VALUES (" + strings.Join(vals, ", ") + ");"
}
