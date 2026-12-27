package database

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

var oracleSystemOwners = map[string]bool{
	"SYS": true, "SYSTEM": true, "XDB": true, "MDSYS": true, "CTXSYS": true, "WMSYS": true,
	"OUTLN": true, "DBSNMP": true, "APPQOSSYS": true, "AUDSYS": true, "OJVMSYS": true,
	"ORDDATA": true, "ORDSYS": true, "DVSYS": true, "LBACSYS": true, "OLAPSYS": true,
	"PDBADMIN": true, "DBSFWUSER": true, "REMOTE_SCHEDULER_AGENT": true, "GSMUSER": true,
	"GSMROOTUSER": true, "GSMADMIN_INTERNAL": true, "SYS$UMF": true, "ANONYMOUS": true, "SI_INFORMTN_SCHEMA": true,
}

// inspectOracle reads the schemas (owners) visible to the connected user,
// with their tables, views, columns, identity/virtual flags, keys and indexes.
func (s *Session) inspectOracle(ctx context.Context) ([]Namespace, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT owner, table_name, 'TABLE', NVL(num_rows, 0) FROM all_tables
		UNION ALL
		SELECT owner, view_name, 'VIEW', 0 FROM all_views
		ORDER BY 1, 3 DESC, 2`)
	if err != nil {
		return nil, err
	}
	var out []Namespace
	nsIdx := map[string]int{}
	tables := map[string]*Table{}
	key := func(owner, table string) string { return owner + "\x00" + table }
	for rows.Next() {
		var owner, name, typ string
		var est int64
		if err := rows.Scan(&owner, &name, &typ, &est); err != nil {
			rows.Close()
			return nil, err
		}
		if oracleSystemOwners[owner] || strings.HasPrefix(owner, "APEX_") || strings.HasPrefix(owner, "FLOWS_") {
			continue
		}
		idx, ok := nsIdx[owner]
		if !ok {
			idx = len(out)
			nsIdx[owner] = idx
			out = append(out, Namespace{Name: owner})
		}
		t := &Table{Namespace: owner, Name: name, IsView: typ == "VIEW", RowCount: est}
		out[idx].Tables = append(out[idx].Tables, t)
		tables[key(owner, name)] = t
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	for i := range out {
		owner := out[i].Name
		// Columns. VIRTUAL_COLUMN marks computed columns; data_default is LONG.
		crows, err := s.db.QueryContext(ctx, `
			SELECT table_name, column_name, data_type, data_length, data_precision, data_scale,
			       nullable, data_default, column_id, virtual_column
			FROM all_tab_cols
			WHERE owner = :1 AND hidden_column = 'NO'
			ORDER BY table_name, column_id`, owner)
		if err != nil {
			return nil, err
		}
		for crows.Next() {
			var table, name, typ, nullable, virtual string
			var length, pos int64
			var precision, scale sql.NullInt64
			var def sql.NullString
			if err := crows.Scan(&table, &name, &typ, &length, &precision, &scale, &nullable, &def, &pos, &virtual); err != nil {
				crows.Close()
				return nil, err
			}
			t := tables[key(owner, table)]
			if t == nil {
				continue
			}
			d := strings.TrimSpace(def.String)
			t.Columns = append(t.Columns, Column{
				Name:       name,
				Type:       oracleType(typ, length, precision, scale),
				Nullable:   nullable == "Y",
				Default:    d,
				HasDefault: d != "" || virtual == "YES",
				Generated:  virtual == "YES",
				Position:   int(pos),
			})
		}
		if err := crows.Err(); err != nil {
			crows.Close()
			return nil, err
		}
		crows.Close()

		// Identity columns (12c+). Older servers simply have no such view.
		if irows, err := s.db.QueryContext(ctx, `SELECT table_name, column_name FROM all_tab_identity_cols WHERE owner = :1`, owner); err == nil {
			for irows.Next() {
				var table, col string
				if err := irows.Scan(&table, &col); err == nil {
					if t := tables[key(owner, table)]; t != nil {
						if c, _ := t.Column(col); c != nil {
							c.AutoIncrement = true
							c.HasDefault = true
						}
					}
				}
			}
			irows.Close()
		}

		// Primary keys in key order.
		prows, err := s.db.QueryContext(ctx, `
			SELECT c.table_name, cc.column_name
			FROM all_constraints c
			JOIN all_cons_columns cc ON cc.owner = c.owner AND cc.constraint_name = c.constraint_name AND cc.table_name = c.table_name
			WHERE c.constraint_type = 'P' AND c.owner = :1
			ORDER BY c.table_name, cc.position`, owner)
		if err != nil {
			return nil, err
		}
		for prows.Next() {
			var table, col string
			if err := prows.Scan(&table, &col); err != nil {
				prows.Close()
				return nil, err
			}
			if t := tables[key(owner, table)]; t != nil {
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

		// Indexes that do not back a constraint.
		xrows, err := s.db.QueryContext(ctx, `
			SELECT i.table_name, i.index_name, i.uniqueness, ic.column_name
			FROM all_indexes i
			JOIN all_ind_columns ic ON ic.index_owner = i.owner AND ic.index_name = i.index_name
			WHERE i.owner = :1
			  AND NOT EXISTS (
			    SELECT 1 FROM all_constraints c
			    WHERE c.owner = i.owner AND c.index_name = i.index_name AND c.constraint_type IN ('P', 'U')
			  )
			ORDER BY i.table_name, i.index_name, ic.column_position`, owner)
		if err != nil {
			return nil, err
		}
		type idxKey struct{ table, name string }
		idxMap := map[idxKey]*Index{}
		var idxOrder []idxKey
		for xrows.Next() {
			var table, name, uniq string
			var col sql.NullString
			if err := xrows.Scan(&table, &name, &uniq, &col); err != nil {
				xrows.Close()
				return nil, err
			}
			k := idxKey{table, name}
			idx := idxMap[k]
			if idx == nil {
				idx = &Index{Name: name, Unique: uniq == "UNIQUE"}
				idxMap[k] = idx
				idxOrder = append(idxOrder, k)
			}
			if col.Valid {
				idx.Columns = append(idx.Columns, col.String)
			}
		}
		if err := xrows.Err(); err != nil {
			xrows.Close()
			return nil, err
		}
		xrows.Close()
		for _, k := range idxOrder {
			t := tables[key(owner, k.table)]
			if t == nil {
				continue
			}
			idx := idxMap[k]
			cols := make([]string, len(idx.Columns))
			for j, c := range idx.Columns {
				cols[j] = Oracle.QuoteIdent(c)
			}
			def := "CREATE "
			if idx.Unique {
				def += "UNIQUE "
			}
			def += "INDEX " + Oracle.QuoteQualified(owner, idx.Name) + " ON " + Oracle.QuoteQualified(owner, k.table) + " (" + strings.Join(cols, ", ") + ")"
			idx.Definition = def
			t.Indexes = append(t.Indexes, *idx)
		}

		for _, t := range out[i].Tables {
			if !t.IsView {
				t.DDL = buildOracleDDL(t)
			}
		}
	}
	return out, nil
}

// oracleType formats a column type with its length or precision.
func oracleType(name string, length int64, precision, scale sql.NullInt64) string {
	upper := strings.ToUpper(name)
	switch {
	case strings.Contains(upper, "CHAR"):
		if strings.HasPrefix(upper, "N") {
			length /= 2
		}
		if length > 0 {
			return fmt.Sprintf("%s(%d)", name, length)
		}
	case upper == "RAW":
		if length > 0 {
			return fmt.Sprintf("%s(%d)", name, length)
		}
	case upper == "NUMBER" && precision.Valid:
		if scale.Valid && scale.Int64 != 0 {
			return fmt.Sprintf("%s(%d,%d)", name, precision.Int64, scale.Int64)
		}
		return fmt.Sprintf("%s(%d)", name, precision.Int64)
	case strings.HasPrefix(upper, "TIMESTAMP") && scale.Valid && scale.Int64 > 0:
		// TIMESTAMP(6) WITH TIME ZONE keeps its suffix in data_type.
		if i := strings.Index(upper, "("); i < 0 {
			return fmt.Sprintf("%s(%d)%s", "TIMESTAMP", scale.Int64, strings.TrimPrefix(name, "TIMESTAMP"))
		}
	}
	return name
}

// buildOracleDDL builds a CREATE TABLE statement from inspected metadata.
func buildOracleDDL(t *Table) string {
	var b strings.Builder
	fmt.Fprintf(&b, "CREATE TABLE %s (\n", Oracle.QuoteQualified(t.Namespace, t.Name))
	var lines []string
	for _, c := range t.Columns {
		line := "  " + Oracle.QuoteIdent(c.Name) + " " + c.Type
		if c.AutoIncrement {
			line += " GENERATED BY DEFAULT AS IDENTITY"
		} else if c.Default != "" && !c.Generated {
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
			quoted[i] = Oracle.QuoteIdent(k)
		}
		lines = append(lines, "  PRIMARY KEY ("+strings.Join(quoted, ", ")+")")
	}
	b.WriteString(strings.Join(lines, ",\n"))
	b.WriteString("\n);")
	return b.String()
}

// oracleViewDDL builds CREATE OR REPLACE VIEW from all_views.text.
func (s *Session) oracleViewDDL(ctx context.Context, t *Table) (string, error) {
	var text sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT text FROM all_views WHERE owner = :1 AND view_name = :2`, t.Namespace, t.Name).Scan(&text); err != nil {
		return "", err
	}
	if !text.Valid || strings.TrimSpace(text.String) == "" {
		return "", fmt.Errorf("no definition for view %s", t.Name)
	}
	return "CREATE OR REPLACE VIEW " + Oracle.QuoteQualified(t.Namespace, t.Name) + " AS\n" + text.String, nil
}
