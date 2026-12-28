package database

import (
	"fmt"
	"strings"
)

// SchemaDiffItem is one structural difference between a desired source table
// and a destination table, with SQL that migrates the destination.
type SchemaDiffItem struct {
	Kind        string `json:"kind"`
	Object      string `json:"object"`
	Detail      string `json:"detail"`
	SQL         string `json:"sql,omitempty"`
	Destructive bool   `json:"destructive,omitempty"`
}

type diffNormalizedIndex struct {
	unique bool
	cols   string
}

func normalizeType(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(s)), " "))
}

func normalizeExpr(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(s)), " "))
}

func sameStringSlice(a, b []string, fold bool) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if fold {
			x, y = strings.ToLower(x), strings.ToLower(y)
		}
		if x != y {
			return false
		}
	}
	return true
}

func columnDefFrom(c Column, sameKind bool) ColumnDef {
	d := ColumnDef{Name: c.Name, Type: c.Type, NotNull: !c.Nullable, Primary: c.PrimaryKey, Comment: c.Comment}
	if sameKind {
		d.AutoIncrement = c.AutoIncrement
		if c.HasDefault {
			d.Default = c.Default
		}
	}
	return d
}

func fkSignature(k ForeignKey) string {
	return strings.ToLower(strings.Join(k.Columns, ",") + ">" + k.RefSchema + "." + k.RefTable + "(" + strings.Join(k.RefColumns, ",") + ")|" + k.OnUpdate + "|" + k.OnDelete)
}

func indexSignature(idx Index) string {
	return fmt.Sprintf("%t:%s", idx.Unique, strings.ToLower(strings.Join(idx.Columns, ",")))
}

