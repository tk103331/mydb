package app

import (
	"regexp"
	"strings"

	"github.com/egoist/mygo/ui/editor"

	"mydb/internal/database"
	"mydb/internal/sqlutil"
)

// sqlFunctions are common SQL functions offered by completion in addition to
// keywords and the connection's schema.
var sqlFunctions = []string{
	"COUNT", "SUM", "AVG", "MIN", "MAX", "COALESCE", "NULLIF", "IFNULL", "GREATEST", "LEAST",
	"LOWER", "UPPER", "TRIM", "LTRIM", "RTRIM", "LENGTH", "SUBSTRING", "CONCAT", "REPLACE", "ROUND",
	"ABS", "FLOOR", "CEIL", "NOW", "CURRENT_DATE", "CURRENT_TIMESTAMP", "DATE_TRUNC", "EXTRACT",
	"CAST", "ROW_NUMBER", "RANK", "DENSE_RANK", "LAG", "LEAD", "JSON_EXTRACT", "GENERATE_SERIES",
}

var (
	reDotBeforeCaret = regexp.MustCompile(`(?i)([A-Za-z_][A-Za-z0-9_$]*|"[^"]*"|` + "`[^`]*`" + `|\[[^\]]*\])\s*\.\s*$`)
	reFromTarget     = regexp.MustCompile(`(?i)\b(?:FROM|JOIN|UPDATE|INTO)\s+((?:[A-Za-z0-9_$]+|"[^"]*"|` + "`[^`]*`" + `|\[[^\]]*\])(?:\s*\.\s*(?:[A-Za-z0-9_$]+|"[^"]*"|` + "`[^`]*`" + `|\[[^\]]*\]))?)`)
	reAlias          = regexp.MustCompile(`(?i)\b(?:FROM|JOIN|UPDATE|INTO)\s+((?:[A-Za-z0-9_$]+|"[^"]*"|` + "`[^`]*`" + `|\[[^\]]*\])(?:\s*\.\s*(?:[A-Za-z0-9_$]+|"[^"]*"|` + "`[^`]*`" + `|\[[^\]]*\]))?)\s+(?:AS\s+)?([A-Za-z_][A-Za-z0-9_$]*)`)
)

// sqlCompletions returns the completion items for the SQL editor of connID at
// offset, using the buffer text for context (table aliases and FROM/JOIN
// targets). The editor filters the list by the word being typed.
func (a *App) sqlCompletions(connID, text string, offset int, prefix string) []editor.Completion {
	if offset < 0 || offset > len(text) {
		offset = len(text)
	}
	before := text[:offset]
	conn := a.conns[connID]
	kind := database.SQLite
	if conn != nil {
		kind = databaseKindOf(conn.cfg)
	}
	quoteName := func(name string) string {
		if isPlainSQLWord(name) {
			return name
		}
		return kind.QuoteIdent(name)
	}
	tableByName := func(name string) *database.Table {
		if conn == nil {
			return nil
		}
		name = strings.TrimSpace(name)
		// Strip quotes around each part.
		parts := strings.Split(name, ".")
		for i := range parts {
			parts[i] = unquoteSQLWord(strings.TrimSpace(parts[i]))
		}
		wantNS, wantTable := "", parts[len(parts)-1]
		if len(parts) >= 2 {
			wantNS = parts[len(parts)-2]
		}
		var fallback *database.Table
		for _, ns := range conn.namespaces {
			for _, t := range ns.Tables {
				if strings.EqualFold(t.Name, wantTable) {
					if wantNS == "" || strings.EqualFold(ns.Name, wantNS) {
						return t
					}
					if fallback == nil {
						fallback = t
					}
				}
			}
		}
		return fallback
	}
	columnItem := func(c database.Column) editor.Completion {
		detail := c.Type
		if detail == "" {
			detail = "column"
		}
		if c.PrimaryKey {
			detail = "PK · " + detail
		}
		return editor.Completion{Label: c.Name, Insert: quoteName(c.Name), Detail: detail, Kind: editor.CompletionField, Documentation: c.Comment}
	}
	tableItem := func(t *database.Table) editor.Completion {
		kindLabel := "table"
		if t.IsView {
			kindLabel = "view"
		}
		return editor.Completion{Label: t.Name, Insert: quoteName(t.Name), Detail: kindLabel + " · " + t.Namespace, Kind: editor.CompletionText}
	}

	// Column completion after "table." or "alias.".
	if m := reDotBeforeCaret.FindStringSubmatch(before); m != nil && strings.TrimSpace(prefix) == "" {
		target := unquoteSQLWord(m[1])
		var table *database.Table
		if conn != nil {
			// An alias takes precedence over a table of the same name.
			for _, am := range reAlias.FindAllStringSubmatch(text, -1) {
				if strings.EqualFold(am[2], target) {
					table = tableByName(am[1])
					break
				}
			}
			if table == nil {
				table = tableByName(target)
			}
		}
		if table == nil {
			return nil
		}
		items := make([]editor.Completion, 0, len(table.Columns))
		for _, c := range table.Columns {
			items = append(items, columnItem(c))
		}
		return items
	}

	seen := map[string]bool{}
	var items []editor.Completion
	add := func(it editor.Completion) {
		key := strings.ToLower(it.Label)
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		items = append(items, it)
	}

	// Columns of tables referenced in the statement come first.
	var referenced []*database.Table
	for _, m := range reFromTarget.FindAllStringSubmatch(text, -1) {
		if t := tableByName(m[1]); t != nil {
			dup := false
			for _, r := range referenced {
				if r == t {
					dup = true
					break
				}
			}
			if !dup {
				referenced = append(referenced, t)
			}
		}
	}
	for _, t := range referenced {
		for _, c := range t.Columns {
			add(columnItem(c))
		}
	}
	// Tables and views from the connection's schema.
	if conn != nil {
		for _, ns := range conn.namespaces {
			for _, t := range ns.Tables {
				add(tableItem(t))
			}
		}
	}
	// Functions and keywords.
	for _, fn := range sqlFunctions {
		it := editor.Completion{Label: fn, Insert: fn + "()", Detail: "function", Kind: editor.CompletionFunction}
		if sn, err := editor.ParseSnippet(fn + "($0)"); err == nil {
			it.Snippet = sn
		}
		add(it)
	}
	for _, kw := range sqlutil.Keywords() {
		add(editor.Completion{Label: kw, Insert: kw, Detail: "keyword", Kind: editor.CompletionKeyword})
	}
	return items
}

func isPlainSQLWord(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || (i > 0 && c >= '0' && c <= '9') {
			continue
		}
		return false
	}
	return true
}

func unquoteSQLWord(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 {
		switch {
		case s[0] == '"' && s[len(s)-1] == '"':
			return strings.ReplaceAll(s[1:len(s)-1], `""`, `"`)
		case s[0] == '`' && s[len(s)-1] == '`':
			return strings.ReplaceAll(s[1:len(s)-1], "``", "`")
		case s[0] == '[' && s[len(s)-1] == ']':
			return strings.ReplaceAll(s[1:len(s)-1], "]]", "]")
		}
	}
	return s
}
