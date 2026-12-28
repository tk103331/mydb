package database

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// inspectVertica reads metadata from Vertica's v_catalog views, falling back
// to information_schema when the catalog query shape is unavailable.
func (s *Session) inspectVertica(ctx context.Context) ([]Namespace, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT schema_name FROM v_catalog.schemata
		WHERE schema_name NOT IN ('v_catalog','v_monitor','v_internal','v_func','pg_catalog')
		ORDER BY schema_name`)
	if err != nil {
		return s.inspectInfoSchema(ctx)
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return s.inspectInfoSchema(ctx)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return s.inspectInfoSchema(ctx)
	}
	rows.Close()

	var out []Namespace
	for _, schema := range names {
		ns := Namespace{Name: schema}
		tables := map[string]*Table{}
		var order []*Table
		trows, err := s.db.QueryContext(ctx, `SELECT table_name, table_type FROM v_catalog.tables
			WHERE table_schema = ? ORDER BY table_name`, schema)
		if err != nil {
			return s.inspectInfoSchema(ctx)
		}
		for trows.Next() {
			var name, typ string
			if err := trows.Scan(&name, &typ); err != nil {
				trows.Close()
				return s.inspectInfoSchema(ctx)
			}
			isView := strings.Contains(strings.ToUpper(typ), "VIEW")
			t := &Table{Namespace: schema, Name: name, IsView: isView}
			tables[name] = t
			order = append(order, t)
		}
		if err := trows.Err(); err != nil {
			trows.Close()
			return s.inspectInfoSchema(ctx)
		}
		trows.Close()

		if vrows, err := s.db.QueryContext(ctx, `SELECT table_name, COALESCE(view_definition, '')
			FROM v_catalog.views WHERE table_schema = ? ORDER BY table_name`, schema); err == nil {
			for vrows.Next() {
				var name, def string
				if vrows.Scan(&name, &def) == nil {
					t := tables[name]
					if t == nil {
						t = &Table{Namespace: schema, Name: name, IsView: true}
						tables[name] = t
						order = append(order, t)
					}
					t.IsView = true
					def = strings.TrimSpace(def)
					if def != "" {
						t.DDL = "CREATE VIEW " + Vertica.QuoteQualified(schema, name) + " AS\n" + def
					}
				}
			}
			vrows.Close()
		}

		crows, err := s.db.QueryContext(ctx, `SELECT table_name, column_name, data_type,
			CASE WHEN is_nullable THEN 'YES' ELSE 'NO' END,
			COALESCE(column_default,''), numeric_precision, numeric_scale,
			character_maximum_length, ordinal_position
			FROM v_catalog.columns WHERE table_schema = ? ORDER BY table_name, ordinal_position`, schema)
		if err != nil {
			return s.inspectInfoSchema(ctx)
		}
		for crows.Next() {
			var table, name, typ, nullable, def string
			var precision, scale, length sql.NullInt64
			var pos int
			if err := crows.Scan(&table, &name, &typ, &nullable, &def, &precision, &scale, &length, &pos); err != nil {
				crows.Close()
				return s.inspectInfoSchema(ctx)
			}
			t := tables[table]
			if t == nil {
				continue
			}
			if length.Valid && strings.Contains(strings.ToLower(typ), "char") && !strings.Contains(typ, "(") {
				typ = fmt.Sprintf("%s(%d)", typ, length.Int64)
			} else if precision.Valid && strings.Contains(strings.ToLower(typ), "numeric") && !strings.Contains(typ, "(") {
				if scale.Valid {
					typ = fmt.Sprintf("%s(%d,%d)", typ, precision.Int64, scale.Int64)
				} else {
					typ = fmt.Sprintf("%s(%d)", typ, precision.Int64)
				}
			}
			t.Columns = append(t.Columns, Column{
				Name: name, Type: typ, Nullable: strings.EqualFold(nullable, "YES"),
				Default: def, HasDefault: strings.TrimSpace(def) != "", Position: pos,
			})
		}
		if err := crows.Err(); err != nil {
			crows.Close()
			return s.inspectInfoSchema(ctx)
		}
		crows.Close()

		if prows, err := s.db.QueryContext(ctx, `SELECT table_name, column_name
			FROM v_catalog.primary_keys WHERE table_schema = ?
			ORDER BY table_name, ordinal_position`, schema); err == nil {
			for prows.Next() {
				var table, col string
				if prows.Scan(&table, &col) == nil {
					if t := tables[table]; t != nil {
						t.PrimaryKey = append(t.PrimaryKey, col)
						if c, _ := t.Column(col); c != nil {
							c.PrimaryKey, c.Nullable = true, false
						}
					}
				}
			}
			prows.Close()
		}
		for _, t := range order {
			if !t.IsView {
				t.DDL = buildDDLForKind(Vertica, t)
			}
		}
		ns.Tables = order
		out = append(out, ns)
	}
	return out, nil
}
