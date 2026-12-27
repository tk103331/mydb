package database

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// inspectCockroach reads CockroachDB schemas through information_schema and
// pg_indexes, which are portable across CockroachDB versions.
func (s *Session) inspectCockroach(ctx context.Context) ([]Namespace, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT schema_name FROM information_schema.schemata
		WHERE schema_name NOT IN ('pg_catalog', 'information_schema', 'crdb_internal', 'pg_extension')
		  AND schema_name NOT LIKE 'pg_temp%'
		ORDER BY schema_name`)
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
		// Tables and views.
		trows, err := s.db.QueryContext(ctx, `
			SELECT table_name, table_type FROM information_schema.tables
			WHERE table_schema = $1 ORDER BY table_name`, nsName)
		if err != nil {
			return nil, err
		}
		for trows.Next() {
			var name, typ string
			if err := trows.Scan(&name, &typ); err != nil {
				trows.Close()
				return nil, err
			}
			t := &Table{Namespace: nsName, Name: name, IsView: strings.Contains(strings.ToUpper(typ), "VIEW")}
			tables[name] = t
			ns.Tables = append(ns.Tables, t)
		}
		if err := trows.Err(); err != nil {
			trows.Close()
			return nil, err
		}
		trows.Close()

		// Columns.
		crows, err := s.db.QueryContext(ctx, `
			SELECT table_name, column_name, data_type, character_maximum_length, numeric_precision, numeric_scale,
			       is_nullable, column_default, ordinal_position, is_generated, is_identity
			FROM information_schema.columns WHERE table_schema = $1
			ORDER BY table_name, ordinal_position`, nsName)
		if err != nil {
			return nil, err
		}
		for crows.Next() {
			var table, name, typ, nullable, generated, identity string
			var charLen, numPrec, numScale sql.NullInt64
			var def sql.NullString
			var pos int64
			if err := crows.Scan(&table, &name, &typ, &charLen, &numPrec, &numScale, &nullable, &def, &pos, &generated, &identity); err != nil {
				crows.Close()
				return nil, err
			}
			t := tables[table]
			if t == nil {
				continue
			}
			d := strings.TrimSpace(def.String)
			isGenerated := strings.EqualFold(generated, "ALWAYS")
			autoInc := strings.EqualFold(identity, "YES") || strings.Contains(d, "nextval(") || strings.Contains(d, "unique_rowid()")
			t.Columns = append(t.Columns, Column{
				Name:          name,
				Type:          cockroachType(typ, charLen, numPrec, numScale),
				Nullable:      strings.EqualFold(nullable, "YES"),
				Default:       d,
				HasDefault:    d != "" || autoInc || isGenerated,
				AutoIncrement: autoInc,
				Generated:     isGenerated,
				Position:      int(pos),
			})
		}
		if err := crows.Err(); err != nil {
			crows.Close()
			return nil, err
		}
		crows.Close()

		// Primary keys in key order.
		prows, err := s.db.QueryContext(ctx, `
			SELECT tc.table_name, kcu.column_name
			FROM information_schema.table_constraints tc
			JOIN information_schema.key_column_usage kcu
			  ON kcu.constraint_name = tc.constraint_name
			 AND kcu.table_schema = tc.table_schema
			 AND kcu.table_name = tc.table_name
			WHERE tc.table_schema = $1 AND tc.constraint_type = 'PRIMARY KEY'
			ORDER BY tc.table_name, kcu.ordinal_position`, nsName)
		if err != nil {
			return nil, err
		}
		for prows.Next() {
			var table, col string
			if err := prows.Scan(&table, &col); err != nil {
				prows.Close()
				return nil, err
			}
			if t := tables[table]; t != nil {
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

		// Secondary indexes from pg_indexes.
		if irows, err := s.db.QueryContext(ctx, `SELECT tablename, indexname, indexdef FROM pg_indexes WHERE schemaname = $1 ORDER BY tablename, indexname`, nsName); err == nil {
			for irows.Next() {
				var table, name, def string
				if err := irows.Scan(&table, &name, &def); err != nil {
					continue
				}
				t := tables[table]
				if t == nil || strings.HasSuffix(name, "_pkey") {
					continue
				}
				idx := Index{
					Name:       name,
					Unique:     strings.HasPrefix(strings.ToUpper(def), "CREATE UNIQUE INDEX"),
					Definition: def,
					Columns:    parseIndexDefColumns(def),
				}
				t.Indexes = append(t.Indexes, idx)
			}
			irows.Close()
		}

		for _, t := range ns.Tables {
			if !t.IsView {
				t.DDL = buildCockroachDDL(t)
			}
		}
		out = append(out, ns)
	}
	return out, nil
}

// cockroachType formats a CockroachDB column type with length or precision.
func cockroachType(typ string, charLen, precision, scale sql.NullInt64) string {
	lower := strings.ToLower(strings.TrimSpace(typ))
	switch {
	case strings.Contains(lower, "char") || strings.Contains(lower, "bit") || strings.HasPrefix(lower, "string"):
		if charLen.Valid && charLen.Int64 > 0 {
			return fmt.Sprintf("%s(%d)", typ, charLen.Int64)
		}
	case lower == "numeric" || lower == "decimal":
		if precision.Valid {
			if scale.Valid && scale.Int64 != 0 {
				return fmt.Sprintf("%s(%d,%d)", typ, precision.Int64, scale.Int64)
			}
			return fmt.Sprintf("%s(%d)", typ, precision.Int64)
		}
	}
	return typ
}

// parseIndexDefColumns extracts the key column names from a CREATE INDEX
// statement such as CREATE UNIQUE INDEX "i" ON "s"."t" ("a" ASC, "b" DESC).
func parseIndexDefColumns(def string) []string {
	open := strings.Index(def, "(")
	if open < 0 {
		return nil
	}
	depth := 0
	end := -1
	for i := open; i < len(def); i++ {
		switch def[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				end = i
			}
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		return nil
	}
	var cols []string
	for _, part := range strings.Split(def[open+1:end], ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		// Drop sort direction and opclass suffixes.
		fields := strings.Fields(part)
		if len(fields) > 0 {
			name := strings.Trim(fields[0], `"`)
			cols = append(cols, name)
		}
	}
	return cols
}

