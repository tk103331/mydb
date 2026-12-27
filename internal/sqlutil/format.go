package sqlutil

import (
	"sort"
	"strings"
)

// sqlKeywords are uppercased by Format when they appear as bare words.
var sqlKeywords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`
		SELECT FROM WHERE AND OR NOT NULL IS IN LIKE ILIKE BETWEEN EXISTS CASE WHEN THEN ELSE END
		AS ON USING JOIN LEFT RIGHT INNER OUTER FULL CROSS NATURAL UNION ALL DISTINCT GROUP ORDER
		BY HAVING LIMIT OFFSET INSERT INTO VALUES UPDATE SET DELETE CREATE TABLE VIEW INDEX UNIQUE
		TEMP TEMPORARY IF REPLACE ALTER ADD COLUMN DROP TRUNCATE PRIMARY KEY FOREIGN REFERENCES
		CONSTRAINT DEFAULT AUTO_INCREMENT AUTOINCREMENT GENERATED ALWAYS STORED VIRTUAL IDENTITY
		SEQUENCE TRIGGER BEGIN COMMIT ROLLBACK TRANSACTION EXPLAIN ANALYZE WITH RECURSIVE RETURNING
		ASC DESC NULLS FIRST LAST CAST INTEGER INT BIGINT SMALLINT TINYINT MEDIUMINT TEXT VARCHAR CHAR
		BOOLEAN BOOL DATE TIMESTAMP DATETIME TIME NUMERIC DECIMAL REAL DOUBLE FLOAT BLOB BYTEA JSON
		JSONB UUID SERIAL BIGSERIAL ENGINE CHARSET COLLATE OVER PARTITION WINDOW LATERAL CONFLICT DO
		NOTHING CASCADE RESTRICT GRANT REVOKE TO DATABASE SCHEMA UNSIGNED ZEROFILL COMMENT TRUE FALSE
		INTERVAL EXTRACT MERGE MATCHED TOP ARRAY ENUM SETOF REGCLASS MATERIALIZED OWNER
		RENAME MODIFY CHANGE AFTER BEFORE EACH ROW STATEMENT FOR LANGUAGE FUNCTION PROCEDURE RETURNS
	`) {
		sqlKeywords[w] = true
	}
}

// clauseBreakers start a new line at the top level of a statement.
var clauseBreakers = map[string]bool{
	"SELECT": true, "FROM": true, "WHERE": true, "GROUP": true, "ORDER": true, "HAVING": true,
	"LIMIT": true, "OFFSET": true, "SET": true, "VALUES": true, "RETURNING": true, "WINDOW": true,
	"UNION": true, "EXCEPT": true, "INTERSECT": true, "INSERT": true, "UPDATE": true, "DELETE": true,
	"CREATE": true, "ALTER": true, "DROP": true, "TRUNCATE": true, "REPLACE": true, "EXPLAIN": true,
}

var joinModifiers = map[string]bool{
	"LEFT": true, "RIGHT": true, "INNER": true, "OUTER": true, "FULL": true, "CROSS": true, "NATURAL": true,
}

var spaceBeforeParen = map[string]bool{
	"IN": true, "VALUES": true, "ON": true, "AS": true, "USING": true, "EXISTS": true, "AND": true,
	"OR": true, "NOT": true, "SELECT": true, "FROM": true, "WHERE": true, "JOIN": true, "WHEN": true,
	"THEN": true, "ELSE": true, "BY": true, "SET": true, "HAVING": true, "LIMIT": true, "RETURNING": true,
	"TABLE": true, "REFERENCES": true, "UNIQUE": true, "PRIMARY": true, "KEY": true, "CHECK": true,
	"DEFAULT": true, "INTO": true, "OVER": true, "PARTITION": true, "WINDOW": true, "LATERAL": true,
}

type fmtToken struct {
	kind byte // w word/number, s string, q quoted identifier, c comment, p punctuation/operator
	text string
}

// Format pretty-prints a SQL script: keywords are uppercased, each top-level
// clause starts on its own line, JOIN ... ON and AND/OR conditions are
// indented, and column lists of CREATE/ALTER TABLE get one column per line.
// Strings, quoted identifiers, comments and dollar-quoted bodies are kept
// verbatim. It is a layout pass only and never changes the meaning of the SQL.
func Format(script string, d Dialect) string {
	f := &sqlFormatter{toks: lexForFormat(script, d), dialect: d}
	return f.run()
}