// DiffTable compares source (desired) with target (current). target may be nil
// when the destination table does not exist yet. It returns per-item details
// plus migration SQL for the destination engine.
func DiffTable(sourceKind Kind, source *Table, targetKind Kind, targetNS, targetTable string, target *Table) []SchemaDiffItem {
	var items []SchemaDiffItem
	add := func(kind, object, detail, sql string, destructive bool) {
		items = append(items, SchemaDiffItem{Kind: kind, Object: object, Detail: detail, SQL: sql, Destructive: destructive})
	}
	sameKind := sourceKind == targetKind
	if source == nil {
		add("error", "table", "source table is missing", "", false)
		return items
	}
	if target == nil {
		defs := make([]ColumnDef, 0, len(source.Columns))
		for _, c := range source.Columns {
			defs = append(defs, columnDefFrom(c, sameKind))
		}
		if sql, err := CreateTableSQL(targetKind, targetNS, targetTable, defs); err == nil {
			add("create_table", "table", fmt.Sprintf("create table with %d columns", len(defs)), sql, false)
		} else {
			add("manual", "table", "create table: "+err.Error(), "", false)
		}
		for _, idx := range source.Indexes {
			if idx.Primary {
				continue
			}
			sql, err := CreateIndexSQL(targetKind, targetNS, targetTable, "", idx.Columns, idx.Unique)
			if err != nil {
				add("manual", "index "+idx.Name, err.Error(), "", false)
			} else {
				add("add_index", "index "+idx.Name, "("+strings.Join(idx.Columns, ", ")+")", sql, false)
			}
		}
		for _, fk := range source.ForeignKeys {
			sql, err := AddForeignKeySQL(targetKind, targetNS, targetTable, fk.Name, fk.Columns, fk.RefColumns, fk.RefTable, fk.OnUpdate, fk.OnDelete)
			if err != nil {
				add("manual", "foreign key "+fk.Name, err.Error(), "", false)
			} else {
				add("add_fk", "foreign key "+fk.Name, "("+strings.Join(fk.Columns, ", ")+") -> "+fk.RefTable, sql, false)
			}
		}
		for _, ck := range source.Checks {
			sql, err := AddCheckSQL(targetKind, targetNS, targetTable, "", ck.Expression)
			if err != nil {
				add("manual", "check", err.Error(), "", false)
			} else {
				add("add_check", "check "+ck.Name, ck.Expression, sql, false)
			}
		}
		if source.PrimaryKeyName != "" && len(source.PrimaryKey) > 0 && targetKind != SQLite {
			// CreateTableSQL already creates the primary key; nothing else to do.
		}
		return items
	}
	if !strings.EqualFold(source.Name, target.Name) {
		// Object names are intentionally allowed to differ between connections.
	}
	// Columns
	targetCols := map[string]Column{}
	for _, c := range target.Columns {
		targetCols[strings.ToLower(c.Name)] = c
	}
	sourceCols := map[string]bool{}
	for _, sc := range source.Columns {
		key := strings.ToLower(sc.Name)
		sourceCols[key] = true
		tc, ok := targetCols[key]
		if !ok {
			sql, err := AddColumnSQL(targetKind, targetNS, target.Name, columnDefFrom(sc, sameKind))
			if err != nil {
				add("manual", "column "+sc.Name, err.Error(), "", false)
			} else {
				add("add_column", "column "+sc.Name, sc.Type, sql, false)
			}
			continue
		}
		diff := ""
		if normalizeType(sc.Type) != normalizeType(tc.Type) {
			diff = fmt.Sprintf("type %s → %s", tc.Type, sc.Type)
		}
		if sc.Nullable != tc.Nullable {
			if diff != "" {
				diff += "; "
			}
			diff += fmt.Sprintf("nullable %v → %v", tc.Nullable, sc.Nullable)
		}
		if (sc.HasDefault != tc.HasDefault) || (sc.HasDefault && strings.TrimSpace(sc.Default) != strings.TrimSpace(tc.Default)) {
			if diff != "" {
				diff += "; "
			}
			diff += fmt.Sprintf("default %q → %q", tc.Default, sc.Default)
		}
		if tc.Comment != sc.Comment && (targetKind == Postgres || targetKind == CockroachDB || targetKind == Redshift || targetKind == YugabyteDB || targetKind == TimescaleDB || targetKind == Greenplum || targetKind == MySQL || targetKind == MariaDB || targetKind == TiDB || targetKind == OceanBase || targetKind == SingleStore || targetKind == Oracle) {
			if diff != "" {
				diff += "; "
			}
			diff += fmt.Sprintf("comment %q → %q", tc.Comment, sc.Comment)
		}
		if diff != "" {
			sqls, err := AlterColumnSQL(targetKind, targetNS, target.Name, sc.Name, columnDefFrom(sc, sameKind))
			if err != nil {
				add("manual", "column "+sc.Name, diff+" · "+err.Error(), "", false)
			} else {
				add("alter_column", "column "+sc.Name, diff, strings.Join(sqls, ";\n"), false)
			}
		}
	}
	for _, tc := range target.Columns {
		if sourceCols[strings.ToLower(tc.Name)] {
			continue
		}
		sql, err := DropColumnSQL(targetKind, targetNS, target.Name, tc.Name)
		if err != nil {
			add("manual", "column "+tc.Name, err.Error(), "", true)
		} else {
			add("drop_column", "column "+tc.Name, "remove column from destination", sql, true)
		}
	}
	// Primary key
	if !sameStringSlice(source.PrimaryKey, target.PrimaryKey, true) {
		if len(target.PrimaryKey) > 0 {
			if sql, err := DropPrimaryKeySQL(targetKind, targetNS, target.Name, target.PrimaryKeyName); err != nil {
				add("manual", "primary key", err.Error(), "", true)
			} else {
				add("drop_primary_key", "primary key", strings.Join(target.PrimaryKey, ", "), sql, true)
			}
		}
		if len(source.PrimaryKey) > 0 {
			if sql, err := AddPrimaryKeySQL(targetKind, targetNS, target.Name, "", source.PrimaryKey); err != nil {
				add("manual", "primary key", err.Error(), "", false)
			} else {
				add("add_primary_key", "primary key", strings.Join(source.PrimaryKey, ", "), sql, false)
			}
		}
	}
	// Indexes
	targetIdx := map[string]Index{}
	for _, idx := range target.Indexes {
		if idx.Primary {
			continue
		}
		targetIdx[indexSignature(idx)] = idx
	}
	sourceIdx := map[string]Index{}
	for _, idx := range source.Indexes {
		if idx.Primary {
			continue
		}
		sourceIdx[indexSignature(idx)] = idx
	}
	for sig, idx := range sourceIdx {
		if _, ok := targetIdx[sig]; ok {
			continue
		}
		name := idx.Name
		if name == "" || strings.HasPrefix(strings.ToLower(name), "sqlite_autoindex_") {
			name = AutoIndexName(target.Name, idx.Columns)
		}
		sql, err := CreateIndexSQL(targetKind, targetNS, target.Name, name, idx.Columns, idx.Unique)
		if err != nil {
			add("manual", "index "+name, err.Error(), "", false)
		} else {
			add("add_index", "index "+name, strings.Join(idx.Columns, ", "), sql, false)
		}
	}
	for sig, idx := range targetIdx {
		if _, ok := sourceIdx[sig]; ok {
			continue
		}
		if strings.HasPrefix(strings.ToLower(idx.Name), "sqlite_autoindex_") {
			continue
		}
		sql, err := DropIndexSQL(targetKind, targetNS, target.Name, idx.Name)
		if err != nil {
			add("manual", "index "+idx.Name, err.Error(), "", true)
		} else {
			add("drop_index", "index "+idx.Name, "remove index from destination", sql, true)
		}
	}
	// Foreign keys
	targetFK := map[string]ForeignKey{}
	for _, fk := range target.ForeignKeys {
		targetFK[fkSignature(fk)] = fk
	}
	sourceFK := map[string]ForeignKey{}
	for _, fk := range source.ForeignKeys {
		sourceFK[fkSignature(fk)] = fk
	}
	for sig, fk := range sourceFK {
		if _, ok := targetFK[sig]; ok {
			continue
		}
		name := fk.Name
		sql, err := AddForeignKeySQL(targetKind, targetNS, target.Name, name, fk.Columns, fk.RefColumns, fk.RefTable, fk.OnUpdate, fk.OnDelete)
		if err != nil {
			add("manual", "foreign key "+name, err.Error(), "", false)
		} else {
			add("add_fk", "foreign key "+name, "("+strings.Join(fk.Columns, ", ")+") -> "+fk.RefTable, sql, false)
		}
	}
	for sig, fk := range targetFK {
		if _, ok := sourceFK[sig]; ok {
			continue
		}
		sql, err := DropConstraintSQL(targetKind, targetNS, target.Name, fk.Name)
		if err != nil {
			add("manual", "foreign key "+fk.Name, err.Error(), "", true)
		} else {
			add("drop_fk", "foreign key "+fk.Name, "remove foreign key from destination", sql, true)
		}
	}
	// CHECK constraints
	targetCheck := map[string]CheckConstraint{}
	for _, ck := range target.Checks {
		targetCheck[normalizeExpr(ck.Expression)] = ck
	}
	sourceCheck := map[string]CheckConstraint{}
	for _, ck := range source.Checks {
		sourceCheck[normalizeExpr(ck.Expression)] = ck
	}
	for sig, ck := range sourceCheck {
		if _, ok := targetCheck[sig]; ok {
			continue
		}
		sql, err := AddCheckSQL(targetKind, targetNS, target.Name, ck.Name, ck.Expression)
		if err != nil {
			add("manual", "check "+ck.Name, err.Error(), "", false)
		} else {
			add("add_check", "check "+ck.Name, ck.Expression, sql, false)
		}
	}
	for sig, ck := range targetCheck {
		if _, ok := sourceCheck[sig]; ok {
			continue
		}
		sql, err := DropConstraintSQL(targetKind, targetNS, target.Name, ck.Name)
		if err != nil {
			add("manual", "check "+ck.Name, err.Error(), "", true)
		} else {
			add("drop_check", "check "+ck.Name, "remove check from destination", sql, true)
		}
	}
	return items
}

