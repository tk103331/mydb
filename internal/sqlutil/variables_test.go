package sqlutil

import "testing"

func TestFindAndReplacePlaceholders(t *testing.T) {
	script := "SELECT '{{ignored}}', {{ name }}, {{n}}, {{name}} -- {{comment}}\nFROM t WHERE x = {{raw_x}}"
	got := FindPlaceholders(script, Postgres)
	if len(got) != 3 || got[0] != "name" || got[1] != "n" || got[2] != "raw_x" {
		t.Fatalf("placeholders = %#v", got)
	}
	replaced := ReplacePlaceholders(script, Postgres, func(name string) (string, bool) {
		return map[string]string{"name": "'Ada'", "n": "42", "raw_x": "now()"}[name], true
	})
	want := "SELECT '{{ignored}}', 'Ada', 42, 'Ada' -- {{comment}}\nFROM t WHERE x = now()"
	if replaced != want {
		t.Fatalf("replaced = %q, want %q", replaced, want)
	}
}

func TestPlaceholderScannerQuotesComments(t *testing.T) {
	script := "SELECT '{{a}}', \"{{b}}\", $$ {{c}} $$, /* {{d}} */, {{real}}"
	got := FindPlaceholders(script, Postgres)
	if len(got) != 1 || got[0] != "real" {
		t.Fatalf("got %#v", got)
	}
}
