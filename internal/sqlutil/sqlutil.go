// Package sqlutil splits SQL scripts into statements and inspects what a
// statement does, without a database server. It understands the lexical rules
// of SQLite, MySQL and PostgreSQL that matter for finding semicolons:
// quoted strings and identifiers, line and block comments, backslash escapes
// and PostgreSQL dollar-quoted strings.
package sqlutil

import (
	"strings"
	"unicode"
)

// Dialect names the SQL lexer to use: "sqlite", "mysql" or "postgres".
type Dialect string

const (
	SQLite   Dialect = "sqlite"
	MySQL    Dialect = "mysql"
	Postgres Dialect = "postgres"
	TSQL     Dialect = "tsql"
)

// Span is one statement of a script with its byte range in the script,
// trimmed of surrounding whitespace and the terminating semicolon.
type Span struct {
	Start, End int
	Text       string
}

// Spans splits script into statements like Split, keeping each statement's
// byte offsets so a caret position can be mapped back to its statement.
func Spans(script string, d Dialect) []Span {
	var out []Span
	start, i, n := 0, 0, len(script)
	delimiter := ";"
	// Trigger/routine bodies (CREATE TRIGGER ... BEGIN ... END, and MySQL
	// CASE ... END) hold semicolons that do not end the statement.
	sawCreate, isTrigger := false, false
	wordCount, blockDepth := 0, 0
	resetTrigger := func() {
		sawCreate, isTrigger = false, false
		wordCount, blockDepth = 0, 0
	}
	emit := func(end int) {
		raw := script[start:end]
		lead := len(raw) - len(strings.TrimLeft(raw, " \t\r\n"))
		trail := len(raw) - len(strings.TrimRight(raw, " \t\r\n"))
		st, en := start+lead, end-trail
		if st < en && HasCode(script[st:en], d) {
			out = append(out, Span{Start: st, End: en, Text: script[st:en]})
		}
	}
	for i < n {
		// MySQL scripts may switch the statement delimiter with a
		// DELIMITER line, for example before a stored procedure or trigger.
		if d == MySQL && delimiter != ";" && strings.HasPrefix(script[i:], delimiter) {
			emit(i)
			resetTrigger()
			i += len(delimiter)
			start = i
			continue
		}
		if d == MySQL && (i == 0 || script[i-1] == '\n') {
			j := i
			for j < n && (script[j] == ' ' || script[j] == '\t') {
				j++
			}
			if j+9 <= n && strings.EqualFold(script[j:j+9], "DELIMITER") && (j+9 == n || isSpace(script[j+9])) {
				if i > start {
					emit(i)
				}
				lineEnd := strings.IndexByte(script[j:], '\n')
				if lineEnd < 0 {
					lineEnd = n
				} else {
					lineEnd += j
				}
				next := strings.TrimSpace(script[j+9 : lineEnd])
				if next == "" {
					next = ";"
				}
				delimiter = next
				resetTrigger()
				i = lineEnd
				if i < n && script[i] == '\n' {
					i++
				}
				start = i
				continue
			}
		}
		c := script[i]
		switch {
		case c == '\'':
			backslash := d == MySQL || (i > 0 && (script[i-1] == 'E' || script[i-1] == 'e') && (i < 2 || !isIdent(script[i-2])))
			i = skipQuoted(script, i, '\'', backslash)
		case c == '"':
			i = skipQuoted(script, i, '"', d == MySQL)
		case c == '`' && d == MySQL:
			i = skipQuoted(script, i, '`', false)
		case c == '[' && d == TSQL:
			i = skipBracketIdent(script, i)
		case c == '-' && i+1 < n && script[i+1] == '-' && (d != MySQL || i+2 >= n || isSpace(script[i+2])):
			i = skipLine(script, i)
		case c == '#' && d == MySQL:
			i = skipLine(script, i)
		case c == '/' && i+1 < n && script[i+1] == '*':
			i = skipBlock(script, i, d == Postgres)
		case c == '$' && (d == Postgres || d == SQLite):
			if end, ok := skipDollar(script, i); ok {
				i = end
			} else {
				i++
			}
		case c == ';' && delimiter == ";":
			if isTrigger && blockDepth > 0 {
				i++
				continue
			}
			emit(i)
			resetTrigger()
			i++
			start = i
		case isIdent(c) || c >= 0x80:
			j := i + 1
			for j < n && (isIdent(script[j]) || script[j] >= 0x80) {
				j++
			}
			w := strings.ToUpper(script[i:j])
			wordCount++
			if !isTrigger && wordCount <= 8 {
				switch {
				case w == "CREATE":
					sawCreate = true
				case (w == "TRIGGER" || w == "PROCEDURE" || w == "FUNCTION" || w == "EVENT") && sawCreate:
					isTrigger = true
				}
			}
			if isTrigger {
				switch w {
				case "BEGIN", "CASE":
					blockDepth++
				case "END":
					if blockDepth > 0 {
						blockDepth--
					}
				}
			}
			i = j
		default:
			i++
		}
	}
	emit(n)
	return out
}