// DiffNamespace compares two schemas and aggregates table/view differences.
// Missing destination tables are created with their indexes and supported
// constraints; extra destination tables are flagged as destructive drops.
func DiffNamespace(sourceKind Kind, sourceTables []*Table, targetKind Kind, targetNS string, targetTables []*Table) []SchemaDiffItem {
	var items []SchemaDiffItem
	src := map[string]*Table{}
	dst := map[string]*Table{}
	var order []string
	for _, t := range sourceTables {
		if t == nil {
			continue
		}
		k := strings.ToLower(t.Name)
		src[k] = t
		order = append(order, k)
	}
	for _, t := range targetTables {
		if t != nil {
			dst[strings.ToLower(t.Name)] = t
		}
	}
	sameKind := sourceKind == targetKind
	for _, k := range order {
		st := src[k]
		tt := dst[k]
		if tt == nil {
			if st.IsView {
				ddl := strings.TrimSpace(st.DDL)
				if sameKind && ddl != "" {
					items = append(items, SchemaDiffItem{Kind: "create_view", Object: "view " + st.Name, Detail: "create view", SQL: ddl})
				} else {
					items = append(items, SchemaDiffItem{Kind: "manual", Object: "view " + st.Name, Detail: "create view manually (definition unavailable)"})
				}
				continue
			}
			sub := DiffTable(sourceKind, st, targetKind, targetNS, st.Name, nil)
			for _, it := range sub {
				it.Object = st.Name + "." + it.Object
				items = append(items, it)
			}
			continue
		}
		if st.IsView != tt.IsView {
			if tt.IsView {
				if sql, err := DropTableSQL(targetKind, targetNS, tt.Name, true); err == nil {
					items = append(items, SchemaDiffItem{Kind: "drop_view", Object: "view " + tt.Name, Detail: "destination is a view; source is a table", SQL: sql, Destructive: true})
				}
			} else {
				if sql, err := DropTableSQL(targetKind, targetNS, tt.Name, false); err == nil {
					items = append(items, SchemaDiffItem{Kind: "drop_table", Object: "table " + tt.Name, Detail: "destination is a table; source is a view", SQL: sql, Destructive: true})
				}
			}
			continue
		}
		if st.IsView {
			if normalizeExpr(st.DDL) != normalizeExpr(tt.DDL) {
				items = append(items, SchemaDiffItem{Kind: "manual", Object: "view " + st.Name, Detail: "view definition differs; edit the view definition manually"})
			}
			continue
		}
		sub := DiffTable(sourceKind, st, targetKind, targetNS, tt.Name, tt)
		for _, it := range sub {
			it.Object = st.Name + "." + it.Object
			items = append(items, it)
		}
	}
	for k, tt := range dst {
		if _, ok := src[k]; ok {
			continue
		}
		if tt.IsView {
			if sql, err := DropTableSQL(targetKind, targetNS, tt.Name, true); err == nil {
				items = append(items, SchemaDiffItem{Kind: "drop_view", Object: "view " + tt.Name, Detail: "view exists only in destination", SQL: sql, Destructive: true})
			} else {
				items = append(items, SchemaDiffItem{Kind: "manual", Object: "view " + tt.Name, Detail: err.Error()})
			}
		} else {
			if sql, err := DropTableSQL(targetKind, targetNS, tt.Name, false); err == nil {
				items = append(items, SchemaDiffItem{Kind: "drop_table", Object: "table " + tt.Name, Detail: "table exists only in destination", SQL: sql, Destructive: true})
			} else {
				items = append(items, SchemaDiffItem{Kind: "manual", Object: "table " + tt.Name, Detail: err.Error()})
			}
		}
	}
	return items
}
