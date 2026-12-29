package database

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// SchemaObject is a view, function, procedure, trigger, sequence or other
// database object shown in the Objects browser.
type SchemaObject struct {
	Kind       string `json:"kind"` // view, function, procedure, trigger, sequence
	Namespace  string `json:"namespace"`
	Name       string `json:"name"`
	Table      string `json:"table,omitempty"` // parent table for triggers
	Definition string `json:"definition,omitempty"`
}

// ListObjects returns the supported programmable objects in namespace.
// Unsupported object types are omitted rather than failing the whole list.
func (s *Session) ListObjects(ctx context.Context, namespace string) ([]SchemaObject, error) {
	var out []SchemaObject
	add := func(o SchemaObject) {
		if strings.TrimSpace(o.Name) != "" {
			out = append(out, o)
		}
	}
	query := func(q string, args []any, scan func(*sqlRows) (SchemaObject, bool)) {
		rows, err := s.db.QueryContext(ctx, q, args...)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			it := sqlRows{rows: rows}
			if o, ok := scan(&it); ok {
				add(o)
			}
		}
	}
	switch s.kind {
	case SQLite, LibSQL:
		query(`SELECT type, name, COALESCE(sql, '') FROM sqlite_master WHERE type IN ('view','trigger') ORDER BY name`, nil, func(r *sqlRows) (SchemaObject, bool) {
			var kind, name, def string
			if r.scan(&kind, &name, &def) != nil {
				return SchemaObject{}, false
			}
			if kind == "view" {
				kind = "view"
			}
			return SchemaObject{Kind: kind, Namespace: "main", Name: name, Definition: def}, true
		})
	case MySQL, MariaDB, TiDB, OceanBase, SingleStore, StarRocks, Doris:
		query(`SELECT 'view', table_name, view_definition FROM information_schema.views WHERE table_schema=? ORDER BY table_name`, []any{namespace}, func(r *sqlRows) (SchemaObject, bool) {
			var kind, name, def string
			if r.scan(&kind, &name, &def) != nil {
				return SchemaObject{}, false
			}
			return SchemaObject{Kind: kind, Namespace: namespace, Name: name, Definition: def}, true
		})
		params := map[string]string{}
		query(`SELECT specific_name, GROUP_CONCAT(CONCAT(parameter_mode, ' ', COALESCE(parameter_name, ''), ' ', dtd_identifier) ORDER BY ordinal_position SEPARATOR ', ')
			FROM information_schema.parameters WHERE specific_schema=? AND ordinal_position > 0 GROUP BY specific_name`, []any{namespace}, func(r *sqlRows) (SchemaObject, bool) {
			var specific, list string
			if r.scan(&specific, &list) == nil && strings.TrimSpace(list) != "" {
				params[specific] = strings.TrimSpace(list)
			}
			return SchemaObject{}, false
		})
		query(`SELECT LOWER(routine_type), routine_name, COALESCE(routine_definition, ''), COALESCE(dtd_identifier, ''), specific_name
			FROM information_schema.routines WHERE routine_schema=? ORDER BY routine_name`, []any{namespace}, func(r *sqlRows) (SchemaObject, bool) {
			var kind, name, def, ret, specific string
			if r.scan(&kind, &name, &def, &ret, &specific) != nil {
				return SchemaObject{}, false
			}
			ps := params[specific]
			if ps == "" {
				ps = ""
			}
			if kind == "function" {
				def = "CREATE FUNCTION " + s.kind.QuoteQualified(namespace, name) + "(" + ps + ") RETURNS " + ret + "\n" + strings.TrimSpace(def)
			} else {
				def = "CREATE PROCEDURE " + s.kind.QuoteQualified(namespace, name) + "(" + ps + ")\n" + strings.TrimSpace(def)
			}
			return SchemaObject{Kind: kind, Namespace: namespace, Name: name, Definition: def}, true
		})
		query(`SELECT trigger_name, event_object_table, action_timing, event_manipulation, action_statement FROM information_schema.triggers WHERE trigger_schema=? ORDER BY trigger_name`, []any{namespace}, func(r *sqlRows) (SchemaObject, bool) {
			var name, table, timing, event, def string
			if r.scan(&name, &table, &timing, &event, &def) != nil {
				return SchemaObject{}, false
			}
			full := "CREATE TRIGGER " + s.kind.QuoteIdent(name) + " " + timing + " " + event + " ON " + s.kind.QuoteIdent(table) + " FOR EACH ROW " + def
			return SchemaObject{Kind: "trigger", Namespace: namespace, Name: name, Table: table, Definition: full}, true
		})
		query(`SELECT event_name, COALESCE(event_definition,''), COALESCE(event_type,''),
				COALESCE(interval_value,''), COALESCE(interval_field,''),
				CAST(COALESCE(starts,'') AS CHAR), COALESCE(status,'')
			FROM information_schema.events WHERE event_schema=? ORDER BY event_name`, []any{namespace}, func(r *sqlRows) (SchemaObject, bool) {
			var name, body, typ, iv, field, starts, status string
			if r.scan(&name, &body, &typ, &iv, &field, &starts, &status) != nil {
				return SchemaObject{}, false
			}
			schedule := "EVERY 1 DAY"
			if strings.EqualFold(typ, "ONE TIME") && strings.TrimSpace(starts) != "" {
				schedule = "AT '" + strings.ReplaceAll(starts, "'", "''") + "'"
			} else if strings.TrimSpace(iv) != "" && strings.TrimSpace(field) != "" {
				schedule = "EVERY " + strings.TrimSpace(iv) + " " + strings.TrimSpace(field)
				if strings.TrimSpace(starts) != "" {
					schedule += " STARTS '" + strings.ReplaceAll(starts, "'", "''") + "'"
				}
			}
			def := "CREATE EVENT " + s.kind.QuoteQualified(namespace, name) + " ON SCHEDULE " + schedule
			if strings.EqualFold(status, "DISABLED") {
				def += " DISABLE"
			}
			def += " DO " + strings.TrimSpace(body)
			return SchemaObject{Kind: "event", Namespace: namespace, Name: name, Definition: def}, true
		})
	case Redshift, Greenplum, CrateDB, Materialize, RisingWave, Snowflake, Trino, Presto, Databricks, Athena:
		query(`SELECT table_name, COALESCE(view_definition,'') FROM information_schema.views WHERE table_schema=`+s.kind.Placeholder(1)+` ORDER BY table_name`, []any{namespace}, func(r *sqlRows) (SchemaObject, bool) {
			var name, def string
			if r.scan(&name, &def) != nil {
				return SchemaObject{}, false
			}
			def = strings.TrimSpace(def)
			if def != "" {
				def = "CREATE VIEW " + s.kind.QuoteQualified(namespace, name) + " AS\n" + def
			}
			return SchemaObject{Kind: "view", Namespace: namespace, Name: name, Definition: def}, true
		})
	case Postgres, CockroachDB, TimescaleDB, YugabyteDB:
		query(`SELECT c.relname, CASE c.relkind WHEN 'v' THEN 'view' ELSE 'materialized view' END, pg_get_viewdef(c.oid)
			FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=$1 AND c.relkind IN ('v','m') ORDER BY c.relname`, []any{namespace}, func(r *sqlRows) (SchemaObject, bool) {
			var name, kind, def string
			if r.scan(&name, &kind, &def) != nil {
				return SchemaObject{}, false
			}
			return SchemaObject{Kind: kind, Namespace: namespace, Name: name, Definition: def}, true
		})
		pgLoaded := false
		query(`SELECT p.proname, CASE p.prokind WHEN 'p' THEN 'procedure' ELSE 'function' END, pg_get_functiondef(p.oid)
			FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname=$1 AND p.prokind IN ('f','p')
			AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.objid=p.oid AND d.deptype='e') ORDER BY p.proname`, []any{namespace}, func(r *sqlRows) (SchemaObject, bool) {
			var name, kind, def string
			if r.scan(&name, &kind, &def) != nil {
				return SchemaObject{}, false
			}
			pgLoaded = true
			return SchemaObject{Kind: kind, Namespace: namespace, Name: name, Definition: def}, true
		})
		if !pgLoaded {
			query(`SELECT p.proname, CASE p.prokind WHEN 'p' THEN 'procedure' ELSE 'function' END
				FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname=$1 ORDER BY p.proname`, []any{namespace}, func(r *sqlRows) (SchemaObject, bool) {
				var name, kind string
				if r.scan(&name, &kind) != nil {
					return SchemaObject{}, false
				}
				return SchemaObject{Kind: kind, Namespace: namespace, Name: name}, true
			})
		}
		query(`SELECT t.tgname, c.relname, pg_get_triggerdef(t.oid)
			FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid JOIN pg_namespace n ON n.oid=c.relnamespace
			WHERE n.nspname=$1 AND NOT t.tgisinternal ORDER BY t.tgname`, []any{namespace}, func(r *sqlRows) (SchemaObject, bool) {
			var name, table, def string
			if r.scan(&name, &table, &def) != nil {
				return SchemaObject{}, false
			}
			return SchemaObject{Kind: "trigger", Namespace: namespace, Name: name, Table: table, Definition: def}, true
		})
		query(`SELECT sequence_name, start_value, minimum_value, maximum_value, increment FROM information_schema.sequences WHERE sequence_schema=$1 ORDER BY sequence_name`, []any{namespace}, func(r *sqlRows) (SchemaObject, bool) {
			var name string
			var start, min, max, inc any
			if r.scan(&name, &start, &min, &max, &inc) != nil {
				return SchemaObject{}, false
			}
			return SchemaObject{Kind: "sequence", Namespace: namespace, Name: name}, true
		})
	case SQLServer:
		query(`SELECT o.type, o.name, COALESCE(m.definition, ''), COALESCE(t.name, '')
			FROM sys.objects o JOIN sys.schemas s ON s.schema_id=o.schema_id
			LEFT JOIN sys.sql_modules m ON m.object_id=o.object_id
			LEFT JOIN sys.tables t ON t.object_id=o.parent_object_id
			WHERE s.name=@p1 AND o.type IN ('V','P','FN','IF','TF','TR','SO') ORDER BY o.name`, []any{namespace}, func(r *sqlRows) (SchemaObject, bool) {
			var typ, name, def, table string
			if r.scan(&typ, &name, &def, &table) != nil {
				return SchemaObject{}, false
			}
			kind := map[string]string{"V": "view", "P": "procedure", "FN": "function", "IF": "function", "TF": "function", "TR": "trigger", "SO": "sequence"}[strings.TrimSpace(typ)]
			return SchemaObject{Kind: kind, Namespace: namespace, Name: name, Table: table, Definition: def}, true
		})
	case Oracle:
		query(`SELECT table_name, text FROM all_views WHERE owner=:1 ORDER BY table_name`, []any{namespace}, func(r *sqlRows) (SchemaObject, bool) {
			var name, def string
			if r.scan(&name, &def) != nil {
				return SchemaObject{}, false
			}
			return SchemaObject{Kind: "view", Namespace: namespace, Name: name, Definition: def}, true
		})
		sources := map[string]string{}
		if srcRows, err := s.db.QueryContext(ctx, `SELECT type, name, text FROM all_source WHERE owner=:1 AND type IN ('FUNCTION','PROCEDURE','TRIGGER') ORDER BY type, name, line`, namespace); err == nil {
			for srcRows.Next() {
				var typ, name, text string
				if srcRows.Scan(&typ, &name, &text) == nil {
					sources[typ+"/"+name] += text
				}
			}
			srcRows.Close()
		}
		query(`SELECT object_type, object_name FROM all_objects WHERE owner=:1 AND object_type IN ('FUNCTION','PROCEDURE','TRIGGER','SEQUENCE') ORDER BY object_name`, []any{namespace}, func(r *sqlRows) (SchemaObject, bool) {
			var typ, name string
			if r.scan(&typ, &name) != nil {
				return SchemaObject{}, false
			}
			def := strings.TrimSpace(sources[typ+"/"+name])
			if def != "" && !strings.HasPrefix(strings.ToUpper(def), "CREATE") {
				def = "CREATE OR REPLACE " + def
			}
			return SchemaObject{Kind: strings.ToLower(typ), Namespace: namespace, Name: name, Definition: def}, true
		})
	case ClickHouse:
		query(`SELECT engine, name FROM system.tables WHERE database=? AND engine IN ('View','MaterializedView','Dictionary') ORDER BY name`, []any{namespace}, func(r *sqlRows) (SchemaObject, bool) {
			var engine, name string
			if r.scan(&engine, &name) != nil {
				return SchemaObject{}, false
			}
			return SchemaObject{Kind: "view", Namespace: namespace, Name: name}, true
		})
	}
	return out, nil
}