type sqlFormatter struct {
	toks    []fmtToken
	dialect Dialect
	out     strings.Builder
}

func (f *sqlFormatter) run() string {
	toks := f.toks
	depth := 0
	createList := false
	inCreate, inInsert := false, false
	sawJoin := false
	started := false
	for i := 0; i < len(toks); i++ {
		tok := toks[i]
		up := strings.ToUpper(tok.text)
		prev := fmtToken{}
		prevPrev := fmtToken{}
		if i > 0 {
			prev = toks[i-1]
		}
		if i > 1 {
			prevPrev = toks[i-2]
		}
		prevUp := strings.ToUpper(prev.text)
		_ = prevPrev
		switch tok.kind {
		case 'c':
			if strings.HasPrefix(tok.text, "--") || strings.HasPrefix(tok.text, "#") {
				if f.out.Len() > 0 && !f.atLineStart() {
					f.nl("")
				}
				f.out.WriteString(strings.TrimRight(tok.text, " \t"))
				f.nl("")
			} else {
				f.sp()
				f.out.WriteString(tok.text)
				f.sp()
			}
			continue
		case 'p':
			switch tok.text {
			case "(":
				space := false
				if prev.kind == 'w' {
					if inCreate || inInsert {
						if depth == 0 && !sqlKeywords[prevUp] {
							space = true
						}
					}
					if spaceBeforeParen[prevUp] {
						space = true
					}
				}
				if space {
					f.sp()
				}
				f.out.WriteString("(")
				depth++
				if inCreate && depth == 1 {
					createList = true
					f.nl("  ")
				}
				continue
			case ")":
				f.trimSpaces()
				if createList && depth == 1 {
					f.nl("")
					createList = false
				}
				f.out.WriteString(")")
				depth--
				continue
			case ",":
				f.trimSpaces()
				f.out.WriteString(",")
				if createList && depth == 1 {
					f.nl("  ")
				} else {
					f.sp()
				}
				continue
			case ";":
				f.trimSpaces()
				f.out.WriteString(";")
				f.nl("")
				f.nl("")
				depth, createList, inCreate, inInsert, sawJoin, started = 0, false, false, false, false, false
				continue
			case ".", "::":
				f.trimSpaces()
				f.out.WriteString(tok.text)
				continue
			}
			// Operators: unary + - ~ after an operator or opening paren stay tight.
			unary := (tok.text == "-" || tok.text == "+" || tok.text == "~") &&
				(prev.kind == 0 || prev.kind == 'p' && prev.text != ")" || (prev.kind == 'w' && sqlKeywords[prevUp] && prevUp != "NULL" && prevUp != "TRUE" && prevUp != "FALSE"))
			if unary {
				if prev.kind == 'p' && prev.text != "(" {
					f.sp()
				}
				f.out.WriteString(tok.text)
				continue
			}
			f.sp()
			f.out.WriteString(tok.text)
			f.sp()
			continue
		}
		// Words, numbers, strings and quoted identifiers. A word after a dot
		// is always a column or field name, even if it matches a keyword
		// (for example flags.on).
		afterDot := prev.kind == 'p' && prev.text == "."
		if tok.kind == 'w' && sqlKeywords[up] && !afterDot {
			if depth == 0 {
				switch {
				case up == "SELECT":
					if started {
						f.nl("")
					}
					sawJoin = false
				case up == "FROM" || up == "WHERE" || up == "GROUP" || up == "ORDER" || up == "HAVING" ||
					up == "LIMIT" || up == "OFFSET" || up == "SET" || up == "VALUES" || up == "RETURNING" ||
					up == "WINDOW" || up == "UNION" || up == "EXCEPT" || up == "INTERSECT":
					if (up == "GROUP" || up == "ORDER") && !nextWordIs(toks, i, "BY") {
						f.sp()
						break
					}
					f.nl("")
					sawJoin = false
				case up == "ON":
					if sawJoin {
						f.nl("  ")
					} else {
						f.sp()
					}
				case up == "JOIN":
					if !joinModifiers[prevUp] {
						f.nl("")
					} else {
						f.sp()
					}
					sawJoin = true
				case joinModifiers[up]:
					if nextJoinWord(toks, i) {
						f.nl("")
					} else {
						f.sp()
					}
				case up == "AND" || up == "OR":
					f.nl("  ")
				case clauseBreakers[up]:
					if started {
						f.nl("")
					}
					sawJoin = false
					inCreate = (up == "CREATE" || up == "ALTER") && nextIsTableDDL(toks, i)
					inInsert = up == "INSERT"
				default:
					f.sp()
				}
			} else {
				f.sp()
			}
			if up == "TABLE" && depth == 0 && (inCreate || inInsert) {
				// CREATE TABLE ... keeps inCreate; INSERT INTO ... keeps inInsert.
				if inInsert {
					// INSERT INTO is not a column list at depth 0 unless a
					// parenthesized column list follows; handle both.
				}
			}
			if up == "CREATE" || up == "ALTER" || up == "INSERT" || up == "UPDATE" || up == "DELETE" ||
				up == "DROP" || up == "TRUNCATE" || up == "REPLACE" || up == "EXPLAIN" {
				started = true
			}
			f.out.WriteString(up)
			continue
		}
		// Non-keyword word or literal.
		if depth == 0 {
			if tok.kind == 'w' && !started {
				started = true
			}
			f.sp()
		} else {
			f.sp()
		}
		f.out.WriteString(tok.text)
	}
	// Tidy: trim trailing whitespace per line, collapse 3+ newlines to two.
	lines := strings.Split(f.out.String(), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t")
	}
	out := strings.Join(lines, "\n")
	for strings.Contains(out, "\n\n\n") {
		out = strings.ReplaceAll(out, "\n\n\n", "\n\n")
	}
	out = strings.TrimSpace(out)
	if out != "" {
		out += "\n"
	}
	return out
}

