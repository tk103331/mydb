package database

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

func monetColumnType(typ string, digits, scale sql.NullInt64) string {
	if strings.Contains(typ, "(") {
		return typ
	}
	lower := strings.ToLower(typ)
	if (strings.Contains(lower, "char") || strings.Contains(lower, "varchar")) && digits.Valid && digits.Int64 > 0 {
		return fmt.Sprintf("%s(%d)", typ, digits.Int64)
	}
	if (strings.Contains(lower, "decimal") || strings.Contains(lower, "numeric")) && digits.Valid && digits.Int64 > 0 {
		if scale.Valid && scale.Int64 > 0 {
			return fmt.Sprintf("%s(%d,%d)", typ, digits.Int64, scale.Int64)
		}
		return fmt.Sprintf("%s(%d)", typ, digits.Int64)
	}
	return typ
}

// inspectMonetDB reads schemas, tables, views and columns from MonetDB's sys
// catalog tables.
func (s *Session) inspectMonetDB(ctx context.Context) ([]Namespace, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM sys.schemas WHERE name NOT IN ('sys', 'tmp') ORDER BY name`)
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
		trows, err := s.db.QueryContext(ctx, `SELECT t.name, COALESCE(CAST(t."query" AS VARCHAR(8192)), '')
			FROM sys.tables t JOIN sys.schemas s ON t.schema_id = s.id
			WHERE s.name = ? ORDER BY t.name`, schema)
		if err != nil {
			return nil, err
		}
		for trows.Next() {
			var name, query string
			if err := trows.Scan(&name, &query); err != nil {
				trows.Close()
				return nil, err
			}
			inner := strings.TrimSpace(query)
			t := &Table{Namespace: schema, Name: name, IsView: inner != ""}
			if t.IsView {
				if strings.HasPrefix(strings.ToUpper(inner), "CREATE") {
					t.DDL = inner
				} else {
					t.DDL = "CREATE VIEW " + MonetDB.QuoteQualified(schema, name) + " AS\n" + inner
				}
			}
			tables[name] = t
			order = append(order, t)
		}
		if err := trows.Err(); err != nil {
			trows.Close()
			return nil, err
		}
		trows.Close()

		crows, err := s.db.QueryContext(ctx, `SELECT t.name, c.name, c.type, c.type_digits, c.type_scale,
			CAST(COALESCE(c."default", '') AS VARCHAR(2000)),
			CASE WHEN c."null" THEN 'YES' ELSE 'NO' END, c.number
			FROM sys.columns c JOIN sys.tables t ON c.table_id = t.id
			JOIN sys.schemas s ON t.schema_id = s.id
			WHERE s.name = ? ORDER BY t.name, c.number`, schema)
		if err != nil {
			return nil, err
		}
		for crows.Next() {
			var table, name, typ, nullable, def string
			var digits, scale int
			var pos int
			if err := crows.Scan(&table, &name, &typ, &digits, &scale, &def, &nullable, &pos); err != nil {
				crows.Close()
				return nil, err
			}
			t := tables[table]
			if t == nil {
				continue
			}
			t.Columns = append(t.Columns, Column{
				Name: name, Type: monetColumnType(typ, nullInt(digits), nullInt(scale)),
				Nullable: strings.EqualFold(nullable, "YES"),
				Default:  def, HasDefault: strings.TrimSpace(def) != "", Position: pos + 1,
			})
		}
		if err := crows.Err(); err != nil {
			crows.Close()
			return nil, err
		}
		crows.Close()
		for _, t := range order {
			if !t.IsView {
				t.DDL = buildDDLForKind(MonetDB, t)
			}
		}
		ns.Tables = order
		out = append(out, ns)
	}
	return out, nil
}

func nullInt(v int) sql.NullInt64 { return sql.NullInt64{Int64: int64(v), Valid: true} }
