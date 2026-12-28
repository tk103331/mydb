package database

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"mydb/internal/sqlutil"
)

// Column describes a table or view column.
type Column struct {
	Name          string `json:"name"`
	Type          string `json:"type"`
	Nullable      bool   `json:"nullable"`
	Default       string `json:"default,omitempty"`
	HasDefault    bool   `json:"hasDefault,omitempty"`
	PrimaryKey    bool   `json:"primaryKey,omitempty"`
	AutoIncrement bool   `json:"autoIncrement,omitempty"`
	Generated     bool   `json:"generated,omitempty"` // computed column: omitted from INSERT dumps and row inserts
	Comment       string `json:"comment,omitempty"`
	Position      int    `json:"position"`
}

// Index describes an index or unique constraint on a table.
type Index struct {
	Name       string   `json:"name"`
	Columns    []string `json:"columns,omitempty"`
	Unique     bool     `json:"unique,omitempty"`
	Primary    bool     `json:"primary,omitempty"`
	Definition string   `json:"definition,omitempty"`
}

// Table describes a table or view and its columns.
type Table struct {
	Namespace      string            `json:"namespace"`
	Name           string            `json:"name"`
	IsView         bool              `json:"isView,omitempty"`
	Columns        []Column          `json:"columns"`
	PrimaryKey     []string          `json:"primaryKey,omitempty"`
	PrimaryKeyName string            `json:"primaryKeyName,omitempty"`
	Indexes        []Index           `json:"indexes,omitempty"`
	ForeignKeys    []ForeignKey      `json:"foreignKeys,omitempty"`
	Checks         []CheckConstraint `json:"checks,omitempty"`
	DDL            string            `json:"ddl,omitempty"`
	RowCount       int64             `json:"rowCount,omitempty"` // server's estimate, 0 when unknown
	Comment        string            `json:"comment,omitempty"`
}

// Namespace is a database (MySQL, SQLite) or schema (PostgreSQL).
type Namespace struct {
	Name   string   `json:"name"`
	Tables []*Table `json:"tables"`
}

// Qualified returns the quoted, namespace-qualified table name for k.
func (t *Table) Qualified(k Kind) string {
	return k.QuoteQualified(t.Namespace, t.Name)
}

// Column returns the named column and its index, or nil and -1.
func (t *Table) Column(name string) (*Column, int) {
	for i := range t.Columns {
		if t.Columns[i].Name == name {
			return &t.Columns[i], i
		}
	}
	return nil, -1
}

// FindTable finds a table by namespace and name in namespaces.
func FindTable(nss []Namespace, namespace, name string) *Table {
	for i := range nss {
		if nss[i].Name != namespace {
			continue
		}
		for _, t := range nss[i].Tables {
			if t.Name == name {
				return t
			}
		}
	}
	return nil
}

// Inspect reads the schema of the session's database: namespaces, their
// tables and views, columns, primary keys and indexes.
func (s *Session) Inspect(ctx context.Context) ([]Namespace, error) {
	var nss []Namespace
	var err error
	switch s.kind {
	case SQLite, LibSQL:
		nss, err = s.inspectSQLite(ctx)
	case MySQL, MariaDB, OceanBase, SingleStore, StarRocks, Doris:
		nss, err = s.inspectMySQL(ctx)
	case Postgres, YugabyteDB, TimescaleDB:
		nss, err = s.inspectPostgres(ctx)
	case Redshift, Greenplum, CrateDB, Materialize, RisingWave, Snowflake, Trino, Presto, Databricks, Athena:
		nss, err = s.inspectInfoSchema(ctx)
	case Vertica:
		nss, err = s.inspectVertica(ctx)
	case HANA:
		nss, err = s.inspectHANA(ctx)
	case Firebird:
		nss, err = s.inspectFirebird(ctx)
	case Exasol:
		nss, err = s.inspectExasol(ctx)
	case MonetDB:
		nss, err = s.inspectMonetDB(ctx)
	case CockroachDB:
		nss, err = s.inspectCockroach(ctx)
	case SQLServer:
		nss, err = s.inspectSQLServer(ctx)
	case Oracle:
		nss, err = s.inspectOracle(ctx)
	case TiDB:
		nss, err = s.inspectMySQL(ctx)
	case ClickHouse:
		nss, err = s.inspectClickHouse(ctx)
	default:
		return nil, fmt.Errorf("unsupported database kind %q", s.kind)
	}
	if err == nil {
		s.attachConstraints(ctx, nss)
	}
	return nss, err
}

