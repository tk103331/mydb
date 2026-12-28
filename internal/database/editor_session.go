package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"mydb/internal/sqlutil"
)

// An editor reserves its own physical connection. A separate one-connection
// pool keeps idle tabs from exhausting the schema and data browser pool.
type EditorSession struct {
	mu     sync.Mutex
	parent *Session
	pool   *sql.DB
	conn   *sql.Conn
	tx     *sql.Tx
	closed bool
	state  TxState
}

type TxState struct {
	Active, Failed, Lost bool
	Savepoints           int
}

func (s *Session) NewEditor() *EditorSession { return &EditorSession{parent: s} }

func (e *EditorSession) connect(ctx context.Context) error {
	if e.closed {
		return sql.ErrConnDone
	}
	if e.conn != nil {
		return nil
	}
	s := e.parent
	if s.memoryDSN != "" {
		db, err := sql.Open("sqlite", s.memoryDSN)
		if err != nil {
			return err
		}
		e.pool = db
	} else {
		child, err := Open(ctx, s.cfg)
		if err != nil {
			return err
		}
		e.pool = child.db
	}
	e.pool.SetMaxOpenConns(1)
	conn, err := e.pool.Conn(ctx)
	if err != nil {
		e.pool.Close()
		e.pool = nil
		return err
	}
	e.conn = conn
	return nil
}

func (e *EditorSession) release() {
	if e.tx != nil {
		_ = e.tx.Rollback()
		e.tx = nil
	}
	if e.conn != nil {
		_ = e.conn.Close()
		e.conn = nil
	}
	if e.pool != nil {
		_ = e.pool.Close()
		e.pool = nil
	}
}
func (e *EditorSession) Close() { e.mu.Lock(); defer e.mu.Unlock(); e.closed = true; e.release() }

func (e *EditorSession) target() runner {
	if e.tx != nil {
		return e.tx
	}
	return e.conn
}

func connectionLost(err error) bool {
	var n net.Error
	return errors.Is(err, sql.ErrConnDone) || errors.Is(err, driver.ErrBadConn) || errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) || errors.As(err, &n) && !n.Timeout()
}

func (e *EditorSession) control(ctx context.Context, op string) error {
	if e.parent.kind == ClickHouse {
		return errors.New("ClickHouse does not support managed transactions")
	}
	if op == "begin" {
		if e.tx != nil {
			return errors.New("transaction already active")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		// The transaction outlives the request that began it.
		tx, err := e.conn.BeginTx(context.Background(), nil)
		if err != nil {
			return err
		}
		e.tx = tx
		e.state = TxState{Active: true}
		return nil
	}
	if e.tx == nil {
		return sql.ErrTxDone
	}
	if op == "commit" || op == "rollback" {
		if op == "commit" && e.state.Failed {
			return errors.New("roll back the failed transaction first")
		}
		tx := e.tx
		e.tx = nil
		e.state = TxState{}
		if op == "commit" {
			if err := tx.Commit(); err != nil {
				e.state.Lost = true
				e.release()
				return fmt.Errorf("commit failed, verify database state: %w", err)
			}
			return nil
		}
		return tx.Rollback()
	}
	n := e.state.Savepoints
	var cmd string
	switch op {
	case "savepoint":
		if e.state.Failed {
			return errors.New("roll back first")
		}
		n++
		cmd = "SAVEPOINT "
		if e.parent.kind == SQLServer {
			cmd = "SAVE TRANSACTION "
		}
	case "undo":
		if n == 0 {
			return errors.New("no savepoint")
		}
		cmd = "ROLLBACK TO SAVEPOINT "
		if e.parent.kind == SQLServer {
			cmd = "ROLLBACK TRANSACTION "
		}
	default:
		return errors.New("invalid transaction operation")
	}
	name := fmt.Sprintf("mydb_sp_%d", n)
	if _, err := e.tx.ExecContext(ctx, cmd+name); err != nil {
		return err
	}
	if op == "undo" {
		if e.parent.kind != SQLServer && e.parent.kind != Oracle {
			if _, err := e.tx.ExecContext(ctx, "RELEASE SAVEPOINT "+name); err != nil {
				return err
			}
		}
		n--
		e.state.Failed = false
	}
	e.state.Savepoints = n
	return nil
}

func (e *EditorSession) Control(ctx context.Context, op string) (TxState, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.connect(ctx); err != nil {
		return e.state, err
	}
	err := e.control(ctx, op)
	e.recordError(err)
	return e.state, err
}
func (e *EditorSession) recordError(err error) {
	if err == nil {
		return
	}
	if e.tx != nil {
		e.state.Failed = true
	}
	if connectionLost(err) || errors.Is(err, sql.ErrTxDone) && e.tx != nil {
		e.release()
		e.state = TxState{Lost: true}
	}
}

// Run never retries an interrupted statement. After connection loss the UI
// must explicitly replace this editor session before sending further SQL.
func (e *EditorSession) Run(ctx context.Context, script string, limit int, explain bool) (ExecResult, TxState) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.runLocked(ctx, script, limit, explain)
}