// Split returns the executable statements of script, trimmed and without
// their terminating semicolons. Empty segments and comments alone are left
// out. The text of each statement is preserved as written, so it can be
// shown in history or sent to a server unchanged.
func Split(script string, d Dialect) []string {
	spans := Spans(script, d)
	if len(spans) == 0 {
		return nil
	}
	out := make([]string, len(spans))
	for i, sp := range spans {
		out[i] = sp.Text
	}
	return out
}

// StatementAt returns the statement containing offset (a byte offset into
// script). A caret in the whitespace or semicolons just after a statement
// belongs to that statement; before the first statement it belongs to the
// first one. It returns false when there is no statement near offset.
func StatementAt(script string, offset int, d Dialect) (Span, bool) {
	spans := Spans(script, d)
	if len(spans) == 0 {
		return Span{}, false
	}
	if offset < 0 {
		offset = 0
	}
	if offset > len(script) {
		offset = len(script)
	}
	for _, sp := range spans {
		if offset >= sp.Start && offset <= sp.End {
			return sp, true
		}
	}
	gapClean := func(a, b int) bool {
		if a > b {
			a, b = b, a
		}
		if a < 0 || b > len(script) {
			return false
		}
		return strings.Trim(script[a:b], " \t\r\n;") == ""
	}
	// Prefer the statement just before the caret.
	var prev *Span
	var next *Span
	for i := range spans {
		sp := &spans[i]
		if sp.End < offset {
			prev = sp
		}
		if sp.Start > offset && next == nil {
			next = sp
		}
	}
	if prev != nil && gapClean(prev.End, offset) {
		return *prev, true
	}
	if next != nil && gapClean(offset, next.Start) {
		return *next, true
	}
	return Span{}, false
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v'
}