type sqlRows struct {
	rows interface {
		Scan(...any) error
	}
}

func (r *sqlRows) scan(dst ...any) error { return r.rows.Scan(dst...) }

// CreateObjectTemplate returns a starting point for a new programmable object.
func CreateObjectTemplate(kind Kind, objectKind, namespace, name string) string {
	q := kind.QuoteQualified(namespace, name)
	switch objectKind {
	case "view":
		if kind == MySQL || kind == MariaDB || kind == TiDB || kind == OceanBase || kind == SingleStore {
			return "CREATE OR REPLACE VIEW " + q + " AS\nSELECT 1 AS value;"
		}
		return "CREATE VIEW " + q + " AS\nSELECT 1 AS value;"
	case "function":
		switch kind {
		case Redshift:
			return "CREATE FUNCTION " + q + "() RETURNS integer AS $$ SELECT 1; $$ LANGUAGE sql;"
		case Postgres, CockroachDB, YugabyteDB, TimescaleDB, Greenplum:
			return "CREATE FUNCTION " + q + "() RETURNS integer LANGUAGE sql AS $$ SELECT 1; $$;"
		case MySQL, MariaDB, TiDB, OceanBase, SingleStore:
			return "CREATE FUNCTION " + q + "() RETURNS INT DETERMINISTIC RETURN 1;"
		case SQLServer:
			return "CREATE FUNCTION " + q + "() RETURNS int AS BEGIN RETURN 1; END;"
		case Oracle:
			return "CREATE OR REPLACE FUNCTION " + q + " RETURN NUMBER AS BEGIN RETURN 1; END;"
		}
	case "procedure":
		switch kind {
		case Redshift:
			return "CREATE PROCEDURE " + q + "()\nAS $$\nBEGIN\n  RETURN;\nEND\n$$ LANGUAGE plpgsql;"
		case Postgres, CockroachDB, YugabyteDB, TimescaleDB, Greenplum:
			return "CREATE PROCEDURE " + q + "() LANGUAGE sql AS $$ SELECT 1; $$;"
		case MySQL, MariaDB, TiDB, OceanBase, SingleStore:
			return "CREATE PROCEDURE " + q + "()\nBEGIN\n  SELECT 1;\nEND"
		case SQLServer:
			return "CREATE PROCEDURE " + q + " AS BEGIN SELECT 1; END;"
		case Oracle:
			return "CREATE OR REPLACE PROCEDURE " + q + " AS BEGIN NULL; END;"
		}
	case "trigger":
		switch kind {
		case SQLite:
			return "CREATE TRIGGER " + q + " AFTER INSERT ON " + kind.QuoteIdent("table_name") + " BEGIN\n  -- statement\nEND;"
		case Postgres, CockroachDB, YugabyteDB, TimescaleDB, Greenplum:
			return "CREATE TRIGGER " + kind.QuoteIdent(name) + " AFTER INSERT ON " + kind.QuoteIdent("table_name") + " FOR EACH ROW EXECUTE FUNCTION " + kind.QuoteIdent("function_name") + "();"
		case Redshift:
			return ""
		default:
			return "CREATE TRIGGER " + q + " AFTER INSERT ON " + kind.QuoteIdent("table_name") + " FOR EACH ROW BEGIN SELECT 1; END;"
		}
	case "event":
		switch kind {
		case MySQL, MariaDB, TiDB, OceanBase, SingleStore:
			return "CREATE EVENT " + q + " ON SCHEDULE EVERY 1 DAY DO\nBEGIN\n  SELECT 1;\nEND;"
		}
	case "sequence":
		switch kind {
		case Postgres, CockroachDB, YugabyteDB, TimescaleDB, Greenplum, SQLServer, Oracle:
			return "CREATE SEQUENCE " + q + " START WITH 1 INCREMENT BY 1;"
		}
	}
	return ""
}

