package database

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

func exasolColumnType(typ string, maxSize, precision, scale sql.NullInt64) string {
	if strings.Contains(typ, "(") {
		return typ
	}
	upper := strings.ToUpper(typ)
	if strings.Contains(upper, "CHAR") && maxSize.Valid && maxSize.Int64 > 0 {
		return fmt.Sprintf("%s(%d)", typ, maxSize.Int64)
	}
	if (strings.Contains(upper, "DECIMAL") || strings.Contains(upper, "NUMERIC")) && precision.Valid && precision.Int64 > 0 {
		if scale.Valid && scale.Int64 > 0 {
			return fmt.Sprintf("%s(%d,%d)", typ, precision.Int64, scale.Int64)
		}
		return fmt.Sprintf("%s(%d)", typ, precision.Int64)
	}
	return typ
}

// inspectExasol reads schemas, tables, views and columns from Exasol's
// EXA_ALL_* catalog views.
func (s *Session) inspectExasol(ctx context.Context) ([]Namespace, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT SCHEMA_NAME FROM SYS.EXA_ALL_SCHEMAS ORDER BY SCHEMA_NAME`)
	if err != nil {
		rows, err = s.db.QueryContext(ctx, `SELECT SCHEMA_NAME FROM SYS.EXA_SCHEMAS ORDER BY SCHEMA_NAME`)
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, err
		}
		if strings.EqualFold(name, "SYS") {
			continue
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	var out []Namespace
	for _, schema := range names {
		ns := Namespace{Name: schema}
		tables := map[string]*Table{}
		var order []*Table
		trows, err := s.db.QueryContext(ctx, `SELECT TABLE_NAME FROM SYS.EXA_ALL_TABLES
			WHERE TABLE_SCHEMA = ? ORDER BY TABLE_NAME`, schema)
		if err != nil {
			return nil, err
		}
		for trows.Next() {
			var name string
			if err := trows.Scan(&name); err != nil {
				trows.Close()
				return nil, err
			}
			t := &Table{Namespace: schema, Name: name}
			tables[name] = t
			order = append(order, t)
		}
		if err := trows.Err(); err != nil {
			trows.Close()
			return nil, err
		}
		trows.Close()

		if vrows, err := s.db.QueryContext(ctx, `SELECT VIEW_NAME, COALESCE(VIEW_DEFINITION, '')
			FROM SYS.EXA_ALL_VIEWS WHERE VIEW_SCHEMA = ? ORDER BY VIEW_NAME`, schema); err == nil {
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
						if strings.HasPrefix(strings.ToUpper(def), "CREATE") {
							t.DDL = def
						} else {
							t.DDL = "CREATE VIEW " + Exasol.QuoteQualified(schema, name) + " AS\n" + def
						}
					}
				}
			}
			vrows.Close()
		}

		crows, err := s.db.QueryContext(ctx, `SELECT COLUMN_TABLE, COLUMN_NAME, COLUMN_TYPE, COLUMN_MAXSIZE,
			COLUMN_NUM_PREC, COLUMN_NUM_SCALE, COALESCE(CAST(COLUMN_IS_NULLABLE AS VARCHAR(10)), 'YES'),
			CAST(COALESCE(COLUMN_DEFAULT, '') AS VARCHAR(2000)), COLUMN_POSITION
			FROM SYS.EXA_ALL_COLUMNS WHERE COLUMN_SCHEMA = ?
			ORDER BY COLUMN_TABLE, COLUMN_POSITION`, schema)
		if err != nil {
			return nil, err
		}
		for crows.Next() {
			var table, name, typ, nullable, def string
			var maxSize, precision, scale sql.NullInt64
			var pos int
			if err := crows.Scan(&table, &name, &typ, &maxSize, &precision, &scale, &nullable, &def, &pos); err != nil {
				crows.Close()
				return nil, err
			}
			t := tables[table]
			if t == nil {
				continue
			}
			t.Columns = append(t.Columns, Column{
				Name: name, Type: exasolColumnType(typ, maxSize, precision, scale),
				Nullable: strings.EqualFold(nullable, "YES") || strings.EqualFold(nullable, "TRUE") || nullable == "1",
				Default:  def, HasDefault: strings.TrimSpace(def) != "", Position: pos,
			})
		}
		if err := crows.Err(); err != nil {
			crows.Close()
			return nil, err
		}
		crows.Close()
		for _, t := range order {
			if !t.IsView {
				t.DDL = buildDDLForKind(Exasol, t)
			}
		}
		ns.Tables = order
		out = append(out, ns)
	}
	return out, nil
}
