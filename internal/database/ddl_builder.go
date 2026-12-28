package database

import (
	"fmt"
	"strings"
)

// buildDDLForKind builds a CREATE TABLE statement from inspected metadata
// using the engine's identifier quoting. Engines with small DDL differences
// (Firebird, Redshift identity, HANA columns) use their own builders.
func buildDDLForKind(kind Kind, t *Table) string {
	var b strings.Builder
	kindWord := "TABLE"
	if t.IsView {
		kindWord = "VIEW"
	}
	fmt.Fprintf(&b, "CREATE %s %s (\n", kindWord, kind.QuoteQualified(t.Namespace, t.Name))
	var lines []string
	for _, c := range t.Columns {
		line := "  " + kind.QuoteIdent(c.Name) + " " + c.Type
		if c.Default != "" && !strings.HasPrefix(c.Default, "nextval(") {
			line += " DEFAULT " + c.Default
		}
		if !c.Nullable {
			line += " NOT NULL"
		}
		lines = append(lines, line)
	}
	if len(t.PrimaryKey) > 0 {
		quoted := make([]string, len(t.PrimaryKey))
		for i, k := range t.PrimaryKey {
			quoted[i] = kind.QuoteIdent(k)
		}
		lines = append(lines, "  PRIMARY KEY ("+strings.Join(quoted, ", ")+")")
	}
	b.WriteString(strings.Join(lines, ",\n"))
	b.WriteString("\n);")
	return b.String()
}
