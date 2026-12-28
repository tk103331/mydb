package database

import (
	"fmt"
	"strings"
)

// Condition stores the original input so a filter can be edited and rebound.
type Condition struct{ Column, Operator, Value string }

type Filter struct {
	Any        bool
	Conditions []Condition
}

// Predicate combines the user's SQL with a separate group of bound conditions.
// Only column names from current metadata and known operators enter the SQL.
func (f Filter) Predicate(kind Kind, table *Table, raw string) (string, []any, error) {
	if len(f.Conditions) == 0 {
		return raw, nil, nil
	}
	var args []any
	var clauses []string
	for _, c := range f.Conditions {
		col, _ := table.Column(c.Column)
		if col == nil {
			return "", nil, fmt.Errorf("unknown column %q", c.Column)
		}
		clause := kind.QuoteIdent(col.Name) + " " + c.Operator
		switch c.Operator {
		case "IS NULL", "IS NOT NULL":
		case "=", "<>", "<", "<=", ">", ">=", "LIKE", "NOT LIKE":
			args = append(args, c.Value)
			clause += " " + kind.Placeholder(len(args))
		default:
			return "", nil, fmt.Errorf("unknown operator %q", c.Operator)
		}
		clauses = append(clauses, clause)
	}
	join := " AND "
	if f.Any {
		join = " OR "
	}
	where := strings.Join(clauses, join)
	if raw != "" {
		where = "(" + raw + ") AND (" + where + ")"
	}
	return where, args, nil
}