func isIdent(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

func skipQuoted(s string, i int, quote byte, backslash bool) int {
	n := len(s)
	i++
	for i < n {
		c := s[i]
		if backslash && c == '\\' && i+1 < n {
			i += 2
			continue
		}
		if c == quote {
			if i+1 < n && s[i+1] == quote {
				i += 2
				continue
			}
			return i + 1
		}
		i++
	}
	return n
}

func skipLine(s string, i int) int {
	for i < len(s) && s[i] != '\n' {
		i++
	}
	return i
}

// skipBlock skips a block comment; PostgreSQL comments nest.
func skipBlock(s string, i int, nested bool) int {
	n := len(s)
	depth := 0
	for i < n {
		if s[i] == '/' && i+1 < n && s[i+1] == '*' {
			depth++
			i += 2
			continue
		}
		if s[i] == '*' && i+1 < n && s[i+1] == '/' {
			depth--
			i += 2
			if depth == 0 || !nested {
				return i
			}
			continue
		}
		i++
	}
	return n
}

// skipDollar skips a PostgreSQL dollar-quoted string starting at s[i] == '$'.
func skipDollar(s string, i int) (int, bool) {
	n := len(s)
	j := i + 1
	for j < n && (s[j] == '_' || s[j] >= 'a' && s[j] <= 'z' || s[j] >= 'A' && s[j] <= 'Z' || j > i+1 && s[j] >= '0' && s[j] <= '9' || s[j] >= 0x80) {
		j++
	}
	if j >= n || s[j] != '$' {
		return i + 1, false
	}
	tag := s[i : j+1]
	if end := strings.Index(s[j+1:], tag); end >= 0 {
		return j + 1 + end + len(tag), true
	}
	return n, true
}

// HasCode reports whether a statement holds anything besides whitespace and
// comments.
func HasCode(stmt string, d Dialect) bool {
	words := TopLevelWords(stmt, d)
	return len(words) > 0
}

// FirstWord returns the first keyword of stmt in upper case, or "".
func FirstWord(stmt string, d Dialect) string {
	words := topWords(stmt, d, false)
	if len(words) == 0 {
		return ""
	}
	return words[0]
}

// TopLevelWords returns the bare words of stmt at parenthesis depth zero, in
// upper case, skipping quoted text and comments.
func TopLevelWords(stmt string, d Dialect) []string {
	return topWords(stmt, d, false)
}

// topWords scans bare words; when all is true it returns words at any depth.
func topWords(stmt string, d Dialect, all bool) []string {
	var out []string
	i, n := 0, len(stmt)
	depth := 0
	for i < n {
		c := stmt[i]
		switch {
		case isSpace(c):
			i++
		case c == '\'':
			backslash := d == MySQL || (i > 0 && (stmt[i-1] == 'E' || stmt[i-1] == 'e') && (i < 2 || !isIdent(stmt[i-2])))
			i = skipQuoted(stmt, i, '\'', backslash)
		case c == '"':
			i = skipQuoted(stmt, i, '"', d == MySQL)
		case c == '`':
			if d == MySQL {
				i = skipQuoted(stmt, i, '`', false)
			} else {
				i++
			}
		case c == '[' && d == SQLite:
			// SQLite bracket-quoted identifier.
			for i < n && stmt[i] != ']' {
				i++
			}
			if i < n {
				i++
			}
		case c == '-' && i+1 < n && stmt[i+1] == '-' && (d != MySQL || i+2 >= n || isSpace(stmt[i+2])):
			i = skipLine(stmt, i)
		case c == '#' && d == MySQL:
			i = skipLine(stmt, i)
		case c == '/' && i+1 < n && stmt[i+1] == '*':
			i = skipBlock(stmt, i, d == Postgres)
		case c == '$' && (d == Postgres || d == SQLite):
			if end, ok := skipDollar(stmt, i); ok {
				i = end
			} else {
				i++
			}
		case c == '(':
			depth++
			i++
		case c == ')':
			if depth > 0 {
				depth--
			}
			i++
		case isWordStart(c):
			j := i + 1
			for j < n && isWordPart(stmt[j]) {
				j++
			}
			if all || depth == 0 {
				out = append(out, strings.ToUpper(stmt[i:j]))
			}
			i = j
		default:
			i++
		}
	}
	return out
}

func isWordStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

func isWordPart(c byte) bool {
	return isWordStart(c) || c >= '0' && c <= '9' || c == '$'
}

// Info describes what a statement does, enough to run it the right way and to
// warn before a statement changes data without a WHERE clause.
type Info struct {
	// Keyword is the first word of the statement, in upper case.
	Keyword string
	// Verb is the statement's main verb: Keyword, or for WITH the verb the
	// common table expressions are used by (SELECT, INSERT, UPDATE, ...).
	Verb string
	// ReturnsRows is true when the statement produces a result set.
	ReturnsRows bool
	// HasReturning is true when an INSERT, UPDATE or DELETE has a top-level
	// RETURNING clause.
	HasReturning bool
	// HasWhere is true when a top-level WHERE appears.
	HasWhere bool
	// Destructive is true for DDL that removes objects, and for DELETE,
	// UPDATE or TRUNCATE that removes or rewrites rows without limiting them
	// with WHERE. The UI asks before running one.
	Destructive bool
}

// Analyze inspects stmt for d.
func Analyze(stmt string, d Dialect) Info {
	words := TopLevelWords(stmt, d)
	var info Info
	if len(words) == 0 {
		return info
	}
	info.Keyword = words[0]
	info.Verb = info.Keyword
	if info.Keyword == "WITH" {
		for _, w := range words[1:] {
			switch w {
			case "SELECT", "INSERT", "UPDATE", "DELETE", "MERGE", "VALUES", "TABLE":
				info.Verb = w
			}
			if info.Verb != "WITH" {
				break
			}
		}
	}
	for _, w := range words {
		switch w {
		case "RETURNING":
			info.HasReturning = true
		case "WHERE":
			info.HasWhere = true
		}
	}
	switch info.Verb {
	case "SELECT", "SHOW", "DESCRIBE", "DESC", "EXPLAIN", "PRAGMA", "VALUES", "TABLE", "HELP":
		info.ReturnsRows = true
	case "WITH":
		// WITH without a recognized verb: treat as a query, the common case.
		info.ReturnsRows = true
	case "INSERT", "UPDATE", "DELETE":
		info.ReturnsRows = info.HasReturning
	}
	switch info.Verb {
	case "DROP", "TRUNCATE":
		info.Destructive = true
	case "DELETE", "UPDATE":
		info.Destructive = !info.HasWhere
	}
	return info
}

// ReadOnly is a conservative client-side guard. Database grants are still
// required for untrusted SQL (in particular, functions can have side effects).
func ReadOnly(script string, d Dialect) bool {
	if strings.Contains(script, "/*!") || strings.Contains(strings.ToUpper(script), "/*M!") {
		return false
	}
	stmts := Split(script, d)
	for _, stmt := range stmts {
		switch Analyze(stmt, d).Verb {
		case "SELECT", "SHOW", "DESC", "DESCRIBE", "VALUES", "TABLE":
		default:
			return false
		}
		for _, w := range topWords(stmt, d, true) {
			switch w {
			case "INSERT", "UPDATE", "DELETE", "DROP", "CREATE", "ALTER", "TRUNCATE", "REPLACE", "MERGE", "INTO", "LOCK", "UNLOCK", "CALL", "EXEC", "EXECUTE", "COPY", "ATTACH", "DETACH", "PRAGMA", "SET", "NEXTVAL", "SETVAL", "LOAD_EXTENSION", "OUTFILE", "DUMPFILE":
				return false
			}
		}
	}
	return len(stmts) > 0
}

// HasWord reports whether stmt has the given bare word at any depth.
func HasWord(stmt string, d Dialect, word string) bool {
	for _, w := range topWords(stmt, d, true) {
		if w == word {
			return true
		}
	}
	return false
}

// IdentQuote quotes an identifier for d, doubling embedded quote characters.
func IdentQuote(name string, d Dialect) string {
	if d == MySQL {
		return "`" + strings.ReplaceAll(name, "`", "``") + "`"
	}
	if d == TSQL {
		return "[" + strings.ReplaceAll(name, "]", "]]") + "]"
	}
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// skipBracketIdent skips a T-SQL [bracketed identifier], where ]] escapes ].
func skipBracketIdent(s string, i int) int {
	n := len(s)
	i++
	for i < n {
		if s[i] == ']' {
			if i+1 < n && s[i+1] == ']' {
				i += 2
				continue
			}
			return i + 1
		}
		i++
	}
	return n
}

// IsBlank reports whether r is whitespace or punctuation that can end a word.
func IsBlank(r rune) bool { return unicode.IsSpace(r) }