// RunScoped executes a single UPDATE/DELETE with a WHERE clause in a
// transaction that remains open. The caller can show the exact affected row
// count and then commit or roll back before any change becomes permanent.
func (e *EditorSession) RunScoped(ctx context.Context, script string, limit int) (ExecResult, TxState, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	stmts := sqlutil.Split(script, e.parent.kind.Dialect())
	if len(stmts) == 1 && e.tx == nil && !e.state.Lost {
		info := sqlutil.Analyze(stmts[0], e.parent.kind.Dialect())
		if (info.Verb == "UPDATE" || info.Verb == "DELETE") && info.HasWhere {
			if err := e.connect(ctx); err != nil {
				e.state = TxState{Failed: true}
				return ExecResult{Err: err}, e.state, false
			}
			tx, err := e.conn.BeginTx(context.Background(), nil)
			if err == nil {
				e.tx, e.state = tx, TxState{Active: true}
				res := e.parent.execute(ctx, tx, script, limit)
				if res.Err != nil {
					_ = tx.Rollback()
					e.tx, e.state = nil, TxState{}
					return res, e.state, false
				}
				return res, e.state, true
			}
		}
	}
	res, state := e.runLocked(ctx, script, limit, false)
	return res, state, false
}

func (e *EditorSession) runLocked(ctx context.Context, script string, limit int, explain bool) (ExecResult, TxState) {
	start := time.Now()
	s := e.parent
	var out ExecResult
	fail := func(stmt string, err error) {
		out.Err = err
		out.Results = append(out.Results, StatementResult{SQL: stmt, Err: err})
		out.Cancelled = ctx.Err() != nil
		out.TimedOut = errors.Is(ctx.Err(), context.DeadlineExceeded)
		e.recordError(err)
	}
	if e.state.Lost {
		fail(script, sql.ErrConnDone)
		return out, e.state
	}
	if err := e.connect(ctx); err != nil {
		fail(script, err)
		return out, e.state
	}
	if explain {
		out = s.explainOn(ctx, e.target(), script, limit)
		e.recordError(out.Err)
		return out, e.state
	}
	for _, stmt := range sqlutil.Split(script, s.kind.Dialect()) {
		if err := ctx.Err(); err != nil {
			fail(stmt, err)
			break
		}
		info := sqlutil.Analyze(stmt, s.kind.Dialect())
		op := ""
		switch strings.ToUpper(strings.Join(strings.Fields(stmt), " ")) {
		case "BEGIN", "BEGIN TRANSACTION", "BEGIN WORK", "START TRANSACTION":
			op = "begin"
		case "COMMIT", "COMMIT WORK", "COMMIT TRANSACTION", "END":
			op = "commit"
		case "ROLLBACK", "ROLLBACK WORK", "ROLLBACK TRANSACTION":
			op = "rollback"
		}
		if op != "" {
			if err := e.control(ctx, op); err != nil {
				fail(stmt, err)
				break
			}
			out.Results = append(out.Results, StatementResult{SQL: stmt})
			continue
		}
		if out.Err != nil {
			break
		}
		if e.state.Failed && !strings.HasPrefix(strings.ToUpper(strings.Join(strings.Fields(stmt), " ")), "ROLLBACK TO") {
			fail(stmt, errors.New("roll back the failed transaction first"))
			break
		}
		if e.tx != nil && (s.kind == MySQL || s.kind == MariaDB || s.kind == TiDB || s.kind == OceanBase || s.kind == SingleStore || s.kind == StarRocks || s.kind == Doris || s.kind == Oracle) {
			switch info.Verb {
			case "SELECT", "INSERT", "UPDATE", "DELETE", "MERGE", "SHOW", "DESCRIBE", "EXPLAIN":
			default:
				fail(stmt, errors.New("finish the transaction before statements that may implicitly commit"))
			}
			if out.Err != nil {
				break
			}
		}
		res := s.execute(ctx, e.target(), stmt, limit)
		out.Results = append(out.Results, res.Results...)
		if res.Err == nil && strings.HasPrefix(strings.ToUpper(strings.Join(strings.Fields(stmt), " ")), "ROLLBACK TO") && e.tx != nil {
			e.state.Failed = false
		}
		if res.Err != nil {
			out.Err, out.Cancelled, out.TimedOut = res.Err, res.Cancelled, res.TimedOut
			e.recordError(res.Err)
			break
		}
	}
	out.Elapsed = time.Since(start)
	return out, e.state
}