// DropObjectSQL builds a DROP statement for a programmable object.
func DropObjectSQL(kind Kind, objectKind, namespace, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("object name is required")
	}
	q := kind.QuoteQualified(namespace, name)
	base := strings.ToLower(objectKind)
	if i := strings.Index(base, " "); i > 0 {
		base = base[:i]
	}
	switch base {
	case "view", "materialized":
		verb := "DROP VIEW "
		if kind == MySQL || kind == MariaDB || kind == TiDB || kind == Oracle {
			verb = "DROP VIEW "
		}
		return verb + q, nil
	case "function", "procedure", "trigger", "event", "sequence", "dictionary":
		return "DROP " + strings.ToUpper(base) + " " + q, nil
	default:
		return "", fmt.Errorf("unsupported object type %q", objectKind)
	}
}

// NamespaceSQL builds database/schema management SQL.
func NamespaceSQL(kind Kind, action, namespace, newName string) (string, error) {
	namespace = strings.TrimSpace(namespace)
	if namespace == "" && (action == "drop" || action == "rename" || action == "create") {
		if kind == MySQL || kind == MariaDB || kind == TiDB || kind == OceanBase || kind == SingleStore || kind == StarRocks || kind == Doris || kind == ClickHouse {
			return "", errors.New("database name is required")
		}
	}
	qi := kind.QuoteIdent(namespace)
	switch action {
	case "create":
		switch kind {
		case MySQL, MariaDB, TiDB, OceanBase, SingleStore, StarRocks, Doris, ClickHouse:
			return "CREATE DATABASE " + qi, nil
		case Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum, CrateDB, Materialize, RisingWave, SQLServer:
			return "CREATE SCHEMA " + qi, nil
		case Oracle:
			return "", errors.New("Oracle schemas are owned by users; create a user in the SQL editor")
		}
	case "drop":
		switch kind {
		case MySQL, MariaDB, TiDB, OceanBase, SingleStore, StarRocks, Doris, ClickHouse:
			return "DROP DATABASE " + qi, nil
		case Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum, CrateDB, Materialize, RisingWave, SQLServer:
			return "DROP SCHEMA " + qi, nil
		case Oracle:
			return "", errors.New("Oracle schemas are owned by users; drop the user from the SQL editor")
		}
	case "rename":
		newName = strings.TrimSpace(newName)
		if newName == "" {
			return "", errors.New("new name is required")
		}
		switch kind {
		case Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum, CrateDB, Materialize, RisingWave, SQLServer:
			return "ALTER SCHEMA " + qi + " RENAME TO " + kind.QuoteIdent(newName), nil
		case MySQL, MariaDB, TiDB, OceanBase, SingleStore, StarRocks, Doris, ClickHouse:
			return "", errors.New(kind.Label() + " does not support renaming databases directly")
		}
	}
	return "", fmt.Errorf("%s schemas are not managed with %s", kind.Label(), action)
}

