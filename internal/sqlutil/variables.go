package sqlutil

import "strings"

// FindPlaceholders returns unique {{name}} variables in script order, ignoring
// placeholders inside quoted strings and comments.
func FindPlaceholders(script string, d Dialect) []string {
	var out []string
	seen := map[string]bool{}
	i, n := 0, len(script)
	for i < n {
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
		case c == '{' && i+1 < n && script[i+1] == '{':
			end := strings.Index(script[i+2:], "}}")
			if end >= 0 {
				name := strings.TrimSpace(script[i+2 : i+2+end])
				if validPlaceholder(name) {
					if !seen[name] {
						seen[name] = true
						out = append(out, name)
					}
					i += 2 + end + 2
					continue
				}
			}
			i++
		default:
			i++
		}
	}
	return out
}

func validPlaceholder(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || i > 0 && r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// ReplacePlaceholders replaces each {{name}} outside quoted strings/comments
// with the value supplied by lookup. If lookup returns ok=false the original
// placeholder is kept.
func ReplacePlaceholders(script string, d Dialect, lookup func(name string) (string, bool)) string {
	var b strings.Builder
	i, n := 0, len(script)
	for i < n {
		c := script[i]
		switch {
		case c == '\'':
			backslash := d == MySQL || (i > 0 && (script[i-1] == 'E' || script[i-1] == 'e') && (i < 2 || !isIdent(script[i-2])))
			j := skipQuoted(script, i, '\'', backslash)
			b.WriteString(script[i:j])
			i = j
		case c == '"':
			j := skipQuoted(script, i, '"', d == MySQL)
			b.WriteString(script[i:j])
			i = j
		case c == '`' && d == MySQL:
			j := skipQuoted(script, i, '`', false)
			b.WriteString(script[i:j])
			i = j
		case c == '[' && d == TSQL:
			j := skipBracketIdent(script, i)
			b.WriteString(script[i:j])
			i = j
		case c == '-' && i+1 < n && script[i+1] == '-' && (d != MySQL || i+2 >= n || isSpace(script[i+2])):
			j := skipLine(script, i)
			b.WriteString(script[i:j])
			i = j
		case c == '#' && d == MySQL:
			j := skipLine(script, i)
			b.WriteString(script[i:j])
			i = j
		case c == '/' && i+1 < n && script[i+1] == '*':
			j := skipBlock(script, i, d == Postgres)
			b.WriteString(script[i:j])
			i = j
		case c == '$' && (d == Postgres || d == SQLite):
			if j, ok := skipDollar(script, i); ok {
				b.WriteString(script[i:j])
				i = j
			} else {
				b.WriteByte(c)
				i++
			}
		case c == '{' && i+1 < n && script[i+1] == '{':
			end := strings.Index(script[i+2:], "}}")
			if end >= 0 {
				name := strings.TrimSpace(script[i+2 : i+2+end])
				if validPlaceholder(name) {
					if val, ok := lookup(name); ok {
						b.WriteString(val)
					} else {
						b.WriteString(script[i : i+2+end+2])
					}
					i += 2 + end + 2
					continue
				}
			}
			b.WriteByte(c)
			i++
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String()
}
