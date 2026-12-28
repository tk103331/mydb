package database

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"mydb/internal/sqlutil"
)

// DefaultMaxRows caps how many rows one result set keeps in memory.
const DefaultMaxRows = 10000

// Value is one cell of a result: nil, text, a number or binary data.
type Value struct {
	Null   bool
	Raw    any    // the driver's value, used when the row is edited
	Text   string // display form
	Binary bool   // raw bytes that are not printable text
}

// Display returns what the grid shows for the value; NULL shows as "NULL".
func (v Value) Display() string {
	if v.Null {
		return "NULL"
	}
	return v.Text
}

// IsNumeric reports whether the value should be shown right-aligned.
func (v Value) IsNumeric() bool {
	if v.Null {
		return false
	}
	switch v.Raw.(type) {
	case int64, int32, int16, int8, int, uint64, uint32, uint16, uint8, uint, float64, float32:
		return true
	}
	return false
}

func makeValue(raw any) Value {
	switch x := raw.(type) {
	case nil:
		return Value{Null: true, Text: "NULL"}
	case []byte:
		if utf8.Valid(x) && !hasBinaryControl(x) {
			return Value{Raw: x, Text: string(x)}
		}
		text := fmt.Sprintf("BLOB (%d bytes)", len(x))
		if len(x) <= 24 {
			text = "0x" + hex.EncodeToString(x)
		}
		return Value{Raw: x, Text: text, Binary: true}
	case string:
		return Value{Raw: x, Text: x}
	case time.Time:
		return Value{Raw: x, Text: formatTime(x)}
	case bool:
		return Value{Raw: x, Text: strconv.FormatBool(x)}
	case int64:
		return Value{Raw: x, Text: strconv.FormatInt(x, 10)}
	case float64:
		return Value{Raw: x, Text: strconv.FormatFloat(x, 'g', -1, 64)}
	default:
		return Value{Raw: x, Text: fmt.Sprint(x)}
	}
}

func hasBinaryControl(b []byte) bool {
	for _, c := range b {
		if c == 0 {
			return true
		}
		if c < 0x20 && c != '\n' && c != '\r' && c != '\t' {
			return true
		}
	}
	return false
}

func formatTime(t time.Time) string {
	if t.Nanosecond() == 0 {
		return t.Format("2006-01-02 15:04:05Z07:00")
	}
	return t.Format("2006-01-02 15:04:05.999999999Z07:00")
}

// ResultSet is the rows a query returned.
type ResultSet struct {
	Columns     []string
	ColumnTypes []string
	Rows        [][]Value
	Truncated   bool
	Elapsed     time.Duration
}

// StatementResult is the outcome of one statement of a script.
type StatementResult struct {
	SQL          string
	ReturnsRows  bool
	Columns      []string
	ColumnTypes  []string
	Rows         [][]Value
	Truncated    bool
	RowsAffected int64
	LastInsertID int64
	Duration     time.Duration
	Err          error
}

// ExecResult is the outcome of running a script: one result per statement
// attempted, up to and including the one that failed.
type ExecResult struct {
	Results   []StatementResult
	Elapsed   time.Duration
	Err       error
	Cancelled bool // true when the context was cancelled before completion
	TimedOut  bool
}

// RowCount returns the rows of the last result set that returned rows.
func (r ExecResult) RowCount() int {
	for i := len(r.Results) - 1; i >= 0; i-- {
		if r.Results[i].ReturnsRows && r.Results[i].Err == nil {
			return len(r.Results[i].Rows)
		}
	}
	return 0
}

// Rowsets returns the indices of results that hold rows.
func (r ExecResult) Rowsets() []int {
	var out []int
	for i, s := range r.Results {
		if s.ReturnsRows && s.Err == nil {
			out = append(out, i)
		}
	}
	return out
}

// Execute runs script, one statement at a time, stopping at the first error.
// maxRows caps each result set; zero uses DefaultMaxRows.
func (s *Session) Execute(ctx context.Context, script string, maxRows int) ExecResult {
	return s.execute(ctx, s.db, script, maxRows)
}