// AlterColumnSQL changes a column definition where the engine supports it.
// SQLite rejects type/null/default changes because they require rebuilding
// the table; rename is handled by RenameColumnSQL.
func AlterColumnSQL(kind Kind, ns, table, column string, col ColumnDef) ([]string, error) {
	table, err := requireDDLName(kind, "table", table)
	if err != nil {
		return nil, err
	}
	column = strings.TrimSpace(column)
	if column == "" {
		return nil, errors.New("column name is required")
	}
	col.Type = strings.TrimSpace(col.Type)
	col.Default = strings.TrimSpace(col.Default)
	if col.Type == "" {
		return nil, errors.New("column type is required")
	}
	q := kind.QuoteQualified(ns, table)
	name := kind.QuoteIdent(column)
	typ := col.Type
	if kind == ClickHouse {
		return []string{"ALTER TABLE " + q + " MODIFY COLUMN " + name + " " + typ}, nil
	}
	if kind == SQLite {
		if col.NotNull || col.Default != "" || !col.Primary {
			return nil, errors.New("SQLite column type, NOT NULL and default changes require a table rebuild; edit the table DDL")
		}
	}
	notNull := "NULL"
	if col.NotNull {
		notNull = "NOT NULL"
	}
	def := ""
	if col.Default != "" {
		def = " DEFAULT " + col.Default
	}
	switch kind {
	case Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum:
		out := []string{"ALTER TABLE " + q + " ALTER COLUMN " + name + " TYPE " + typ}
		out = append(out, "ALTER TABLE "+q+" ALTER COLUMN "+name+" SET "+notNull)
		if col.Default != "" {
			out = append(out, "ALTER TABLE "+q+" ALTER COLUMN "+name+" SET DEFAULT "+col.Default)
		} else {
			out = append(out, "ALTER TABLE "+q+" ALTER COLUMN "+name+" DROP DEFAULT")
		}
		if c := strings.TrimSpace(col.Comment); c != "" {
			out = append(out, "COMMENT ON COLUMN "+q+"."+name+" IS '"+strings.ReplaceAll(c, "'", "''")+"'")
		}
		return out, nil
	case MySQL, MariaDB, TiDB, OceanBase, SingleStore:
		comment := ""
		if c := strings.TrimSpace(col.Comment); c != "" {
			comment = " COMMENT '" + strings.ReplaceAll(c, "'", "''") + "'"
		}
		return []string{"ALTER TABLE " + q + " MODIFY COLUMN " + name + " " + typ + " " + notNull + def + comment}, nil
	case SQLServer:
		return []string{"ALTER TABLE " + q + " ALTER COLUMN " + name + " " + typ + " " + notNull}, nil
	case Oracle:
		out := []string{"ALTER TABLE " + q + " MODIFY (" + name + " " + typ + " " + notNull + def + ")"}
		if c := strings.TrimSpace(col.Comment); c != "" {
			out = append(out, "COMMENT ON COLUMN "+q+"."+name+" IS '"+strings.ReplaceAll(c, "'", "''")+"'")
		}
		return out, nil
	}
	return nil, fmt.Errorf("%s does not support altering columns", kind.Label())
}

