package database

import (
	"context"
	"strings"
)

// ForeignKey describes one foreign-key constraint.
type ForeignKey struct {
	Name       string   `json:"name,omitempty"`
	Columns    []string `json:"columns"`
	RefSchema  string   `json:"refSchema,omitempty"`
	RefTable   string   `json:"refTable"`
	RefColumns []string `json:"refColumns"`
	OnUpdate   string   `json:"onUpdate,omitempty"`
	OnDelete   string   `json:"onDelete,omitempty"`
}

// CheckConstraint describes a CHECK constraint.
type CheckConstraint struct {
	Name       string `json:"name"`
	Expression string `json:"expression"`
}

func (s *Session) attachConstraints(ctx context.Context, nss []Namespace) {
	for ni := range nss {
		ns := &nss[ni]
		s.attachPrimaryKeyName(ctx, ns)
		switch s.kind {
		case SQLite, LibSQL:
			for _, t := range ns.Tables {
				t.ForeignKeys = s.sqliteForeignKeys(ctx, t.Name)
				t.Checks = extractSQLiteChecks(t.DDL)
			}
		case MySQL, MariaDB, TiDB, OceanBase, SingleStore, StarRocks, Doris:
			s.mysqlConstraints(ctx, ns)
		case Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum:
			s.postgresConstraints(ctx, ns)
		case SQLServer:
			s.sqlServerConstraints(ctx, ns)
		case Oracle:
			s.oracleConstraints(ctx, ns)
		}
	}
}

func (s *Session) sqliteForeignKeys(ctx context.Context, table string) []ForeignKey {
	rows, err := s.db.QueryContext(ctx, "PRAGMA foreign_key_list("+s.kind.QuoteIdent(table)+")")
	if err != nil {
		return nil
	}
	defer rows.Close()
	type fk struct {
		id              int
		seq             int
		table, from     string
		to              string
		upd, del, match string
	}
	var list []fk
	for rows.Next() {
		var v fk
		var to *string
		if err := rows.Scan(&v.id, &v.seq, &v.table, &v.from, &to, &v.upd, &v.del, &v.match); err != nil {
			continue
		}
		if to != nil {
			v.to = *to
		}
		list = append(list, v)
	}
	var out []ForeignKey
	var cur *ForeignKey
	lastID := -2
	for _, v := range list {
		if v.id != lastID {
			out = append(out, ForeignKey{RefSchema: "main", RefTable: v.table, OnUpdate: v.upd, OnDelete: v.del})
			cur = &out[len(out)-1]
			lastID = v.id
		}
		cur.Columns = append(cur.Columns, v.from)
		cur.RefColumns = append(cur.RefColumns, v.to)
	}
	return out
}

// extractSQLiteChecks reads CHECK(expression) clauses from the original DDL.
func extractSQLiteChecks(ddl string) []CheckConstraint {
	var out []CheckConstraint
	upper := strings.ToUpper(ddl)
	for off := 0; off < len(ddl); {
		i := strings.Index(upper[off:], "CHECK")
		if i < 0 {
			break
		}
		i += off
		before := i == 0 || !constraintWordPart(ddl[i-1])
		after := i+5 >= len(ddl) || !constraintWordPart(ddl[i+5])
		j := i + 5
		for j < len(ddl) && (ddl[j] == ' ' || ddl[j] == '\t' || ddl[j] == '\n' || ddl[j] == '\r') {
			j++
		}
		if before && after && j < len(ddl) && ddl[j] == '(' {
			expr, end := balancedSQL(ddl, j)
			if end > j {
				out = append(out, CheckConstraint{Name: "CHECK", Expression: expr})
				off = end
				continue
			}
		}
		off = i + 5
	}
	return out
}

func balancedSQL(s string, open int) (string, int) {
	depth := 0
	var quote byte
	for i := open; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote {
				if i+1 < len(s) && s[i+1] == quote {
					i++
				} else {
					quote = 0
				}
			}
			continue
		}
		switch c {
		case '\'', '"', '`':
			quote = c
		case '[':
			quote = ']'
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return strings.TrimSpace(s[open+1 : i]), i + 1
			}
		}
	}
	return "", open
}

