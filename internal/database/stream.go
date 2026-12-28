package database

import (
	"context"
	"database/sql"
	"strings"
)

// RowStream is a forward-only cursor over a table query, used for streaming
// exports and low-memory data comparison.
type RowStream struct {
	rows    *sql.Rows
	columns []string
	types   []string
	raw     []any
	ptrs    []any
}

func (s *Session) OpenRowStream(ctx context.Context, qualifiedTable, where, orderBy string, args []any) (*RowStream, error) {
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
	rows, err := s.db.QueryContext(ctx, b.String(), args...)
	if err != nil {
		return nil, err
	}
	cols, err := rows.Columns()
	if err != nil {
		rows.Close()
		return nil, err
	}
	types := make([]string, len(cols))
	if cts, err := rows.ColumnTypes(); err == nil {
		for i, ct := range cts {
			if i < len(types) {
				types[i] = ct.DatabaseTypeName()
			}
		}
	}
	rs := &RowStream{rows: rows, columns: cols, types: types, raw: make([]any, len(cols)), ptrs: make([]any, len(cols))}
	for i := range rs.raw {
		rs.ptrs[i] = &rs.raw[i]
	}
	return rs, nil
}

func (rs *RowStream) Columns() []string     { return rs.columns }
func (rs *RowStream) ColumnTypes() []string { return rs.types }
func (rs *RowStream) Close() error          { return rs.rows.Close() }

func (rs *RowStream) Next() ([]Value, bool, error) {
	if !rs.rows.Next() {
		return nil, false, rs.rows.Err()
	}
	for i := range rs.raw {
		rs.raw[i] = nil
	}
	if err := rs.rows.Scan(rs.ptrs...); err != nil {
		return nil, false, err
	}
	row := make([]Value, len(rs.columns))
	for i, v := range rs.raw {
		row[i] = makeValue(v)
	}
	return row, true, nil
}

// StreamRows reads every row matching where in orderBy order and calls fn for
// each row. It avoids retaining a full table in memory and is intended for
// large CSV/JSON exports.
func (s *Session) StreamRows(ctx context.Context, qualifiedTable, where, orderBy string, args []any, fn func(columns, columnTypes []string, row []Value) error) error {
	stream, err := s.OpenRowStream(ctx, qualifiedTable, where, orderBy, args)
	if err != nil {
		return err
	}
	defer stream.Close()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		row, ok, err := stream.Next()
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		if err := fn(stream.Columns(), stream.ColumnTypes(), row); err != nil {
			return err
		}
	}
}