// AddForeignKeySQL adds a foreign key. SQLite requires a table rebuild.
func AddForeignKeySQL(kind Kind, ns, table, name string, cols, refCols []string, refTable, onUpdate, onDelete string) (string, error) {
	table, err := requireDDLName(kind, "table", table)
	if err != nil {
		return "", err
	}
	if kind == SQLite {
		return "", errors.New("SQLite foreign keys must be added by rebuilding the table")
	}
	if len(cols) == 0 || len(cols) != len(refCols) {
		return "", errors.New("foreign key columns and referenced columns must match")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = AutoIndexName(table, cols)
	}
	qc := make([]string, len(cols))
	for i, c := range cols {
		qc[i] = kind.QuoteIdent(strings.TrimSpace(c))
	}
	rc := make([]string, len(refCols))
	for i, c := range refCols {
		rc[i] = kind.QuoteIdent(strings.TrimSpace(c))
	}
	ref := kind.QuoteQualified(ns, strings.TrimSpace(refTable))
	sql := "ALTER TABLE " + kind.QuoteQualified(ns, table) + " ADD CONSTRAINT " + kind.QuoteIdent(name) +
		" FOREIGN KEY (" + strings.Join(qc, ", ") + ") REFERENCES " + ref + " (" + strings.Join(rc, ", ") + ")"
	if onUpdate = strings.TrimSpace(onUpdate); onUpdate != "" && !strings.EqualFold(onUpdate, "NO ACTION") {
		sql += " ON UPDATE " + strings.ToUpper(onUpdate)
	}
	if onDelete = strings.TrimSpace(onDelete); onDelete != "" && !strings.EqualFold(onDelete, "NO ACTION") {
		sql += " ON DELETE " + strings.ToUpper(onDelete)
	}
	return sql, nil
}