func (s *Session) mysqlConstraints(ctx context.Context, ns *Namespace) {
	byTable := map[string]*Table{}
	for _, t := range ns.Tables {
		byTable[t.Name] = t
	}
	q := `SELECT kcu.table_name, kcu.constraint_name, kcu.column_name, kcu.referenced_table_schema,
		kcu.referenced_table_name, kcu.referenced_column_name, rc.update_rule, rc.delete_rule
		FROM information_schema.key_column_usage kcu
		JOIN information_schema.referential_constraints rc
		  ON rc.constraint_schema=kcu.constraint_schema AND rc.constraint_name=kcu.constraint_name
		WHERE kcu.table_schema=? AND kcu.referenced_table_name IS NOT NULL
		ORDER BY kcu.table_name, kcu.constraint_name, kcu.ordinal_position`
	rows, err := s.db.QueryContext(ctx, q, ns.Name)
	if err == nil {
		for rows.Next() {
			var table, name, col, refSchema, refTable, refCol, upd, del string
			if rows.Scan(&table, &name, &col, &refSchema, &refTable, &refCol, &upd, &del) != nil {
				continue
			}
			t := byTable[table]
			if t == nil {
				continue
			}
			idx := -1
			for i := range t.ForeignKeys {
				if t.ForeignKeys[i].Name == name {
					idx = i
				}
			}
			if idx < 0 {
				t.ForeignKeys = append(t.ForeignKeys, ForeignKey{Name: name, RefSchema: refSchema, RefTable: refTable, OnUpdate: upd, OnDelete: del})
				idx = len(t.ForeignKeys) - 1
			}
			t.ForeignKeys[idx].Columns = append(t.ForeignKeys[idx].Columns, col)
			t.ForeignKeys[idx].RefColumns = append(t.ForeignKeys[idx].RefColumns, refCol)
		}
		rows.Close()
	}
	cq := `SELECT tc.table_name, cc.constraint_name, cc.check_clause
		FROM information_schema.table_constraints tc
		JOIN information_schema.check_constraints cc
		  ON cc.constraint_schema=tc.constraint_schema AND cc.constraint_name=tc.constraint_name
		WHERE tc.table_schema=? AND tc.constraint_type='CHECK'`
	crows, err := s.db.QueryContext(ctx, cq, ns.Name)
	if err == nil {
		for crows.Next() {
			var table, name, expr string
			if crows.Scan(&table, &name, &expr) == nil && byTable[table] != nil {
				byTable[table].Checks = append(byTable[table].Checks, CheckConstraint{Name: name, Expression: expr})
			}
		}
		crows.Close()
	}
}