type runner interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (s *Session) execute(ctx context.Context, rnr runner, script string, maxRows int) ExecResult {
	if maxRows <= 0 {
		maxRows = DefaultMaxRows
	}
	start := time.Now()
	var out ExecResult
	stmts := sqlutil.Split(script, s.kind.Dialect())
	for _, stmt := range stmts {
		if err := ctx.Err(); err != nil {
			out.Err = err
			out.Results = append(out.Results, StatementResult{SQL: stmt, Err: err})
			out.Cancelled = true
			out.TimedOut = err == context.DeadlineExceeded
			break
		}
		info := sqlutil.Analyze(stmt, s.kind.Dialect())
		res := StatementResult{SQL: stmt, ReturnsRows: info.ReturnsRows}
		t0 := time.Now()
		if info.ReturnsRows {
			rs, err := queryOn(ctx, rnr, stmt, nil, maxRows)
			res.Duration = time.Since(t0)
			if err != nil {
				res.Err = err
			} else {
				res.Columns = rs.Columns
				res.ColumnTypes = rs.ColumnTypes
				res.Rows = rs.Rows
				res.Truncated = rs.Truncated
			}
		} else {
			var execErr error
			if s.kind == SQLite {
				s.mu.Lock()
			}
			r, execErr := rnr.ExecContext(ctx, stmt)
			if s.kind == SQLite {
				s.mu.Unlock()
			}
			res.Duration = time.Since(t0)
			if execErr != nil {
				res.Err = execErr
			} else if r != nil {
				res.RowsAffected, _ = r.RowsAffected()
				if id, err := r.LastInsertId(); err == nil {
					res.LastInsertID = id
				}
			}
		}
		out.Results = append(out.Results, res)
		if res.Err != nil {
			out.Err = res.Err
			if ctx.Err() != nil {
				out.Cancelled = true
				out.TimedOut = ctx.Err() == context.DeadlineExceeded
			}
			break
		}
	}
	out.Elapsed = time.Since(start)
	return out
}

// queryRows runs a single row-returning statement. maxRows <= 0 means no
// limit (used by paged table reads, which carry their own LIMIT).
func (s *Session) queryRows(ctx context.Context, query string, args []any, maxRows int) (*ResultSet, error) {
	return queryOn(ctx, s.db, query, args, maxRows)
}

func queryOn(ctx context.Context, r runner, query string, args []any, maxRows int) (*ResultSet, error) {
	t0 := time.Now()
	rows, err := r.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	colTypes := make([]string, len(cols))
	if cts, err := rows.ColumnTypes(); err == nil {
		for i, ct := range cts {
			if i < len(colTypes) {
				colTypes[i] = ct.DatabaseTypeName()
			}
		}
	}
	rs := &ResultSet{Columns: cols, ColumnTypes: colTypes}
	raw := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range raw {
		ptrs[i] = &raw[i]
	}
	for rows.Next() {
		if maxRows > 0 && len(rs.Rows) >= maxRows {
			rs.Truncated = true
			break
		}
		for i := range raw {
			raw[i] = nil
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := make([]Value, len(cols))
		for i, v := range raw {
			row[i] = makeValue(v)
		}
		rs.Rows = append(rs.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rs.Elapsed = time.Since(t0)
	return rs, nil
}

// Query runs one statement and returns its rows or affected-row count. It
// is a convenience for callers that know the statement returns rows.
func (s *Session) Query(ctx context.Context, query string, args ...any) (*ResultSet, error) {
	return s.queryRows(ctx, query, args, 0)
}

// Exec runs one statement that does not return rows.
func (s *Session) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if s.kind == SQLite {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	return s.db.ExecContext(ctx, query, args...)
}

// SQLString renders a Go value as a SQL literal for display or export. It is
// not used to send values to the server, which uses bind parameters.
func SQLString(v Value) string {
	if v.Null {
		return "NULL"
	}
	switch x := v.Raw.(type) {
	case int64, float64, bool, int, int32, uint64:
		return v.Text
	case []byte:
		if v.Binary {
			return "X'" + hex.EncodeToString(x) + "'"
		}
		return "'" + strings.ReplaceAll(v.Text, "'", "''") + "'"
	case time.Time:
		return "'" + x.Format(time.RFC3339Nano) + "'"
	default:
		return "'" + strings.ReplaceAll(v.Text, "'", "''") + "'"
	}
}
