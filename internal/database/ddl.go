package database

import (
	"errors"
	"fmt"
	"strings"
)

// tableDDLKinds are engines whose tables can be managed by the DDL helpers.
func tableDDLSupported(kind Kind) bool {
	switch kind {
	case SQLite, MySQL, MariaDB, TiDB, OceanBase, SingleStore, Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum, SQLServer, Oracle, ClickHouse:
		return true
	}
	return false
}

func requireDDLName(kind Kind, what, value string) (string, error) {
	if !tableDDLSupported(kind) {
		return "", fmt.Errorf("%s does not support table DDL", kind.Label())
	}
	v := strings.TrimSpace(value)
	if v == "" {
		return "", fmt.Errorf("%s name is required", what)
	}
	return v, nil
}

// RenameTableSQL returns the statement(s) that rename a table or view.
func RenameTableSQL(kind Kind, ns, oldName, newName string) ([]string, error) {
	oldName, err := requireDDLName(kind, "table", oldName)
	if err != nil {
		return nil, err
	}
	newName, err = requireDDLName(kind, "new table", newName)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(oldName, newName) {
		return nil, errors.New("the new name is the same as the current name")
	}
	from := kind.QuoteQualified(ns, oldName)
	to := kind.QuoteQualified(ns, newName)
	switch kind {
	case SQLite, Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum, Oracle, ClickHouse:
		return []string{"ALTER TABLE " + from + " RENAME TO " + kind.QuoteIdent(newName)}, nil
	case MySQL, MariaDB, TiDB, OceanBase, SingleStore:
		return []string{"RENAME TABLE " + from + " TO " + to}, nil
	case SQLServer:
		obj := oldName
		if ns != "" {
			obj = ns + "." + oldName
		}
		return []string{"EXEC sp_rename N'" + strings.ReplaceAll(obj, "'", "''") + "', N'" + strings.ReplaceAll(newName, "'", "''") + "'"}, nil
	}
	return nil, fmt.Errorf("%s does not support renaming tables", kind.Label())
}

// TruncateTableSQL returns a statement that deletes every row of a table.
// SQLite has no TRUNCATE, so it uses an unqualified DELETE.
func TruncateTableSQL(kind Kind, ns, table string) (string, error) {
	table, err := requireDDLName(kind, "table", table)
	if err != nil {
		return "", err
	}
	q := kind.QuoteQualified(ns, table)
	if kind == SQLite {
		return "DELETE FROM " + q, nil
	}
	return "TRUNCATE TABLE " + q, nil
}

// DropTableSQL returns DROP TABLE (or DROP VIEW when isView is true).
func DropTableSQL(kind Kind, ns, table string, isView bool) (string, error) {
	table, err := requireDDLName(kind, "table", table)
	if err != nil {
		return "", err
	}
	verb := "DROP TABLE "
	if isView {
		verb = "DROP VIEW "
	}
	return verb + kind.QuoteQualified(ns, table), nil
}

// AddColumnSQL returns ALTER TABLE ... ADD COLUMN for a new column. Type is
// required; Default is a raw SQL expression. ClickHouse columns are non-null
// by default, so NotNull is ignored there.
func AddColumnSQL(kind Kind, ns, table string, col ColumnDef) (string, error) {
	table, err := requireDDLName(kind, "table", table)
	if err != nil {
		return "", err
	}
	col.Name = strings.TrimSpace(col.Name)
	col.Type = strings.TrimSpace(col.Type)
	col.Default = strings.TrimSpace(col.Default)
	if col.Name == "" {
		return "", errors.New("column name is required")
	}
	if col.Type == "" {
		return "", errors.New("column type is required")
	}
	q := kind.QuoteQualified(ns, table)
	name := kind.QuoteIdent(col.Name)
	clauses := ""
	if col.NotNull && kind != ClickHouse {
		clauses += " NOT NULL"
	}
	if col.Default != "" {
		clauses += " DEFAULT " + col.Default
	}
	switch kind {
	case SQLite, Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum:
		return "ALTER TABLE " + q + " ADD COLUMN " + name + " " + col.Type + clauses, nil
	case MySQL, MariaDB, TiDB, OceanBase, SingleStore:
		return "ALTER TABLE " + q + " ADD COLUMN " + name + " " + col.Type + clauses, nil
	case SQLServer:
		return "ALTER TABLE " + q + " ADD " + name + " " + col.Type + clauses, nil
	case Oracle:
		return "ALTER TABLE " + q + " ADD (" + name + " " + col.Type + clauses + ")", nil
	case ClickHouse:
		return "ALTER TABLE " + q + " ADD COLUMN " + name + " " + col.Type + clauses, nil
	}
	return "", fmt.Errorf("%s does not support adding columns", kind.Label())
}