// buildCockroachDDL builds a CREATE TABLE statement from inspected metadata.
func buildCockroachDDL(t *Table) string {
	var b strings.Builder
	fmt.Fprintf(&b, "CREATE TABLE %s (\n", CockroachDB.QuoteQualified(t.Namespace, t.Name))
	var lines []string
	for _, c := range t.Columns {
		line := "  " + CockroachDB.QuoteIdent(c.Name) + " " + c.Type
		if c.Default != "" && !c.AutoIncrement && !c.Generated {
			line += " DEFAULT " + c.Default
		}
		if !c.Nullable || c.PrimaryKey {
			line += " NOT NULL"
		}
		lines = append(lines, line)
	}
	if len(t.PrimaryKey) > 0 {
		quoted := make([]string, len(t.PrimaryKey))
		for i, k := range t.PrimaryKey {
			quoted[i] = CockroachDB.QuoteIdent(k)
		}
		lines = append(lines, "  PRIMARY KEY ("+strings.Join(quoted, ", ")+")")
	}
	b.WriteString(strings.Join(lines, ",\n"))
	b.WriteString("\n);")
	return b.String()
}

// cockroachViewDDL builds a CREATE VIEW statement from information_schema.
func (s *Session) cockroachViewDDL(ctx context.Context, t *Table) (string, error) {
	var def sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT view_definition FROM information_schema.views WHERE table_schema = $1 AND table_name = $2`, t.Namespace, t.Name).Scan(&def)
	if err != nil {
		return "", err
	}
	if !def.Valid || strings.TrimSpace(def.String) == "" {
		return "", fmt.Errorf("no definition for view %s", t.Name)
	}
	return "CREATE VIEW " + CockroachDB.QuoteQualified(t.Namespace, t.Name) + " AS\n" + strings.TrimSpace(def.String), nil
}