// AddCheckSQL adds a named CHECK constraint. SQLite needs a table rebuild.
func AddCheckSQL(kind Kind, ns, table, name, expr string) (string, error) {
	table, err := requireDDLName(kind, "table", table)
	if err != nil {
		return "", err
	}
	if kind == SQLite {
		return "", errors.New("SQLite CHECK constraints must be added by rebuilding the table")
	}
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return "", errors.New("CHECK expression is required")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "chk_" + table
	}
	return "ALTER TABLE " + kind.QuoteQualified(ns, table) + " ADD CONSTRAINT " + kind.QuoteIdent(name) + " CHECK (" + expr + ")", nil
}

// DropConstraintSQL drops a named foreign key or check constraint.
func DropConstraintSQL(kind Kind, ns, table, name string) (string, error) {
	table, err := requireDDLName(kind, "table", table)
	if err != nil {
		return "", err
	}
	name = strings.TrimSpace(name)
	if name == "" || name == "CHECK" {
		return "", errors.New("this constraint has no name and cannot be dropped from the designer")
	}
	if kind == SQLite {
		return "", errors.New("SQLite constraints must be dropped by rebuilding the table")
	}
	q := kind.QuoteQualified(ns, table)
	switch kind {
	case MySQL, MariaDB, TiDB, OceanBase, SingleStore:
		return "ALTER TABLE " + q + " DROP FOREIGN KEY " + kind.QuoteIdent(name), nil
	case SQLServer:
		return "ALTER TABLE " + q + " DROP CONSTRAINT " + kind.QuoteIdent(name), nil
	default:
		return "ALTER TABLE " + q + " DROP CONSTRAINT " + kind.QuoteIdent(name), nil
	}
}

