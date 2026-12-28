package database

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// inspectInfoSchema reads metadata through the SQL standard
// information_schema views. It is used by PostgreSQL-protocol engines whose
// pg_catalog columns differ from PostgreSQL, and by Snowflake, Trino and
// Databricks SQL.
func (s *Session) inspectInfoSchema(ctx context.Context) ([]Namespace, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT schema_name FROM information_schema.schemata
		WHERE lower(schema_name) NOT LIKE 'pg_%'
		  AND lower(schema_name) NOT LIKE 'mz_%'
		  AND lower(schema_name) NOT LIKE 'rw_%'
		  AND lower(schema_name) NOT IN ('information_schema','sys','blob','_statistics_')
		ORDER BY schema_name`)
	if err != nil {
		return nil, err
	}
	var nss []Namespace
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, err
		}
		nss = append(nss, Namespace{Name: name})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	ph1 := s.kind.Placeholder(1)
	ph2 := s.kind.Placeholder(2)
	for ni := range nss {
		ns := &nss[ni]
		tables := map[string]*Table{}
		var order []*Table
		trows, err := s.db.QueryContext(ctx, `SELECT table_name, table_type FROM information_schema.tables
			WHERE table_schema=`+ph1+` ORDER BY table_name`, ns.Name)
		if err != nil {
			return nil, err
		}
		for trows.Next() {
			var name, typ string
			if err := trows.Scan(&name, &typ); err != nil {
				trows.Close()
				return nil, err
			}
			t := &Table{Namespace: ns.Name, Name: name, IsView: strings.Contains(strings.ToUpper(typ), "VIEW")}
			tables[name] = t
			order = append(order, t)
		}
		if err := trows.Err(); err != nil {
			trows.Close()
			return nil, err
		}
		trows.Close()
		crows, err := s.db.QueryContext(ctx, `SELECT table_name, column_name, data_type, is_nullable,
			COALESCE(column_default,''), numeric_precision, numeric_scale, character_maximum_length, ordinal_position
			FROM information_schema.columns WHERE table_schema=`+ph1+` ORDER BY table_name, ordinal_position`, ns.Name)
		fullCols := err == nil
		if err != nil {
			// Some information_schema implementations (Presto, Athena and a
			// few cloud engines) omit precision/length columns; fall back to
			// the minimal standard column set.
			crows, err = s.db.QueryContext(ctx, `SELECT table_name, column_name, data_type, is_nullable,
				COALESCE(column_default,''), ordinal_position
				FROM information_schema.columns WHERE table_schema=`+ph1+` ORDER BY table_name, ordinal_position`, ns.Name)
		}
		if err != nil {
			return nil, err
		}
		for crows.Next() {
			var table, name, typ, nullable, def string
			var precision, scale, length sql.NullInt64
			var pos int
			if fullCols {
				if err := crows.Scan(&table, &name, &typ, &nullable, &def, &precision, &scale, &length, &pos); err != nil {
					crows.Close()
					return nil, err
				}
			} else if err := crows.Scan(&table, &name, &typ, &nullable, &def, &pos); err != nil {
				crows.Close()
				return nil, err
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
			return nil, err
		}
		crows.Close()
		// Primary keys: information_schema constraints are available on
		// Redshift and many compatible servers; failures are tolerated.
		if prows, err := s.db.QueryContext(ctx, `SELECT kcu.table_name, kcu.column_name
			FROM information_schema.table_constraints tc
			JOIN information_schema.key_column_usage kcu
			  ON kcu.constraint_name=tc.constraint_name AND kcu.table_schema=tc.table_schema
			WHERE tc.table_schema=`+ph1+` AND tc.constraint_type='PRIMARY KEY'
			ORDER BY kcu.table_name, kcu.ordinal_position`, ns.Name); err == nil {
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
			if t.IsView {
				var def sql.NullString
				_ = s.db.QueryRowContext(ctx, `SELECT view_definition FROM information_schema.views WHERE table_schema=`+ph1+` AND table_name=`+ph2, ns.Name, t.Name).Scan(&def)
				if (!def.Valid || strings.TrimSpace(def.String) == "") && s.kind.Dialect() == "postgres" {
					// Older PostgreSQL-protocol engines and late-binding
					// views may not populate information_schema.views;
					// pg_views is the fallback where available.
					_ = s.db.QueryRowContext(ctx, `SELECT definition FROM pg_views WHERE schemaname=`+ph1+` AND viewname=`+ph2, ns.Name, t.Name).Scan(&def)
				}
				if def.Valid && strings.TrimSpace(def.String) != "" {
					t.DDL = "CREATE VIEW " + s.kind.QuoteQualified(ns.Name, t.Name) + " AS\n" + strings.TrimSpace(def.String)
				}
			}
			ns.Tables = append(ns.Tables, t)
		}
	}
	return nss, nil
}
