package database

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

func checkBoundFilter(t *testing.T, s *Session, users *Table) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	name, age := "name", "age"
	if s.kind == Oracle {
		name, age = "NAME", "AGE"
	}
	f := Filter{Conditions: []Condition{{name, "<>", "O'Neil"}, {age, ">=", "36"}}}
	where, args, err := f.Predicate(s.kind, users, "")
	if err != nil {
		t.Fatal(err)
	}
	q, order := users.Qualified(s.kind), s.kind.QuoteIdent(name)+" ASC"
	if n, err := s.CountRows(ctx, q, where, args...); err != nil || n != 2 {
		t.Fatalf("bound count = %d, %v", n, err)
	}
	page, err := s.SelectRows(ctx, q, where, order, 1, 1, args...)
	if err != nil || len(page.Rows) != 1 || page.Rows[0][slices.Index(page.Columns, name)].Text != "Chen" {
		t.Fatalf("bound page = %+v, %v", page, err)
	}
	all, err := s.SelectAllRows(ctx, q, where, order, 20, args...)
	if err != nil || len(all.Rows) != 2 || all.Rows[0][slices.Index(all.Columns, name)].Text != "Ada" {
		t.Fatalf("bound export = %+v, %v", all, err)
	}
}

func TestBoundConditions(t *testing.T) {
	table := &Table{Columns: []Column{{Name: "order"}, {Name: "name"}}}
	const value = "' OR 1=1 --"
	f := Filter{Any: true, Conditions: []Condition{{"order", "=", value}, {"name", "IS NULL", "ignored"}, {"name", "LIKE", "a%"}}}
	for _, k := range []Kind{SQLite, Postgres, MySQL, MariaDB, CockroachDB, TiDB, Oracle, SQLServer, ClickHouse} {
		where, args, err := f.Predicate(k, table, "x OR y")
		want := "(x OR y) AND (" + k.QuoteIdent("order") + " = " + k.Placeholder(1) + " OR " + k.QuoteIdent("name") + " IS NULL OR " + k.QuoteIdent("name") + " LIKE " + k.Placeholder(2) + ")"
		if err != nil || where != want || len(args) != 2 || args[0] != value || args[1] != "a%" || strings.Contains(where, value) {
			t.Fatalf("%s predicate %q %v %v", k, where, args, err)
		}
	}
	for _, bad := range []Condition{{"bogus", "=", ""}, {"name", "= 1 OR", ""}} {
		if _, _, err := (Filter{Conditions: []Condition{bad}}).Predicate(SQLite, table, ""); err == nil {
			t.Fatal("accepted invalid filter", bad)
		}
	}
}

func TestQueryDeadlineAndCancellation(t *testing.T) {
	s := &Session{kind: SQLite}
	for _, deadline := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		if deadline {
			cancel()
			ctx, cancel = context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		}
		cancel()
		for _, res := range []ExecResult{s.Execute(ctx, "SELECT 1;", 1), s.ExplainQuery(ctx, "SELECT 1", 1)} {
			if res.Err == nil || !res.Cancelled || res.TimedOut != deadline || len(res.Results) != 1 || res.Results[0].Err == nil {
				t.Fatalf("deadline %v: %+v", deadline, res)
			}
		}
	}
}
