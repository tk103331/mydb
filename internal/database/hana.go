package database

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

func hanaColumnType(name string, length, scale sql.NullInt64) string {
	if strings.Contains(name, "(") {
		return name
	}
	upper := strings.ToUpper(name)
	if strings.Contains(upper, "CHAR") && length.Valid && length.Int64 > 0 {
		return fmt.Sprintf("%s(%d)", name, length.Int64)
	}
	if (strings.Contains(upper, "DECIMAL") || strings.Contains(upper, "NUMERIC")) && length.Valid {
		if scale.Valid && scale.Int64 > 0 {
			return fmt.Sprintf("%s(%d,%d)", name, length.Int64, scale.Int64)
		}
		return fmt.Sprintf("%s(%d)", name, length.Int64)
	}
	return name
}

// inspectHANA reads schemas, tables, views, columns and primary keys from
// SAP HANA's SYS catalog views.
func (s *Session) inspectHANA(ctx context.Context) ([]Namespace, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT SCHEMA_NAME FROM SYS.SCHEMAS ORDER BY SCHEMA_NAME`)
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
		upper := strings.ToUpper(name)
		if upper == "SYS" || upper == "SYSTEM" || strings.HasPrefix(upper, "_SYS") {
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
		trows, err := s.db.QueryContext(ctx, `SELECT TABLE_NAME FROM SYS.TABLES WHERE SCHEMA_NAME = ? ORDER BY TABLE_NAME`, schema)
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

		// Views are optional across HANA versions; tolerate query failures.
		if vrows, err := s.db.QueryContext(ctx, `SELECT VIEW_NAME, CAST(COALESCE(VIEW_DEFINITION, '') AS NVARCHAR(5000))
			FROM SYS.VIEWS WHERE SCHEMA_NAME = ? ORDER BY VIEW_NAME`, schema); err == nil {
			for vrows.Next() {
				var name, def string
				if vrows.Scan(&name, &def) == nil {
					if _, exists := tables[name]; !exists {
						t := &Table{Namespace: schema, Name: name, IsView: true}
						def = strings.TrimSpace(def)
						if def != "" {
							t.DDL = "CREATE VIEW " + HANA.QuoteQualified(schema, name) + " AS\n" + def
						}
						tables[name] = t
						order = append(order, t)
					}
				}
			}
			vrows.Close()
		}

		crows, err := s.db.QueryContext(ctx, `SELECT TABLE_NAME, COLUMN_NAME, DATA_TYPE_NAME, LENGTH, SCALE,
			COALESCE(IS_NULLABLE, 'TRUE'), CAST(COALESCE(DEFAULT_VALUE, '') AS NVARCHAR(2000)), POSITION
			FROM SYS.COLUMNS WHERE SCHEMA_NAME = ? ORDER BY TABLE_NAME, POSITION`, schema)
		if err != nil {
			return nil, err
		}
		for crows.Next() {
			var table, name, typ, nullable, def string
			var length, scale sql.NullInt64
			var pos int
			if err := crows.Scan(&table, &name, &typ, &length, &scale, &nullable, &def, &pos); err != nil {
				crows.Close()
				return nil, err
			}
			t := tables[table]
			if t == nil {
				continue
			}
			t.Columns = append(t.Columns, Column{
				Name: name, Type: hanaColumnType(typ, length, scale),
				Nullable: strings.EqualFold(nullable, "TRUE") || nullable == "1",
				Default:  def, HasDefault: strings.TrimSpace(def) != "", Position: pos,
			})
		}
		if err := crows.Err(); err != nil {
			crows.Close()
			return nil, err
		}
		crows.Close()

		if prows, err := s.db.QueryContext(ctx, `SELECT ccu.TABLE_NAME, ccu.COLUMN_NAME
			FROM SYS.CONSTRAINTS c
			JOIN SYS.CONSTRAINT_COLUMN_USAGE ccu
			  ON ccu.SCHEMA_NAME = c.SCHEMA_NAME AND ccu.CONSTRAINT_NAME = c.CONSTRAINT_NAME
			WHERE c.SCHEMA_NAME = ? AND c.IS_PRIMARY_KEY = 'TRUE'
			ORDER BY ccu.TABLE_NAME, ccu.POSITION`, schema); err == nil {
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
				t.DDL = buildDDLForKind(HANA, t)
			}
		}
		ns.Tables = order
		out = append(out, ns)
	}
	return out, nil
}