// DropColumnSQL returns ALTER TABLE ... DROP COLUMN.
func DropColumnSQL(kind Kind, ns, table, column string) (string, error) {
	table, err := requireDDLName(kind, "table", table)
	if err != nil {
		return "", err
	}
	column, err = requireDDLName(kind, "column", column)
	if err != nil {
		return "", err
	}
	return "ALTER TABLE " + kind.QuoteQualified(ns, table) + " DROP COLUMN " + kind.QuoteIdent(column), nil
}

// RenameColumnSQL returns the statement that renames a column.
func RenameColumnSQL(kind Kind, ns, table, oldName, newName string) (string, error) {
	table, err := requireDDLName(kind, "table", table)
	if err != nil {
		return "", err
	}
	oldName, err = requireDDLName(kind, "column", oldName)
	if err != nil {
		return "", err
	}
	newName, err = requireDDLName(kind, "new column", newName)
	if err != nil {
		return "", err
	}
	if strings.EqualFold(oldName, newName) {
		return "", errors.New("the new name is the same as the current name")
	}
	q := kind.QuoteQualified(ns, table)
	if kind == SQLServer {
		obj := table + "." + oldName
		if ns != "" {
			obj = ns + "." + obj
		}
		return "EXEC sp_rename N'" + strings.ReplaceAll(obj, "'", "''") + "', N'" + strings.ReplaceAll(newName, "'", "''") + "', N'COLUMN'", nil
	}
	if kind == TiDB {
		return "", errors.New("TiDB does not support renaming columns")
	}
	return "ALTER TABLE " + q + " RENAME COLUMN " + kind.QuoteIdent(oldName) + " TO " + kind.QuoteIdent(newName), nil
}

// CreateIndexSQL returns CREATE [UNIQUE] INDEX for a list of plain columns.
// When name is empty a deterministic name is generated from the table and
// column names.
func CreateIndexSQL(kind Kind, ns, table, name string, columns []string, unique bool) (string, error) {
	table, err := requireDDLName(kind, "table", table)
	if err != nil {
		return "", err
	}
	if kind == ClickHouse {
		return "", errors.New("ClickHouse data-skipping indexes are not managed from this dialog")
	}
	if kind == Redshift {
		return "", errors.New("Amazon Redshift does not use secondary indexes")
	}
	var cols []string
	for _, c := range columns {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		cols = append(cols, c)
	}
	if len(cols) == 0 {
		return "", errors.New("choose at least one column for the index")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = AutoIndexName(table, cols)
	}
	quotedCols := make([]string, len(cols))
	for i, c := range cols {
		quotedCols[i] = kind.QuoteIdent(c)
	}
	idxName := kind.QuoteIdent(name)
	if kind == Oracle && ns != "" {
		idxName = kind.QuoteQualified(ns, name)
	}
	verb := "CREATE INDEX "
	if unique {
		verb = "CREATE UNIQUE INDEX "
	}
	return verb + idxName + " ON " + kind.QuoteQualified(ns, table) + " (" + strings.Join(quotedCols, ", ") + ")", nil
}

// AutoIndexName returns the deterministic name CreateIndexSQL uses when no
// index name is given.
func AutoIndexName(table string, columns []string) string {
	parts := []string{"idx", sanitizeIndexPart(table)}
	for _, c := range columns {
		if c = strings.TrimSpace(c); c != "" {
			parts = append(parts, sanitizeIndexPart(c))
		}
	}
	return strings.Join(parts, "_")
}

func sanitizeIndexPart(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		return "col"
	}
	if len(out) > 20 {
		out = out[:20]
	}
	return out
}

// DropIndexSQL returns the statement that drops an index by name.
func DropIndexSQL(kind Kind, ns, table, index string) (string, error) {
	table, err := requireDDLName(kind, "table", table)
	if err != nil {
		return "", err
	}
	index, err = requireDDLName(kind, "index", index)
	if err != nil {
		return "", err
	}
	if kind == ClickHouse {
		return "", errors.New("ClickHouse data-skipping indexes are not managed from this dialog")
	}
	switch kind {
	case SQLServer, MySQL, MariaDB, TiDB, OceanBase, SingleStore:
		return "DROP INDEX " + kind.QuoteIdent(index) + " ON " + kind.QuoteQualified(ns, table), nil
	default:
		return "DROP INDEX " + kind.QuoteQualified(ns, index), nil
	}
}