func (f *sqlFormatter) atLineStart() bool {
	s := f.out.String()
	if s == "" {
		return true
	}
	return s[len(s)-1] == '\n'
}

// sp adds a single space unless the output already ends in whitespace or an
// opening parenthesis/bracket.
func (f *sqlFormatter) sp() {
	s := f.out.String()
	if s == "" {
		return
	}
	last := s[len(s)-1]
	if last == ' ' || last == '\n' || last == '\t' || last == '(' || last == '[' || last == '.' {
		return
	}
	f.out.WriteByte(' ')
}

// nl ends the current line (if any) and starts a new one with indent.
func (f *sqlFormatter) nl(indent string) {
	f.trimSpaces()
	s := f.out.String()
	if s == "" {
		return
	}
	if strings.HasSuffix(s, "\n\n") {
		// Previous semicolon already left a blank line: do not add more.
		if indent != "" {
			f.out.WriteString(indent)
		}
		return
	}
	if !strings.HasSuffix(s, "\n") {
		f.out.WriteByte('\n')
	}
	if indent != "" {
		f.out.WriteString(indent)
	}
}

func (f *sqlFormatter) trimSpaces() {
	s := f.out.String()
	t := strings.TrimRight(s, " \t")
	if len(t) != len(s) {
		f.out.Reset()
		f.out.WriteString(t)
	}
}

func nextWordIs(toks []fmtToken, i int, word string) bool {
	for j := i + 1; j < len(toks); j++ {
		if toks[j].kind == 'c' {
			continue
		}
		return toks[j].kind == 'w' && strings.EqualFold(toks[j].text, word)
	}
	return false
}

// nextIsTableDDL reports whether the words after i name a TABLE (possibly
// preceded by TEMP or TEMPORARY), as in CREATE TABLE or ALTER TABLE.
func nextIsTableDDL(toks []fmtToken, i int) bool {
	seen := 0
	for j := i + 1; j < len(toks) && seen < 2; j++ {
		if toks[j].kind == 'c' {
			continue
		}
		if toks[j].kind != 'w' {
			return false
		}
		up := strings.ToUpper(toks[j].text)
		switch up {
		case "TEMP", "TEMPORARY":
			seen++
			continue
		case "TABLE":
			return true
		}
		return false
	}
	return false
}

