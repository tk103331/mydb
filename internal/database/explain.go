package database

import (
	"context"
	"strings"
	"time"
)

// ExplainSQL returns a statement that asks the server for the execution plan
// of stmt without running it. SQLite uses EXPLAIN QUERY PLAN, PostgreSQL,
// CockroachDB, TiDB, MySQL, MariaDB and ClickHouse use EXPLAIN. The
// statement's trailing semicolon is removed. SQL Server and Oracle need a
// session-scoped plan setting, so ExplainQuery runs them directly.
func (s *Session) ExplainSQL(stmt string) string {
	stmt = strings.TrimSpace(stmt)
	stmt = strings.TrimSpace(strings.TrimSuffix(stmt, ";"))
	switch s.kind {
	case SQLite:
		return "EXPLAIN QUERY PLAN " + stmt
	case Oracle:
		return "EXPLAIN PLAN FOR " + stmt
	default:
		return "EXPLAIN " + stmt
	}
}

// ExplainQuery returns the execution plan of stmt as an ExecResult. For most
// engines it simply runs ExplainSQL; SQL Server uses SHOWPLAN_XML and Oracle
// uses EXPLAIN PLAN plus DBMS_XPLAN.DISPLAY on one dedicated connection so
// the session setting never leaks into the pool.
func (s *Session) ExplainQuery(ctx context.Context, stmt string, maxRows int) ExecResult {
	return s.explainOn(ctx, nil, stmt, maxRows)
}

func (s *Session) explainOn(ctx context.Context, conn runner, stmt string, maxRows int) ExecResult {
	start := time.Now()
	fail := func(err error) ExecResult {
		res := ExecResult{Elapsed: time.Since(start), Err: err}
		res.Results = []StatementResult{{SQL: stmt, ReturnsRows: true, Err: err, Duration: res.Elapsed}}
		if ctx.Err() != nil {
			res.Cancelled = true
			res.TimedOut = ctx.Err() == context.DeadlineExceeded
		}
		return res
	}
	switch s.kind {
	case SQLServer, Oracle:
	default:
		if conn == nil {
			conn = s.db
		}
		return s.execute(ctx, conn, s.ExplainSQL(stmt), maxRows)
	}
	if conn == nil {
		pinned, err := s.db.Conn(ctx)
		if err != nil {
			return fail(err)
		}
		defer pinned.Close()
		conn = pinned
	}

	t0 := time.Now()
	var planRows [][]Value
	var truncated bool
	var cols []string
	switch s.kind {
	case SQLServer:
		if _, err := conn.ExecContext(ctx, "SET SHOWPLAN_XML ON"); err != nil {
			return fail(err)
		}
		// Always turn SHOWPLAN off before the connection goes back to the
		// pool, even if the statement fails or is cancelled.
		defer func() {
			offCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _ = conn.ExecContext(offCtx, "SET SHOWPLAN_XML OFF")
		}()
		rows, err := conn.QueryContext(ctx, stmt)
		if err != nil {
			return fail(err)
		}
		cols, planRows, truncated, err = scanExplainRows(rows, maxRows)
		if err != nil {
			return fail(err)
		}
	case Oracle:
		const id = "MYDB_PLAN"
		if _, err := conn.ExecContext(ctx, "EXPLAIN PLAN SET STATEMENT_ID = '"+id+"' FOR "+stmt); err != nil {
			return fail(err)
		}
		defer func() {
			delCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _ = conn.ExecContext(delCtx, "DELETE FROM PLAN_TABLE WHERE statement_id = '"+id+"'")
		}()
		rows, err := conn.QueryContext(ctx, "SELECT NVL(plan_table_output, ' ') FROM TABLE(DBMS_XPLAN.DISPLAY('PLAN_TABLE', '"+id+"', 'BASIC'))")
		if err != nil {
			return fail(err)
		}
		cols, planRows, truncated, err = scanExplainRows(rows, maxRows)
		if err != nil {
			return fail(err)
		}
	}
	res := ExecResult{Elapsed: time.Since(start)}
	res.Results = []StatementResult{{
		SQL:         s.ExplainSQL(stmt),
		ReturnsRows: true,
		Columns:     cols,
		Rows:        planRows,
		Truncated:   truncated,
		Duration:    time.Since(t0),
	}}
	return res
}

// scanExplainRows reads every row of an explain query into Values.
func scanExplainRows(rows interface {
	Columns() ([]string, error)
	Next() bool
	Scan(...any) error
	Err() error
	Close() error
}, maxRows int) ([]string, [][]Value, bool, error) {
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, nil, false, err
	}
	raw := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range raw {
		ptrs[i] = &raw[i]
	}
	var out [][]Value
	for rows.Next() {
		if maxRows > 0 && len(out) >= maxRows {
			return cols, out, true, nil
		}
		for i := range raw {
			raw[i] = nil
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, nil, false, err
		}
		row := make([]Value, len(cols))
		for i, v := range raw {
			row[i] = makeValue(v)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, false, err
	}
	return cols, out, false, nil
}