func (s *Session) postgresConstraints(ctx context.Context, ns *Namespace) {
	byTable := map[string]*Table{}
	for _, t := range ns.Tables {
		byTable[t.Name] = t
	}
	q := `SELECT conname, conrelid::regclass::text, contype::text, pg_get_constraintdef(oid), confrelid::regclass::text
		FROM pg_constraint c JOIN pg_class r ON r.oid=c.conrelid JOIN pg_namespace n ON n.oid=r.relnamespace
		WHERE n.nspname=$1 AND contype IN ('f','c') ORDER BY conname`
	rows, err := s.db.QueryContext(ctx, q, ns.Name)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var name, table, kind, def, refTable string
		if rows.Scan(&name, &table, &kind, &def, &refTable) != nil {
			continue
		}
		if i := strings.LastIndex(table, "."); i >= 0 {
			table = strings.Trim(table[i+1:], `"`)
		}
		t := byTable[table]
		if t == nil {
			continue
		}
		switch kind {
		case "c":
			expr := strings.TrimPrefix(def, "CHECK ")
			expr = strings.TrimPrefix(expr, "(")
			expr = strings.TrimSuffix(expr, ")")
			t.Checks = append(t.Checks, CheckConstraint{Name: name, Expression: expr})
		case "f":
			fk := ForeignKey{Name: name, RefTable: strings.Trim(refTable, `"`)}
			inside := def
			if a := strings.Index(inside, "("); a >= 0 {
				if b := strings.Index(inside[a+1:], ")"); b >= 0 {
					for _, c := range strings.Split(inside[a+1:a+1+b], ",") {
						fk.Columns = append(fk.Columns, strings.Trim(strings.TrimSpace(c), `"`))
					}
				}
			}
			if i := strings.Index(def, "REFERENCES "); i >= 0 {
				rest := def[i+len("REFERENCES "):]
				if b := strings.Index(rest, "("); b >= 0 {
					if e := strings.Index(rest[b+1:], ")"); e >= 0 {
						for _, c := range strings.Split(rest[b+1:b+1+e], ",") {
							fk.RefColumns = append(fk.RefColumns, strings.Trim(strings.TrimSpace(c), `"`))
						}
					}
				}
			}
			if i := strings.Index(def, "ON UPDATE "); i >= 0 {
				fk.OnUpdate = strings.Fields(def[i+len("ON UPDATE "):])[0]
			}
			if i := strings.Index(def, "ON DELETE "); i >= 0 {
				fk.OnDelete = strings.Fields(def[i+len("ON DELETE "):])[0]
			}
			t.ForeignKeys = append(t.ForeignKeys, fk)
		}
	}
}

func (s *Session) sqlServerConstraints(ctx context.Context, ns *Namespace) {
	byTable := map[string]*Table{}
	for _, t := range ns.Tables {
		byTable[t.Name] = t
	}
	q := `SELECT fk.name, pt.name, pc.name, rs.name, rt.name, rc.name, fk.update_referential_action_desc, fk.delete_referential_action_desc
		FROM sys.foreign_keys fk
		JOIN sys.foreign_key_columns fkc ON fkc.constraint_object_id=fk.object_id
		JOIN sys.tables pt ON pt.object_id=fk.parent_object_id
		JOIN sys.schemas ps ON ps.schema_id=pt.schema_id
		JOIN sys.columns pc ON pc.object_id=fkc.parent_object_id AND pc.column_id=fkc.parent_column_id
		JOIN sys.columns cc ON cc.object_id=fkc.referenced_object_id AND cc.column_id=fkc.referenced_column_id
		JOIN sys.tables rt ON rt.object_id=fk.referenced_object_id
		JOIN sys.schemas rs ON rs.schema_id=rt.schema_id
		WHERE ps.name=@p1 ORDER BY fk.name, fkc.constraint_column_id`
	rows, err := s.db.QueryContext(ctx, q, ns.Name)
	if err == nil {
		for rows.Next() {
			var name, table, col, refSchema, refTable, refCol, upd, del string
			if rows.Scan(&name, &table, &col, &refSchema, &refTable, &refCol, &upd, &del) != nil {
				continue
			}
			t := byTable[table]
			if t == nil {
				continue
			}
			idx := -1
			for i := range t.ForeignKeys {
				if t.ForeignKeys[i].Name == name {
					idx = i
				}
			}
			if idx < 0 {
				t.ForeignKeys = append(t.ForeignKeys, ForeignKey{Name: name, RefSchema: refSchema, RefTable: refTable, OnUpdate: upd, OnDelete: del})
				idx = len(t.ForeignKeys) - 1
			}
			t.ForeignKeys[idx].Columns = append(t.ForeignKeys[idx].Columns, col)
			t.ForeignKeys[idx].RefColumns = append(t.ForeignKeys[idx].RefColumns, refCol)
		}
		rows.Close()
	}
	_ = lastSQLServerConstraints(ctx, s, ns, byTable)
}
func lastSQLServerConstraints(ctx context.Context, s *Session, ns *Namespace, byTable map[string]*Table) error {
	rows, err := s.db.QueryContext(ctx, `SELECT t.name, c.name, cc.definition FROM sys.check_constraints cc
		JOIN sys.tables t ON t.object_id=cc.parent_object_id JOIN sys.schemas s ON s.schema_id=t.schema_id
		WHERE s.name=@p1`, ns.Name)
	if err == nil {
		for rows.Next() {
			var table, name, expr string
			if rows.Scan(&table, &name, &expr) == nil && byTable[table] != nil {
				byTable[table].Checks = append(byTable[table].Checks, CheckConstraint{Name: name, Expression: expr})
			}
		}
		rows.Close()
	}
	return nil
}

