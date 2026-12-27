package database

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// ParseRedisCommandLine splits one command line into arguments the way
// redis-cli does: spaces separate arguments, single and double quotes keep
// them together, and backslash escapes are understood inside double quotes
// and outside quotes (\n, \r, \t, \\ and \").
func ParseRedisCommandLine(line string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inSingle, inDouble, escaped, hasToken := false, false, false, false
	flush := func() {
		args = append(args, cur.String())
		cur.Reset()
		hasToken = false
	}
	for _, r := range line {
		if escaped {
			switch r {
			case 'n':
				cur.WriteRune('\n')
			case 'r':
				cur.WriteRune('\r')
			case 't':
				cur.WriteRune('\t')
			default:
				cur.WriteRune(r)
			}
			escaped = false
			hasToken = true
			continue
		}
		if inSingle {
			if r == '\'' {
				inSingle = false
			} else {
				cur.WriteRune(r)
			}
			continue
		}
		if inDouble {
			switch r {
			case '\\':
				escaped = true
			case '"':
				inDouble = false
			default:
				cur.WriteRune(r)
			}
			continue
		}
		switch r {
		case '\\':
			escaped = true
			hasToken = true
		case '\'':
			inSingle = true
			hasToken = true
		case '"':
			inDouble = true
			hasToken = true
		case ' ', '\t', '\r':
			if cur.Len() > 0 || hasToken {
				flush()
			}
		default:
			cur.WriteRune(r)
			hasToken = true
		}
	}
	if inSingle || inDouble {
		return nil, errors.New("unterminated quote")
	}
	if escaped {
		cur.WriteRune('\\')
	}
	if cur.Len() > 0 || hasToken {
		flush()
	}
	return args, nil
}

// ParseRedisScript parses a console script: one command per line, with
// blank lines and lines starting with # skipped.
func ParseRedisScript(script string) ([][]string, error) {
	var out [][]string
	for i, line := range strings.Split(strings.ReplaceAll(script, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		args, err := ParseRedisCommandLine(trimmed)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		if len(args) > 0 {
			out = append(out, args)
		}
	}
	return out, nil
}

// QuoteRedisCommand joins arguments into a command line that
// ParseRedisCommandLine reads back as the same arguments, quoting arguments
// that contain whitespace, quotes or are empty.
func QuoteRedisCommand(args []string) string {
	parts := make([]string, len(args))
	for i, a := range args {
		if a == "" {
			parts[i] = `""`
			continue
		}
		if strings.ContainsAny(a, " \t\r\n'\"\\") {
			parts[i] = strconv.Quote(a)
		} else {
			parts[i] = a
		}
	}
	return strings.Join(parts, " ")
}

// FormatRedisReply renders a go-redis reply (from Do) for the console: scalar
// values with their type, arrays as numbered lines.
func FormatRedisReply(v any) string {
	return formatRedisReply(v, 0)
}

func formatRedisReply(v any, depth int) string {
	indent := strings.Repeat("  ", depth)
	switch x := v.(type) {
	case nil:
		return "(nil)"
	case string:
		return x
	case []byte:
		return string(x)
	case int64:
		return fmt.Sprintf("(integer) %d", x)
	case int:
		return fmt.Sprintf("(integer) %d", x)
	case bool:
		if x {
			return "(boolean) true"
		}
		return "(boolean) false"
	case float64:
		return "(double) " + strconv.FormatFloat(x, 'g', -1, 64)
	case []any:
		if len(x) == 0 {
			return "(empty array)"
		}
		var lines []string
		for i, item := range x {
			val := formatRedisReply(item, 0)
			valLines := strings.Split(val, "\n")
			lines = append(lines, fmt.Sprintf("%s%d) %s", indent, i+1, valLines[0]))
			for _, l := range valLines[1:] {
				lines = append(lines, indent+"   "+l)
			}
		}
		return strings.Join(lines, "\n")
	case []string:
		if len(x) == 0 {
			return "(empty array)"
		}
		lines := make([]string, len(x))
		for i, item := range x {
			lines[i] = fmt.Sprintf("%s%d) %s", indent, i+1, item)
		}
		return strings.Join(lines, "\n")
	case map[string]string:
		if len(x) == 0 {
			return "(empty array)"
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var lines []string
		for i, k := range keys {
			lines = append(lines, fmt.Sprintf("%s%d) %s", indent, 2*i+1, k))
			lines = append(lines, fmt.Sprintf("%s%d) %s", indent, 2*i+2, x[k]))
		}
		return strings.Join(lines, "\n")
	case map[string]any:
		pairs := make(map[string]any, len(x))
		for k, v := range x {
			pairs[k] = v
		}
		return formatRedisMap(pairs, indent)
	case map[any]any:
		pairs := make(map[string]any, len(x))
		for k, v := range x {
			pairs[fmt.Sprint(k)] = v
		}
		return formatRedisMap(pairs, indent)
	case error:
		return x.Error()
	default:
		return fmt.Sprint(x)
	}
}

// formatRedisMap renders a hash-like reply as alternating field/value lines,
// sorted by field for a stable display.
func formatRedisMap(pairs map[string]any, indent string) string {
	if len(pairs) == 0 {
		return "(empty array)"
	}
	keys := make([]string, 0, len(pairs))
	for k := range pairs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var lines []string
	n := 1
	for _, k := range keys {
		lines = append(lines, fmt.Sprintf("%s%d) %s", indent, n, k))
		n++
		valLines := strings.Split(formatRedisReply(pairs[k], 0), "\n")
		lines = append(lines, fmt.Sprintf("%s%d) %s", indent, n, valLines[0]))
		n++
		for _, l := range valLines[1:] {
			lines = append(lines, indent+"   "+l)
		}
	}
	return strings.Join(lines, "\n")
}

// Do runs an arbitrary Redis command and returns its reply.
func (s *RedisSession) Do(ctx context.Context, args ...any) (any, error) {
	if len(args) == 0 {
		return nil, errors.New("empty command")
	}
	return s.client.Do(ctx, args...).Result()
}
