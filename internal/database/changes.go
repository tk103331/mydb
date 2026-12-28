package database

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ChangeKind is one staged table edit.
type ChangeKind string

const (
	ChangeInsert ChangeKind = "insert"
	ChangeUpdate ChangeKind = "update"
	ChangeDelete ChangeKind = "delete"
)

// TableChange is one row change. Update and delete carry the values that
// were read before editing so a concurrent writer is detected at commit.
type TableChange struct {
	Kind ChangeKind

	// Primary key identifies an existing row.
	PKCols   []string
	PKValues []Value

	// Update sets Column to Value and requires its old value to still match.
	Column   string
	Value    Value
	OldValue Value

	// Delete requires every listed column to still hold its old value.
	BeforeCols   []string
	BeforeValues []Value

	// Insert supplies the columns that do not use their server default.
	InsertCols   []string
	InsertValues []Value
}

// ConflictError reports that a staged row no longer has the values it had
// when it was read. The transaction is rolled back and no change is applied.
type ConflictError struct {
	Row     int
	Kind    ChangeKind
	Details string
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("row %d changed in the database since it was read (%s)", e.Row+1, e.Details)
}

func (s *Session) placeholder(n int) string { return s.kind.Placeholder(n) }

func (s *Session) equality(parts *[]string, args *[]any, column string, value Value) {
	name := s.kind.QuoteIdent(column)
	if value.Null {
		*parts = append(*parts, name+" IS NULL")
		return
	}
	*args = append(*args, rawArg(value))
	*parts = append(*parts, name+" = "+s.placeholder(len(*args)))
}

func (s *Session) insertSQL(qualified string, c TableChange) (string, []any, error) {
	if len(c.InsertCols) != len(c.InsertValues) {
		return "", nil, errors.New("insert columns and values must match")
	}
	if len(c.InsertCols) == 0 {
		if s.kind == MySQL || s.kind == MariaDB || s.kind == TiDB || s.kind == OceanBase || s.kind == SingleStore || s.kind == StarRocks || s.kind == Doris {
			return "INSERT INTO " + qualified + " () VALUES ()", nil, nil
		}
		return "INSERT INTO " + qualified + " DEFAULT VALUES", nil, nil
	}
	var b strings.Builder
	b.WriteString("INSERT INTO ")
	b.WriteString(qualified)
	b.WriteString(" (")
	args := make([]any, 0, len(c.InsertValues))
	for i, col := range c.InsertCols {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(s.kind.QuoteIdent(col))
	}
	b.WriteString(") VALUES (")
	for i, value := range c.InsertValues {
		if i > 0 {
			b.WriteString(", ")
		}
		args = append(args, rawArg(value))
		b.WriteString(s.placeholder(len(args)))
	}
	b.WriteString(")")
	return b.String(), args, nil
}

func (s *Session) updateSQL(qualified string, c TableChange) (string, []any, error) {
	if c.Column == "" || len(c.PKCols) == 0 || len(c.PKCols) != len(c.PKValues) {
		return "", nil, errors.New("update needs a column and a complete primary key")
	}
	var b strings.Builder
	b.WriteString("UPDATE ")
	b.WriteString(qualified)
	b.WriteString(" SET ")
	b.WriteString(s.kind.QuoteIdent(c.Column))
	b.WriteString(" = ")
	args := []any{rawArg(c.Value)}
	b.WriteString(s.placeholder(1))
	b.WriteString(" WHERE ")
	var where []string
	for i, pk := range c.PKCols {
		s.equality(&where, &args, pk, c.PKValues[i])
	}
	s.equality(&where, &args, c.Column, c.OldValue)
	b.WriteString(strings.Join(where, " AND "))
	return b.String(), args, nil
}

func (s *Session) deleteSQL(qualified string, c TableChange) (string, []any, error) {
	if len(c.PKCols) == 0 || len(c.PKCols) != len(c.PKValues) {
		return "", nil, errors.New("delete needs a complete primary key")
	}
	if len(c.BeforeCols) != len(c.BeforeValues) {
		return "", nil, errors.New("delete needs the complete row that was read")
	}
	var b strings.Builder
	b.WriteString("DELETE FROM ")
	b.WriteString(qualified)
	b.WriteString(" WHERE ")
	var where []string
	var args []any
	for i, pk := range c.PKCols {
		s.equality(&where, &args, pk, c.PKValues[i])
	}
	for i, col := range c.BeforeCols {
		s.equality(&where, &args, col, c.BeforeValues[i])
	}
	b.WriteString(strings.Join(where, " AND "))
	return b.String(), args, nil
}

// ChangeSQL returns the statement and bound values of one change. It is
// exported so the UI can show the exact statement before applying a batch.
func (s *Session) ChangeSQL(qualified string, c TableChange) (string, []any, error) {
	switch c.Kind {
	case ChangeInsert:
		return s.insertSQL(qualified, c)
	case ChangeUpdate:
		return s.updateSQL(qualified, c)
	case ChangeDelete:
		return s.deleteSQL(qualified, c)
	default:
		return "", nil, fmt.Errorf("unknown change kind %q", c.Kind)
	}
}

// ApplyTableChanges applies changes in one transaction. The first conflict
// or database error rolls back every change and is returned to the caller.
func (s *Session) ApplyTableChanges(ctx context.Context, qualified string, changes []TableChange) error {
	if len(changes) == 0 {
		return nil
	}
	if s.kind == SQLite {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for i, change := range changes {
		query, args, err := s.ChangeSQL(qualified, change)
		if err != nil {
			return fmt.Errorf("change %d: %w", i+1, err)
		}
		result, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("change %d: %w", i+1, err)
		}
		if change.Kind == ChangeInsert {
			continue
		}
		affected, err := result.RowsAffected()
		if err != nil {
			// Some drivers do not report affected rows. The statement still
			// succeeded, so do not turn that into a false conflict.
			continue
		}
		if affected == 0 {
			return &ConflictError{Row: i, Kind: change.Kind, Details: "no row matched the values that were read"}
		}
	}
	return tx.Commit()
}
