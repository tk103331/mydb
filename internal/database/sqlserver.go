package database

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// inspectSQLServer reads schemas, tables, views, columns, keys and indexes
// from the SQL Server catalog views of the connected database.
func (s *Session) inspectSQLServer(ctx context.Context) ([]Namespace, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT s.name, o.name, o.type, CAST(ISNULL(p.rows, 0) AS BIGINT)
		FROM sys.objects o
		JOIN sys.schemas s ON s.schema_id = o.schema_id
		LEFT JOIN (
		  SELECT object_id, SUM(rows) AS rows FROM sys.partitions WHERE index_id IN (0, 1) GROUP BY object_id
		) p ON p.object_id = o.object_id
		WHERE o.type IN ('U', 'V') AND o.is_ms_shipped = 0 AND s.name NOT IN ('sys', 'INFORMATION_SCHEMA')
		ORDER BY s.name, CASE WHEN o.type = 'U' THEN 0 ELSE 1 END, o.name`)
	if err != nil {
		return nil, err
	}
	var out []Namespace
	nsIdx := map[string]int{}
	tables := map[string]*Table{}
	key := func(schema, table string) string { return schema + "\x00" + table }
	for rows.Next() {
		var schema, name, typ string
		var est int64
		if err := rows.Scan(&schema, &name, &typ, &est); err != nil {
			rows.Close()
			return nil, err
		}
		idx, ok := nsIdx[schema]
		if !ok {
			idx = len(out)
			nsIdx[schema] = idx
			out = append(out, Namespace{Name: schema})
		}
		t := &Table{Namespace: schema, Name: name, IsView: strings.TrimSpace(typ) == "V", RowCount: est}
		out[idx].Tables = append(out[idx].Tables, t)
		tables[key(schema, name)] = t
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	// Columns, with types formatted from catalog lengths/precision.
	rows, err = s.db.QueryContext(ctx, `
		SELECT s.name, o.name, c.name, ty.name, c.max_length, c.precision, c.scale,
		       c.is_nullable, c.is_identity, c.is_computed, COALESCE(dc.definition, ''), c.column_id
		FROM sys.columns c
		JOIN sys.objects o ON o.object_id = c.object_id
		JOIN sys.schemas s ON s.schema_id = o.schema_id
		JOIN sys.types ty ON ty.user_type_id = c.user_type_id
		LEFT JOIN sys.default_constraints dc ON dc.parent_object_id = c.object_id AND dc.parent_column_id = c.column_id
		WHERE o.type IN ('U', 'V') AND o.is_ms_shipped = 0 AND s.name NOT IN ('sys', 'INFORMATION_SCHEMA')
		ORDER BY s.name, o.name, c.column_id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var schema, table, name, typName, def string
		var maxLen, precision, scale, colID int64
		var nullable, identity, computed bool
		if err := rows.Scan(&schema, &table, &name, &typName, &maxLen, &precision, &scale, &nullable, &identity, &computed, &def, &colID); err != nil {
			rows.Close()
			return nil, err
		}
		t := tables[key(schema, table)]
		if t == nil {
			continue
		}
		t.Columns = append(t.Columns, Column{
			Name:          name,
			Type:          sqlServerType(typName, maxLen, precision, scale),
			Nullable:      nullable,
			Default:       def,
			HasDefault:    def != "" || identity || computed,
			AutoIncrement: identity,
			Generated:     computed,
			Position:      int(colID),
		})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	// Primary keys in key order.
	rows, err = s.db.QueryContext(ctx, `
		SELECT s.name, t.name, c.name
		FROM sys.indexes i
		JOIN sys.index_columns ic ON ic.object_id = i.object_id AND ic.index_id = i.index_id
		JOIN sys.columns c ON c.object_id = ic.object_id AND c.column_id = ic.column_id
		JOIN sys.tables t ON t.object_id = i.object_id
		JOIN sys.schemas s ON s.schema_id = t.schema_id
		WHERE i.is_primary_key = 1 AND ic.is_included_column = 0
		ORDER BY s.name, t.name, ic.key_ordinal`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var schema, table, col string
		if err := rows.Scan(&schema, &table, &col); err != nil {
			rows.Close()
			return nil, err
		}
		if t := tables[key(schema, table)]; t != nil {
			t.PrimaryKey = append(t.PrimaryKey, col)
			if c, _ := t.Column(col); c != nil {
				c.PrimaryKey = true
				c.Nullable = false
			}
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	// Non-primary indexes with their key columns.
	rows, err = s.db.QueryContext(ctx, `
		SELECT s.name, t.name, i.name, i.is_unique, COALESCE(i.filter_definition, ''), ic.key_ordinal, c.name
		FROM sys.indexes i
		JOIN sys.tables t ON t.object_id = i.object_id
		JOIN sys.schemas s ON s.schema_id = t.schema_id
		JOIN sys.index_columns ic ON ic.object_id = i.object_id AND ic.index_id = i.index_id AND ic.is_included_column = 0
		JOIN sys.columns c ON c.object_id = ic.object_id AND c.column_id = ic.column_id
		WHERE i.index_id > 0 AND i.type > 0 AND i.is_hypothetical = 0 AND i.is_primary_key = 0
		  AND i.name IS NOT NULL AND t.is_ms_shipped = 0 AND s.name NOT IN ('sys', 'INFORMATION_SCHEMA')
		ORDER BY s.name, t.name, i.name, ic.key_ordinal`)
	if err != nil {
		return nil, err
	}
	type idxKey struct{ schema, table, name string }
	idxMap := map[idxKey]*Index{}
	var idxOrder []idxKey
	for rows.Next() {
		var schema, table, name, filter, col string
		var unique bool
		var ord int64
		if err := rows.Scan(&schema, &table, &name, &unique, &filter, &ord, &col); err != nil {
			rows.Close()
			return nil, err
		}
		k := idxKey{schema, table, name}
		idx := idxMap[k]
		if idx == nil {
			idx = &Index{Name: name, Unique: unique}
			idxMap[k] = idx
			idxOrder = append(idxOrder, k)
			if filter != "" {
				idx.Definition = "WHERE " + filter
			}
		}
		idx.Columns = append(idx.Columns, col)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for _, k := range idxOrder {
		t := tables[key(k.schema, k.table)]
		if t == nil {
			continue
		}
		idx := idxMap[k]
		cols := make([]string, len(idx.Columns))
		for i, c := range idx.Columns {
			cols[i] = SQLServer.QuoteIdent(c)
		}
		def := "CREATE "
		if idx.Unique {
			def += "UNIQUE "
		}
		def += "INDEX " + SQLServer.QuoteIdent(idx.Name) + " ON " + SQLServer.QuoteQualified(k.schema, k.table) + " (" + strings.Join(cols, ", ") + ")"
		if strings.HasPrefix(idx.Definition, "WHERE ") {
			def += " " + idx.Definition
		}
		idx.Definition = def
		t.Indexes = append(t.Indexes, *idx)
	}

	for i := range out {
		for _, t := range out[i].Tables {
			if !t.IsView {
				t.DDL = buildSQLServerDDL(t)
			}
		}
	}
	return out, nil
}

// sqlServerType formats a SQL Server type name with its length or precision.
func sqlServerType(name string, maxLen, precision, scale int64) string {
	switch strings.ToLower(name) {
	case "nvarchar", "nchar":
		if maxLen == -1 {
			return name + "(max)"
		}
		return fmt.Sprintf("%s(%d)", name, maxLen/2)
	case "varchar", "char", "varbinary", "binary":
		if maxLen == -1 {
			return name + "(max)"
		}
		return fmt.Sprintf("%s(%d)", name, maxLen)
	case "decimal", "numeric":
		return fmt.Sprintf("%s(%d,%d)", name, precision, scale)
	case "datetime2", "datetimeoffset", "time":
		return fmt.Sprintf("%s(%d)", name, scale)
	}
	return name
}

// buildSQLServerDDL builds a CREATE TABLE statement from inspected metadata.
func buildSQLServerDDL(t *Table) string {
	var b strings.Builder
	fmt.Fprintf(&b, "CREATE TABLE %s (\n", SQLServer.QuoteQualified(t.Namespace, t.Name))
	var lines []string
	for _, c := range t.Columns {
		line := "  " + SQLServer.QuoteIdent(c.Name) + " " + c.Type
		if c.AutoIncrement {
			line += " IDENTITY(1,1)"
		}
		if !c.Nullable || c.PrimaryKey {
			line += " NOT NULL"
		}
		if c.Default != "" && !c.AutoIncrement && !c.Generated {
			line += " DEFAULT " + c.Default
		}
		lines = append(lines, line)
	}
	if len(t.PrimaryKey) > 0 {
		quoted := make([]string, len(t.PrimaryKey))
		for i, k := range t.PrimaryKey {
			quoted[i] = SQLServer.QuoteIdent(k)
		}
		lines = append(lines, "  PRIMARY KEY ("+strings.Join(quoted, ", ")+")")
	}
	b.WriteString(strings.Join(lines, ",\n"))
	b.WriteString("\n);")
	return b.String()
}

// sqlServerViewDDL reads a view's definition from sys.sql_modules.
func (s *Session) sqlServerViewDDL(ctx context.Context, t *Table) (string, error) {
	var def sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT m.definition
		FROM sys.sql_modules m
		JOIN sys.objects o ON o.object_id = m.object_id
		JOIN sys.schemas s ON s.schema_id = o.schema_id
		WHERE s.name = @p1 AND o.name = @p2`, t.Namespace, t.Name).Scan(&def)
	if err != nil {
		return "", err
	}
	if !def.Valid || strings.TrimSpace(def.String) == "" {
		return "", fmt.Errorf("no definition for view %s", t.Name)
	}
	return def.String, nil
}
