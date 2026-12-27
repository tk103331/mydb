package database

import "strings"

// ExplainSQL returns a statement that asks the server for the execution plan
// of stmt without running it. SQLite uses EXPLAIN QUERY PLAN, PostgreSQL and
// MySQL use EXPLAIN. The statement's trailing semicolon is removed.
func (s *Session) ExplainSQL(stmt string) string {
	stmt = strings.TrimSpace(stmt)
	stmt = strings.TrimSpace(strings.TrimSuffix(stmt, ";"))
	switch s.kind {
	case SQLite:
		return "EXPLAIN QUERY PLAN " + stmt
	default:
		return "EXPLAIN " + stmt
	}
}