func (s *Session) inspectSQLite(ctx context.Context) ([]Namespace, error) {
	ns := Namespace{Name: "main"}
	rows, err := s.db.QueryContext(ctx, `SELECT name, type, COALESCE(sql, '') FROM sqlite_master WHERE type IN ('table', 'view') AND name NOT LIKE 'sqlite_%' ORDER BY CASE type WHEN 'table' THEN 0 ELSE 1 END, name`)
	if err != nil {
		return nil, err
	}
	type obj struct{ name, typ, ddl string }
	var objs []obj
	for rows.Next() {
		var o obj
		if err := rows.Scan(&o.name, &o.typ, &o.ddl); err != nil {
			rows.Close()
			return nil, err
		}
		objs = append(objs, o)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	for _, o := range objs {
		t := &Table{Namespace: ns.Name, Name: o.name, IsView: o.typ == "view", DDL: o.ddl}
		cols, pk, err := s.sqliteColumns(ctx, o.name)
		if err != nil {
			return nil, err
		}
		t.Columns = cols
		t.PrimaryKey = pk
		for i := range t.Columns {
			for _, k := range pk {
				if t.Columns[i].Name == k {
					t.Columns[i].PrimaryKey = true
				}
			}
		}
		// A single INTEGER PRIMARY KEY is SQLite's rowid alias and fills
		// itself in on insert, with or without AUTOINCREMENT.
		if len(pk) == 1 {
			if c, _ := t.Column(pk[0]); c != nil && strings.Contains(strings.ToUpper(c.Type), "INT") {
				c.AutoIncrement = true
			}
		}
		idx, err := s.sqliteIndexes(ctx, o.name)
		if err != nil {
			return nil, err
		}
		t.Indexes = idx
		ns.Tables = append(ns.Tables, t)
	}
	return []Namespace{ns}, nil
}

func (s *Session) sqliteColumns(ctx context.Context, table string) (cols []Column, pk []string, err error) {
	rows, err := s.db.QueryContext(ctx, "PRAGMA table_info("+sqlutil.IdentQuote(table, sqlutil.SQLite)+")")
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	type pkCol struct {
		order int
		name  string
	}
	var pks []pkCol
	pos := 0
	for rows.Next() {
		var (
			cid       int
			name, typ string
			notnull   int
			dflt      sql.NullString
			pkOrder   int
		)
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pkOrder); err != nil {
			return nil, nil, err
		}
		c := Column{
			Name:       name,
			Type:       typ,
			Nullable:   notnull == 0 && pkOrder == 0,
			Default:    dflt.String,
			HasDefault: dflt.Valid,
			Comment:    "",
			Position:   pos,
		}
		if pkOrder > 0 {
			c.Nullable = false
			pks = append(pks, pkCol{pkOrder, name})
		}
		pos++
		cols = append(cols, c)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	sort.Slice(pks, func(i, j int) bool { return pks[i].order < pks[j].order })
	for _, p := range pks {
		pk = append(pk, p.name)
	}
	return cols, pk, nil
}

func (s *Session) sqliteIndexes(ctx context.Context, table string) ([]Index, error) {
	q := sqlutil.IdentQuote(table, sqlutil.SQLite)
	rows, err := s.db.QueryContext(ctx, "PRAGMA index_list("+q+")")
	if err != nil {
		return nil, err
	}
	type raw struct {
		name   string
		unique bool
		origin string
	}
	var raws []raw
	// PRAGMA index_list columns: seq, name, unique, origin, partial.
	for rows.Next() {
		var seq, unique, partial int
		var name, origin string
		if err := rows.Scan(&seq, &name, &unique, &origin, &partial); err != nil {
			rows.Close()
			return nil, err
		}
		raws = append(raws, raw{name, unique != 0, origin})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	var out []Index
	for _, r := range raws {
		if r.origin == "pk" {
			continue
		}
		idx := Index{Name: r.name, Unique: r.unique, Primary: r.origin == "pk"}
		irows, err := s.db.QueryContext(ctx, "PRAGMA index_info("+sqlutil.IdentQuote(r.name, sqlutil.SQLite)+")")
		if err != nil {
			return nil, err
		}
		for irows.Next() {
			var seqno, cid int
			var name sql.NullString
			if err := irows.Scan(&seqno, &cid, &name); err != nil {
				irows.Close()
				return nil, err
			}
			if name.Valid {
				idx.Columns = append(idx.Columns, name.String)
			}
		}
		if err := irows.Err(); err != nil {
			irows.Close()
			return nil, err
		}
		irows.Close()
		out = append(out, idx)
	}
	return out, nil
}

func (s *Session) inspectPostgres(ctx context.Context) ([]Namespace, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT nspname FROM pg_namespace WHERE nspname NOT IN ('pg_catalog', 'information_schema', 'pg_toast') AND nspname NOT LIKE 'pg_temp_%' AND nspname NOT LIKE 'pg_toast_temp_%' ORDER BY nspname`)
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, err
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	var out []Namespace
	for _, nsName := range names {
		ns := Namespace{Name: nsName}
		tables := map[string]*Table{}
		var order []*Table

		// Tables and views.
		trows, err := s.db.QueryContext(ctx, `SELECT c.relname, c.relkind::text, COALESCE(obj_description(c.oid, 'pg_class'), ''), GREATEST(COALESCE(c.reltuples, 0), 0)::bigint
			FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = $1 AND c.relkind IN ('r', 'p', 'v', 'm', 'f') ORDER BY c.relname`, nsName)
		if err != nil {
			return nil, err
		}
		for trows.Next() {
			var name, kind, comment string
			var estimate int64
			if err := trows.Scan(&name, &kind, &comment, &estimate); err != nil {
				trows.Close()
				return nil, err
			}
			t := &Table{
				Namespace: nsName,
				Name:      name,
				IsView:    kind == "v" || kind == "m",
				Comment:   comment,
				RowCount:  estimate,
			}
			tables[name] = t
			order = append(order, t)
		}
		if err := trows.Err(); err != nil {
			trows.Close()
			return nil, err
		}
		trows.Close()

		// Columns, in table and column order.
		crows, err := s.db.QueryContext(ctx, `SELECT c.relname, a.attname, format_type(a.atttypid, a.atttypmod), NOT a.attnotnull,
				COALESCE(pg_get_expr(d.adbin, d.adrelid), ''), pg_get_expr(d.adbin, d.adrelid) IS NOT NULL,
				(a.attidentity <> ''), (a.attgenerated <> ''), COALESCE(col_description(c.oid, a.attnum), ''), a.attnum
			FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid JOIN pg_namespace n ON n.oid = c.relnamespace
			LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
			WHERE n.nspname = $1 AND c.relkind IN ('r', 'p', 'v', 'm', 'f') AND a.attnum > 0 AND NOT a.attisdropped
			ORDER BY c.relname, a.attnum`, nsName)
		if err != nil {
			return nil, err
		}
		for crows.Next() {
			var rel, name, typ, def, comment string
			var nullable, hasDef, identity, generated bool
			var pos int
			if err := crows.Scan(&rel, &name, &typ, &nullable, &def, &hasDef, &identity, &generated, &comment, &pos); err != nil {
				crows.Close()
				return nil, err
			}
			t := tables[rel]
			if t == nil {
				continue
			}
			t.Columns = append(t.Columns, Column{
				Name:          name,
				Type:          typ,
				Nullable:      nullable,
				Default:       def,
				HasDefault:    hasDef || identity || generated,
				AutoIncrement: identity || strings.HasPrefix(def, "nextval("),
				Generated:     generated,
				Comment:       comment,
				Position:      pos,
			})
		}
		if err := crows.Err(); err != nil {
			crows.Close()
			return nil, err
		}
		crows.Close()

		// Primary keys, in key order.
		prows, err := s.db.QueryContext(ctx, `SELECT c.relname, a.attname
			FROM pg_index i JOIN pg_class c ON c.oid = i.indrelid JOIN pg_namespace n ON n.oid = c.relnamespace
			JOIN LATERAL unnest(i.indkey::int2[]) WITH ORDINALITY AS k(attnum, ord) ON true
			JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = k.attnum
			WHERE i.indisprimary AND n.nspname = $1 ORDER BY c.relname, k.ord`, nsName)
		if err != nil {
			return nil, err
		}
		for prows.Next() {
			var rel, col string
			if err := prows.Scan(&rel, &col); err != nil {
				prows.Close()
				return nil, err
			}
			if t := tables[rel]; t != nil {
				t.PrimaryKey = append(t.PrimaryKey, col)
				if c, _ := t.Column(col); c != nil {
					c.PrimaryKey = true
					c.Nullable = false
				}
			}
		}
		if err := prows.Err(); err != nil {
			prows.Close()
			return nil, err
		}
		prows.Close()

		// Indexes, with their definitions.
		irows, err := s.db.QueryContext(ctx, `SELECT c.relname, ic.relname, i.indisunique, i.indisprimary, pg_get_indexdef(i.indexrelid)
			FROM pg_index i JOIN pg_class c ON c.oid = i.indrelid JOIN pg_namespace n ON n.oid = c.relnamespace
			JOIN pg_class ic ON ic.oid = i.indexrelid
			WHERE n.nspname = $1 ORDER BY c.relname, ic.relname`, nsName)
		if err != nil {
			return nil, err
		}
		for irows.Next() {
			var rel, name, def string
			var unique, primary bool
			if err := irows.Scan(&rel, &name, &unique, &primary, &def); err != nil {
				irows.Close()
				return nil, err
			}
			if t := tables[rel]; t != nil {
				t.Indexes = append(t.Indexes, Index{Name: name, Unique: unique, Primary: primary, Definition: def})
			}
		}
		if err := irows.Err(); err != nil {
			irows.Close()
			return nil, err
		}
		irows.Close()

		for _, t := range order {
			if !t.IsView {
				t.DDL = buildPostgresDDL(t)
			}
			ns.Tables = append(ns.Tables, t)
		}
		out = append(out, ns)
	}
	return out, nil
}

func buildPostgresDDL(t *Table) string {
	var b strings.Builder
	kind := "TABLE"
	if t.IsView {
		kind = "VIEW"
	}
	fmt.Fprintf(&b, "CREATE %s %s.%s (\n", kind, Postgres.QuoteIdent(t.Namespace), Postgres.QuoteIdent(t.Name))
	var lines []string
	for _, c := range t.Columns {
		line := "  " + Postgres.QuoteIdent(c.Name) + " " + c.Type
		if c.Default != "" && !strings.HasPrefix(c.Default, "nextval(") {
			line += " DEFAULT " + c.Default
		}
		if !c.Nullable {
			line += " NOT NULL"
		}
		lines = append(lines, line)
	}
	if len(t.PrimaryKey) > 0 {
		quoted := make([]string, len(t.PrimaryKey))
		for i, k := range t.PrimaryKey {
			quoted[i] = Postgres.QuoteIdent(k)
		}
		lines = append(lines, "  PRIMARY KEY ("+strings.Join(quoted, ", ")+")")
	}
	b.WriteString(strings.Join(lines, ",\n"))
	b.WriteString("\n);")
	return b.String()
}

func (s *Session) inspectMySQL(ctx context.Context) ([]Namespace, error) {
	rows, err := s.db.QueryContext(ctx, "SHOW DATABASES")
	if err != nil {
		return nil, err
	}
	var all []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, err
		}
		all = append(all, n)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	system := map[string]bool{"information_schema": true, "performance_schema": true, "mysql": true, "sys": true, "metrics_schema": true}
	var names []string
	for _, n := range all {
		if !system[strings.ToLower(n)] {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		names = all
	}

	var out []Namespace
	for _, db := range names {
		ns := Namespace{Name: db}
		tables := map[string]*Table{}
		var order []*Table

		trows, err := s.db.QueryContext(ctx, `SELECT table_name, table_type, COALESCE(table_comment, ''), COALESCE(table_rows, 0)
			FROM information_schema.tables WHERE table_schema = ? ORDER BY table_name`, db)
		if err != nil {
			return nil, err
		}
		for trows.Next() {
			var name, typ, comment string
			var estimate int64
			if err := trows.Scan(&name, &typ, &comment, &estimate); err != nil {
				trows.Close()
				return nil, err
			}
			t := &Table{
				Namespace: db,
				Name:      name,
				IsView:    !strings.EqualFold(typ, "BASE TABLE"),
				Comment:   comment,
				RowCount:  estimate,
			}
			tables[name] = t
			order = append(order, t)
		}
		if err := trows.Err(); err != nil {
			trows.Close()
			return nil, err
		}
		trows.Close()

		crows, err := s.db.QueryContext(ctx, `SELECT table_name, column_name, column_type, is_nullable, column_default,
				column_key, COALESCE(extra, ''), COALESCE(column_comment, ''), ordinal_position
			FROM information_schema.columns WHERE table_schema = ? ORDER BY table_name, ordinal_position`, db)
		if err != nil {
			return nil, err
		}
		for crows.Next() {
			var rel, name, typ, nullable, key, extra, comment string
			var dflt sql.NullString
			var pos int
			if err := crows.Scan(&rel, &name, &typ, &nullable, &dflt, &key, &extra, &comment, &pos); err != nil {
				crows.Close()
				return nil, err
			}
			t := tables[rel]
			if t == nil {
				continue
			}
			lowerExtra := strings.ToLower(extra)
			generated := strings.Contains(lowerExtra, "virtual generated") || strings.Contains(lowerExtra, "stored generated")
			autoInc := strings.Contains(lowerExtra, "auto_increment")
			c := Column{
				Name:          name,
				Type:          typ,
				Nullable:      strings.EqualFold(nullable, "YES"),
				Default:       dflt.String,
				HasDefault:    dflt.Valid || autoInc || strings.Contains(lowerExtra, "default_generated"),
				AutoIncrement: autoInc,
				Generated:     generated,
				PrimaryKey:    key == "PRI",
				Comment:       comment,
				Position:      pos,
			}
			t.Columns = append(t.Columns, c)
			if c.PrimaryKey {
				t.PrimaryKey = append(t.PrimaryKey, name)
			}
		}
		if err := crows.Err(); err != nil {
			crows.Close()
			return nil, err
		}
		crows.Close()

		irows, err := s.db.QueryContext(ctx, `SELECT table_name, index_name, non_unique, COALESCE(GROUP_CONCAT(column_name ORDER BY seq_in_index SEPARATOR ','), '')
			FROM information_schema.statistics WHERE table_schema = ? GROUP BY table_name, index_name, non_unique ORDER BY table_name, index_name`, db)
		if err != nil {
			return nil, err
		}
		for irows.Next() {
			var rel, name, cols string
			var nonUnique int
			if err := irows.Scan(&rel, &name, &nonUnique, &cols); err != nil {
				irows.Close()
				return nil, err
			}
			if t := tables[rel]; t != nil {
				idx := Index{Name: name, Unique: nonUnique == 0, Primary: name == "PRIMARY"}
				if cols != "" {
					idx.Columns = strings.Split(cols, ",")
				}
				t.Indexes = append(t.Indexes, idx)
			}
		}
		if err := irows.Err(); err != nil {
			irows.Close()
			return nil, err
		}
		irows.Close()

		ns.Tables = order
		out = append(out, ns)
	}
	return out, nil
}

// DDL returns the statement that creates t. SQLite and PostgreSQL table
// definitions are kept from inspection; MySQL asks SHOW CREATE and
// PostgreSQL views ask pg_get_viewdef.
func (s *Session) DDL(ctx context.Context, t *Table) (string, error) {
	if t == nil {
		return "", fmt.Errorf("no table")
	}
	switch s.kind {
	case SQLite, LibSQL:
		return t.DDL, nil
	case Postgres, YugabyteDB, TimescaleDB:
		if !t.IsView {
			if t.DDL != "" {
				return t.DDL, nil
			}
			return buildPostgresDDL(t), nil
		}
		q := `SELECT 'CREATE OR REPLACE VIEW ' || quote_ident($1) || '.' || quote_ident($2) || ' AS ' || pg_get_viewdef((quote_ident($1) || '.' || quote_ident($2))::regclass, true)`
		var ddl string
		if err := s.db.QueryRowContext(ctx, q, t.Namespace, t.Name).Scan(&ddl); err != nil {
			return "", err
		}
		return ddl, nil
	case SQLServer:
		if !t.IsView {
			if t.DDL != "" {
				return t.DDL, nil
			}
			return buildSQLServerDDL(t), nil
		}
		return s.sqlServerViewDDL(ctx, t)
	case Oracle:
		if !t.IsView {
			if t.DDL != "" {
				return t.DDL, nil
			}
			return buildOracleDDL(t), nil
		}
		return s.oracleViewDDL(ctx, t)
	case Redshift, Greenplum, CrateDB, Materialize, RisingWave, Snowflake, Trino, Presto, Vertica, HANA, Databricks, Exasol, MonetDB, Athena:
		if !t.IsView {
			if t.DDL != "" {
				return t.DDL, nil
			}
			return buildDDLForKind(s.kind, t), nil
		}
		if t.DDL != "" {
			return t.DDL, nil
		}
		return "", fmt.Errorf("%s view definition unavailable", s.kind.Label())
	case Firebird:
		if t.DDL != "" {
			return t.DDL, nil
		}
		if t.IsView {
			return "", fmt.Errorf("Firebird view definition unavailable")
		}
		return buildFirebirdDDL(t), nil
	case CockroachDB:
		if !t.IsView {
			if t.DDL != "" {
				return t.DDL, nil
			}
			return buildCockroachDDL(t), nil
		}
		return s.cockroachViewDDL(ctx, t)
	case MySQL, MariaDB, TiDB, OceanBase, SingleStore, StarRocks, Doris, ClickHouse:
		if t.DDL != "" {
			return t.DDL, nil
		}
		rows, err := s.db.QueryContext(ctx, "SHOW CREATE TABLE "+s.kind.QuoteQualified(t.Namespace, t.Name))
		if err != nil {
			return "", err
		}
		defer rows.Close()
		cols, err := rows.Columns()
		if err != nil {
			return "", err
		}
		if !rows.Next() {
			if err := rows.Err(); err != nil {
				return "", err
			}
			return "", fmt.Errorf("no definition for %s", t.Name)
		}
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return "", err
		}
		idx := 1
		if s.kind == ClickHouse {
			idx = 0
		}
		if len(vals) <= idx {
			return "", fmt.Errorf("unexpected SHOW CREATE TABLE result")
		}
		switch v := vals[idx].(type) {
		case string:
			return v, nil
		case []byte:
			return string(v), nil
		default:
			return fmt.Sprint(v), nil
		}
	}
	return "", fmt.Errorf("unsupported database kind %q", s.kind)
}
