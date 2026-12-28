package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// NormalizeWhere cleans a filter typed in the data view: it trims space and
// trailing semicolons and accepts either "id > 3" or "WHERE id > 3".
func NormalizeWhere(w string) string {
	w = strings.TrimSpace(w)
	for strings.HasSuffix(w, ";") {
		w = strings.TrimSpace(strings.TrimSuffix(w, ";"))
	}
	if len(w) >= 5 && strings.EqualFold(w[:5], "WHERE") && (len(w) == 5 || w[5] == ' ' || w[5] == '\t' || w[5] == '\n' || w[5] == '\r') {
		w = strings.TrimSpace(w[5:])
	}
	return w
}

// CountRows returns how many rows qualifiedTable has, optionally filtered by
// a raw WHERE condition.
func (s *Session) CountRows(ctx context.Context, qualifiedTable, where string, args ...any) (int64, error) {
	q := "SELECT COUNT(*) FROM " + qualifiedTable
	if where != "" {
		q += " WHERE " + where
	}
	var n int64
	if err := s.db.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// SelectRows reads one page of a table. where is a raw SQL condition without
// the WHERE keyword; orderBy is a raw ORDER BY list; limit and offset are
// bound as parameters.
func (s *Session) SelectRows(ctx context.Context, qualifiedTable, where, orderBy string, limit, offset int, args ...any) (*ResultSet, error) {
	var b strings.Builder
	b.WriteString("SELECT * FROM ")
	b.WriteString(qualifiedTable)
	if where = strings.TrimSpace(where); where != "" {
		b.WriteString(" WHERE ")
		b.WriteString(where)
	}
	if orderBy = strings.TrimSpace(orderBy); orderBy != "" {
		b.WriteString(" ORDER BY ")
		b.WriteString(orderBy)
	}
	first, second := s.kind.Placeholder(len(args)+1), s.kind.Placeholder(len(args)+2)
	args = args[:len(args):len(args)] // paging must not mutate a shared filter snapshot
	switch s.kind {
	case ClickHouse, Snowflake, Databricks, HANA, Exasol, MonetDB, Presto, Athena:
		// Some engines do not accept bind markers in LIMIT/OFFSET; these are
		// server-side integers, so inline them.
		fmt.Fprintf(&b, " LIMIT %d OFFSET %d", limit, offset)
		return s.queryRows(ctx, b.String(), args, 0)
	case Firebird:
		fmt.Fprintf(&b, " OFFSET %d ROWS FETCH NEXT %d ROWS ONLY", offset, limit)
		return s.queryRows(ctx, b.String(), args, 0)
	case SQLServer, Oracle:
		if s.kind == SQLServer && strings.TrimSpace(orderBy) == "" {
			b.WriteString(" ORDER BY (SELECT NULL)")
		}
		fmt.Fprintf(&b, " OFFSET %s ROWS FETCH NEXT %s ROWS ONLY", first, second)
		return s.queryRows(ctx, b.String(), append(args, offset, limit), 0)
	}
	fmt.Fprintf(&b, " LIMIT %s OFFSET %s", first, second)
	return s.queryRows(ctx, b.String(), append(args, limit, offset), 0)
}

// OrderByPrimaryKey returns an ORDER BY list that makes paging stable, or ""
// when the table has no primary key.
func (s *Session) OrderByPrimaryKey(pk []string) string {
	if len(pk) == 0 {
		return ""
	}
	parts := make([]string, len(pk))
	for i, k := range pk {
		parts[i] = s.kind.QuoteIdent(k) + " ASC"
	}
	return strings.Join(parts, ", ")
}

func rawArg(v Value) any {
	if v.Null {
		return nil
	}
	if v.Raw != nil {
		return v.Raw
	}
	return v.Text
}

func (s *Session) execWrite(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if s.kind == SQLite {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	return s.db.ExecContext(ctx, query, args...)
}

// UpdateCell sets one column of the row identified by pkCols/pkVals. val nil
// sets SQL NULL; otherwise val is bound as a string and the server converts
// it to the column's type.
func (s *Session) UpdateCell(ctx context.Context, qualifiedTable, column string, val any, pkCols []string, pkVals []Value) (int64, error) {
	if len(pkCols) == 0 || len(pkCols) != len(pkVals) {
		return 0, errors.New("this table has no primary key, so rows cannot be edited")
	}
	var b strings.Builder
	b.WriteString("UPDATE ")
	b.WriteString(qualifiedTable)
	b.WriteString(" SET ")
	b.WriteString(s.kind.QuoteIdent(column))
	b.WriteString(" = ")
	b.WriteString(s.kind.Placeholder(1))
	args := []any{val}
	for i, pk := range pkCols {
		if i == 0 {
			b.WriteString(" WHERE ")
		} else {
			b.WriteString(" AND ")
		}
		b.WriteString(s.kind.QuoteIdent(pk))
		b.WriteString(" = ")
		b.WriteString(s.kind.Placeholder(i + 2))
		args = append(args, rawArg(pkVals[i]))
	}
	r, err := s.execWrite(ctx, b.String(), args...)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

// InsertRow inserts a row with the given columns and values. Columns left out
// take their default. An empty column list inserts a row of defaults.
func (s *Session) InsertRow(ctx context.Context, qualifiedTable string, cols []string, vals []any) (int64, error) {
	if len(cols) != len(vals) {
		return 0, errors.New("column and value counts differ")
	}
	var q string
	if len(cols) == 0 {
		if s.kind == MySQL || s.kind == MariaDB || s.kind == TiDB || s.kind == OceanBase || s.kind == SingleStore || s.kind == StarRocks || s.kind == Doris {
			q = "INSERT INTO " + qualifiedTable + " () VALUES ()"
		} else {
			q = "INSERT INTO " + qualifiedTable + " DEFAULT VALUES"
		}
	} else {
		var b strings.Builder
		b.WriteString("INSERT INTO ")
		b.WriteString(qualifiedTable)
		b.WriteString(" (")
		for i, c := range cols {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(s.kind.QuoteIdent(c))
		}
		b.WriteString(") VALUES (")
		for i := range cols {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(s.kind.Placeholder(i + 1))
		}
		b.WriteString(")")
		q = b.String()
	}
	r, err := s.execWrite(ctx, q, vals...)
	if err != nil {
		return 0, err
	}
	id, _ := r.LastInsertId()
	return id, nil
}

// DeleteRows deletes the rows identified by their primary key values in one
// transaction. Every value slice has the same length as pkCols.
func (s *Session) DeleteRows(ctx context.Context, qualifiedTable string, pkCols []string, rows [][]Value) (int64, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	if len(pkCols) == 0 {
		return 0, errors.New("this table has no primary key, so rows cannot be deleted")
	}
	if s.kind == SQLite {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	var b strings.Builder
	b.WriteString("DELETE FROM ")
	b.WriteString(qualifiedTable)
	for i, pk := range pkCols {
		if i == 0 {
			b.WriteString(" WHERE ")
		} else {
			b.WriteString(" AND ")
		}
		b.WriteString(s.kind.QuoteIdent(pk))
		b.WriteString(" = ")
		b.WriteString(s.kind.Placeholder(i + 1))
	}
	stmt, err := tx.PrepareContext(ctx, b.String())
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	var total int64
	for i, row := range rows {
		if len(row) != len(pkCols) {
			return 0, fmt.Errorf("row %d has %d key values, want %d", i+1, len(row), len(pkCols))
		}
		args := make([]any, len(row))
		for j, v := range row {
			args[j] = rawArg(v)
		}
		r, err := stmt.ExecContext(ctx, args...)
		if err != nil {
			return 0, err
		}
		n, _ := r.RowsAffected()
		total += n
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return total, nil
}

// SelectAllRows reads every row of qualifiedTable matching where, in orderBy
// order, keeping at most maxRows rows (zero means no limit). It has no LIMIT
// clause of its own, so it is meant for exports rather than for paging.
func (s *Session) SelectAllRows(ctx context.Context, qualifiedTable, where, orderBy string, maxRows int, args ...any) (*ResultSet, error) {
	var b strings.Builder
	b.WriteString("SELECT * FROM ")
	b.WriteString(qualifiedTable)
	if where = strings.TrimSpace(where); where != "" {
		b.WriteString(" WHERE ")
		b.WriteString(where)
	}
	if orderBy = strings.TrimSpace(orderBy); orderBy != "" {
		b.WriteString(" ORDER BY ")
		b.WriteString(orderBy)
	}
	return s.queryRows(ctx, b.String(), args, maxRows)
}

// InsertRows inserts rows with the same columns in one transaction. A failure
// on any row rolls the whole batch back, and the error names the row.
func (s *Session) InsertRows(ctx context.Context, qualifiedTable string, cols []string, rows [][]any) (int64, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	if len(cols) == 0 {
		return 0, errors.New("no columns to insert")
	}
	var b strings.Builder
	b.WriteString("INSERT INTO ")
	b.WriteString(qualifiedTable)
	b.WriteString(" (")
	for i, c := range cols {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(s.kind.QuoteIdent(c))
	}
	b.WriteString(") VALUES (")
	for i := range cols {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(s.kind.Placeholder(i + 1))
	}
	b.WriteString(")")
	q := b.String()

	if s.kind == SQLite {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.PrepareContext(ctx, q)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	var total int64
	for i, row := range rows {
		if len(row) != len(cols) {
			return 0, fmt.Errorf("row %d has %d values, want %d", i+1, len(row), len(cols))
		}
		r, err := stmt.ExecContext(ctx, row...)
		if err != nil {
			return 0, fmt.Errorf("row %d: %w", i+1, err)
		}
		n, _ := r.RowsAffected()
		total += n
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return total, nil
}

// ValueArg converts a cell value back to a driver argument for inserts or
// updates (NULL stays nil, raw driver values are preserved).
func ValueArg(v Value) any { return rawArg(v) }