func (s *Session) oracleConstraints(ctx context.Context, ns *Namespace) {
	byTable := map[string]*Table{}
	for _, t := range ns.Tables {
		byTable[t.Name] = t
	}
	rows, err := s.db.QueryContext(ctx, `SELECT table_name, constraint_name, constraint_type, search_condition_vc
		FROM all_constraints WHERE owner=:1 AND constraint_type IN ('R','C')`, ns.Name)
	if err != nil {
		return
	}
	for rows.Next() {
		var table, name, typ, expr string
		var search *string
		if rows.Scan(&table, &name, &typ, &search) != nil {
			continue
		}
		if search != nil {
			expr = *search
		}
		if t := byTable[table]; t != nil && strings.TrimSpace(typ) == "C" {
			t.Checks = append(t.Checks, CheckConstraint{Name: name, Expression: expr})
		}
	}
	rows.Close()
	frows, err := s.db.QueryContext(ctx, `SELECT c.table_name, c.constraint_name, cc.column_name, r.table_name, rc.column_name, c.delete_rule
		FROM all_constraints c JOIN all_constraints r ON r.owner=c.r_owner AND r.constraint_name=c.r_constraint_name
		JOIN all_cons_columns cc ON cc.owner=c.owner AND cc.constraint_name=c.constraint_name
		JOIN all_cons_columns rc ON rc.owner=r.owner AND rc.constraint_name=r.constraint_name AND rc.position=cc.position
		WHERE c.owner=:1 AND c.constraint_type='R' ORDER BY c.constraint_name, cc.position`, ns.Name)
	if err == nil {
		for frows.Next() {
			var table, name, col, refTable, refCol, del string
			if frows.Scan(&table, &name, &col, &refTable, &refCol, &del) != nil {
				continue
			}
			t := byTable[table]
			if t == nil {
				continue
			}
			idx := -1
			for i := range t.ForeignKeys {
				if t.ForeignKeys[i].Name == name {
					idx = i
				}
			}
			if idx < 0 {
				t.ForeignKeys = append(t.ForeignKeys, ForeignKey{Name: name, RefSchema: ns.Name, RefTable: refTable, OnDelete: del})
				idx = len(t.ForeignKeys) - 1
			}
			t.ForeignKeys[idx].Columns = append(t.ForeignKeys[idx].Columns, col)
			t.ForeignKeys[idx].RefColumns = append(t.ForeignKeys[idx].RefColumns, refCol)
		}
		frows.Close()
	}
}

func constraintWordPart(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func (s *Session) attachPrimaryKeyName(ctx context.Context, ns *Namespace) {
	byTable := map[string]*Table{}
	for _, t := range ns.Tables {
		byTable[t.Name] = t
	}
	var q string
	var args []any
	switch s.kind {
	case Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum:
		q = `SELECT c.relname, con.conname FROM pg_constraint con JOIN pg_class c ON c.oid=con.conrelid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=$1 AND con.contype='p'`
		args = []any{ns.Name}
	case SQLServer:
		q = `SELECT t.name, kc.name FROM sys.key_constraints kc JOIN sys.tables t ON t.object_id=kc.parent_object_id JOIN sys.schemas s ON s.schema_id=t.schema_id WHERE kc.type='PK' AND s.name=@p1`
		args = []any{ns.Name}
	case Oracle:
		q = `SELECT table_name, constraint_name FROM all_constraints WHERE owner=:1 AND constraint_type='P'`
		args = []any{ns.Name}
	default:
		return
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var table, name string
		if rows.Scan(&table, &name) == nil {
			if t := byTable[table]; t != nil {
				t.PrimaryKeyName = name
			}
		}
	}
}