func nextJoinWord(toks []fmtToken, i int) bool {
	for j := i + 1; j < len(toks); j++ {
		if toks[j].kind == 'c' {
			continue
		}
		up := strings.ToUpper(toks[j].text)
		if joinModifiers[up] || up == "OUTER" {
			continue
		}
		return up == "JOIN"
	}
	return false
}

// lexForFormat splits script into tokens without discarding anything except
// whitespace.
func lexForFormat(script string, d Dialect) []fmtToken {
	var out []fmtToken
	n := len(script)
	i := 0
	for i < n {
		c := script[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			i++
		case c == '-' && i+1 < n && script[i+1] == '-' && (d != MySQL || i+2 >= n || isSpace(script[i+2])):
			start := i
			i = skipLine(script, i)
			out = append(out, fmtToken{kind: 'c', text: script[start:i]})
		case c == '#' && d == MySQL:
			start := i
			i = skipLine(script, i)
			out = append(out, fmtToken{kind: 'c', text: script[start:i]})
		case c == '/' && i+1 < n && script[i+1] == '*':
			start := i
			i = skipBlock(script, i, d == Postgres)
			out = append(out, fmtToken{kind: 'c', text: script[start:i]})
		case c == '\'':
			start := i
			backslash := d == MySQL || (i > 0 && (script[i-1] == 'E' || script[i-1] == 'e') && (i < 2 || !isIdent(script[i-2])))
			i = skipQuoted(script, i, '\'', backslash)
			out = append(out, fmtToken{kind: 's', text: script[start:i]})
		case c == '"' || c == '`':
			start := i
			i = skipQuoted(script, i, c, c == '"' && d == MySQL)
			out = append(out, fmtToken{kind: 'q', text: script[start:i]})
		case c == '[' && d == TSQL:
			start := i
			i = skipBracketIdent(script, i)
			out = append(out, fmtToken{kind: 'q', text: script[start:i]})
		case c == '$' && (d == Postgres || d == SQLite):
			if end, ok := skipDollar(script, i); ok {
				out = append(out, fmtToken{kind: 's', text: script[i:end]})
				i = end
			} else {
				out = append(out, fmtToken{kind: 'p', text: "$"})
				i++
			}
		case (c == 'E' || c == 'e' || c == 'B' || c == 'b' || c == 'X' || c == 'x' || c == 'N' || c == 'n') &&
			i+1 < n && script[i+1] == '\'':
			start := i
			backslash := d == MySQL || c == 'E' || c == 'e'
			i = skipQuoted(script, i+1, '\'', backslash)
			out = append(out, fmtToken{kind: 's', text: script[start:i]})
		case isIdent(c) || c >= 0x80:
			start := i
			i++
			for i < n && (isIdent(script[i]) || script[i] >= 0x80) {
				i++
			}
			out = append(out, fmtToken{kind: 'w', text: script[start:i]})
		case c >= '0' && c <= '9':
			start := i
			for i < n && ((script[i] >= '0' && script[i] <= '9') || script[i] == '.') {
				i++
			}
			if i < n && (script[i] == 'e' || script[i] == 'E') {
				i++
				if i < n && (script[i] == '+' || script[i] == '-') {
					i++
				}
				for i < n && script[i] >= '0' && script[i] <= '9' {
					i++
				}
			}
			out = append(out, fmtToken{kind: 'w', text: script[start:i]})
		default:
			// Multi-character operators.
			if i+1 < n {
				two := script[i : i+2]
				switch two {
				case "<>", "!=", "<=", ">=", "||", "::", "->", ":=":
					out = append(out, fmtToken{kind: 'p', text: two})
					i += 2
					continue
				}
			}
			if i+2 < n && script[i:i+3] == "->>" {
				out = append(out, fmtToken{kind: 'p', text: "->>"})
				i += 3
				continue
			}
			out = append(out, fmtToken{kind: 'p', text: script[i : i+1]})
			i++
		}
	}
	return out
}

// Keywords returns the SQL keywords the formatter knows, sorted, for editors
// that offer keyword completions.
func Keywords() []string {
	out := make([]string, 0, len(sqlKeywords))
	for k := range sqlKeywords {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
