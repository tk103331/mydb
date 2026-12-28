package sqlutil

import "strings"

// SplitRestoreScript splits a SQL dump into executable statements. It supports
// MySQL-style DELIMITER lines (for triggers/routines) in addition to normal
// semicolon-terminated scripts.
func SplitRestoreScript(script string, d Dialect) []string {
	script = strings.ReplaceAll(script, "\r\n", "\n")
	lines := strings.Split(script, "\n")
	delimiter := ";"
	inCustom := false
	var out []string
	var pending strings.Builder
	var custom strings.Builder
	flushDefault := func() {
		if strings.TrimSpace(pending.String()) != "" {
			out = append(out, Split(pending.String(), d)...)
		}
		pending.Reset()
	}
	flushCustom := func() {
		text := strings.TrimSpace(custom.String())
		if text != "" {
			out = append(out, text)
		}
		custom.Reset()
	}
	for _, raw := range lines {
		trim := strings.TrimSpace(raw)
		if len(trim) >= 9 && strings.EqualFold(trim[:9], "DELIMITER") && (len(trim) == 9 || trim[9] == ' ' || trim[9] == '\t') {
			if inCustom {
				flushCustom()
			} else {
				flushDefault()
			}
			delimiter = strings.TrimSpace(trim[9:])
			if delimiter == "" {
				delimiter = ";"
			}
			inCustom = delimiter != ";"
			continue
		}
		if inCustom {
			custom.WriteString(raw)
			custom.WriteByte('\n')
			if strings.HasSuffix(strings.TrimSpace(custom.String()), delimiter) {
				text := strings.TrimSpace(custom.String())
				text = strings.TrimSpace(strings.TrimSuffix(text, delimiter))
				if text != "" {
					// Include any semicolon that belonged to the original
					// statement body before the custom delimiter was removed.
					out = append(out, text)
				}
				custom.Reset()
			}
		} else {
			pending.WriteString(raw)
			pending.WriteByte('\n')
		}
	}
	if inCustom {
		flushCustom()
	} else {
		flushDefault()
	}
	return out
}