// CopyTableSQL builds statements to create a table copy and optionally copy
// its rows. It is a structural snapshot; triggers and foreign keys are not
// duplicated by the generic form.
func CopyTableSQL(kind Kind, srcNS, src, dstNS, dst string, includeData bool) ([]string, error) {
	src, err := requireDDLName(kind, "table", src)
	if err != nil {
		return nil, err
	}
	dst, err = requireDDLName(kind, "target table", dst)
	if err != nil {
		return nil, err
	}
	from, to := kind.QuoteQualified(srcNS, src), kind.QuoteQualified(dstNS, dst)
	var out []string
	switch kind {
	case MySQL, MariaDB, TiDB, OceanBase, SingleStore:
		out = append(out, "CREATE TABLE "+to+" LIKE "+from)
	case Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum:
		out = append(out, "CREATE TABLE "+to+" (LIKE "+from+" INCLUDING ALL)")
	case SQLServer:
		out = append(out, "SELECT * INTO "+to+" FROM "+from+" WHERE 1=0")
	default:
		out = append(out, "CREATE TABLE "+to+" AS SELECT * FROM "+from+" WHERE 1=0")
	}
	if includeData {
		out = append(out, "INSERT INTO "+to+" SELECT * FROM "+from)
	}
	return out, nil
}

// AddPrimaryKeySQL adds a primary key constraint to a table.
func AddPrimaryKeySQL(kind Kind, ns, table, name string, cols []string) (string, error) {
	table, err := requireDDLName(kind, "table", table)
	if err != nil {
		return "", err
	}
	if kind == SQLite {
		return "", errors.New("SQLite primary keys require rebuilding the table")
	}
	if len(cols) == 0 {
		return "", errors.New("choose at least one primary key column")
	}
	qcols := make([]string, len(cols))
	for i, c := range cols {
		qcols[i] = kind.QuoteIdent(strings.TrimSpace(c))
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "pk_" + table
	}
	return "ALTER TABLE " + kind.QuoteQualified(ns, table) + " ADD CONSTRAINT " + kind.QuoteIdent(name) + " PRIMARY KEY (" + strings.Join(qcols, ", ") + ")", nil
}

// DropPrimaryKeySQL removes the primary key from a table.
func DropPrimaryKeySQL(kind Kind, ns, table, name string) (string, error) {
	table, err := requireDDLName(kind, "table", table)
	if err != nil {
		return "", err
	}
	if kind == SQLite {
		return "", errors.New("SQLite primary keys require rebuilding the table")
	}
	q := kind.QuoteQualified(ns, table)
	switch kind {
	case MySQL, MariaDB, TiDB, OceanBase, SingleStore:
		return "ALTER TABLE " + q + " DROP PRIMARY KEY", nil
	case Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum:
		if strings.TrimSpace(name) == "" {
			name = table + "_pkey"
		}
		return "ALTER TABLE " + q + " DROP CONSTRAINT " + kind.QuoteIdent(name), nil
	default:
		if strings.TrimSpace(name) == "" {
			return "", errors.New("primary key constraint name is required")
		}
		return "ALTER TABLE " + q + " DROP CONSTRAINT " + kind.QuoteIdent(name), nil
	}
}
