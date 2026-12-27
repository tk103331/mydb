package database

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseRedisCommandLine(t *testing.T) {
	cases := []struct {
		line string
		want []string
	}{
		{"GET user:1", []string{"GET", "user:1"}},
		{"  SET   key   value  ", []string{"SET", "key", "value"}},
		{`SET key "hello world"`, []string{"SET", "key", "hello world"}},
		{`SET key 'single quoted'`, []string{"SET", "key", "single quoted"}},
		{`SET key ""`, []string{"SET", "key", ""}},
		{`SET key ''`, []string{"SET", "key", ""}},
		{`SET key "a \"quoted\" value"`, []string{"SET", "key", `a "quoted" value`}},
		{`SET key "line1\nline2\t!"`, []string{"SET", "key", "line1\nline2\t!"}},
		{`SET key a\ b`, []string{"SET", "key", "a b"}},
		{`HSET h field "value with 'single' quotes"`, []string{"HSET", "h", "field", "value with 'single' quotes"}},
		{"", nil},
		{"   \t ", nil},
	}
	for _, tc := range cases {
		got, err := ParseRedisCommandLine(tc.line)
		if err != nil {
			t.Errorf("%q: %v", tc.line, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q = %#v, want %#v", tc.line, got, tc.want)
		}
	}
	for _, bad := range []string{`SET key "unterminated`, `SET key 'unterminated`} {
		if _, err := ParseRedisCommandLine(bad); err == nil || !strings.Contains(err.Error(), "unterminated") {
			t.Errorf("%q: err = %v", bad, err)
		}
	}
}

func TestQuoteRedisCommandRoundTrip(t *testing.T) {
	cases := [][]string{
		{"GET", "user:1"},
		{"SET", "key", "hello world"},
		{"SET", "key", ""},
		{"SET", "key", `quote " and ' and \ slash`},
		{"SET", "key", "line\nbreak"},
	}
	for _, args := range cases {
		line := QuoteRedisCommand(args)
		back, err := ParseRedisCommandLine(line)
		if err != nil {
			t.Errorf("%v -> %q: %v", args, line, err)
			continue
		}
		if !reflect.DeepEqual(back, args) {
			t.Errorf("%v -> %q -> %#v", args, line, back)
		}
	}
}

func TestParseRedisScript(t *testing.T) {
	script := "# set a key\nSET a 1\n\n  GET a\r\n# done\nDEL a b\n"
	cmds, err := ParseRedisScript(script)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"SET", "a", "1"}, {"GET", "a"}, {"DEL", "a", "b"}}
	if !reflect.DeepEqual(cmds, want) {
		t.Fatalf("cmds = %#v, want %#v", cmds, want)
	}
	if cmds, err := ParseRedisScript("  \n# only comments\n"); err != nil || len(cmds) != 0 {
		t.Fatalf("empty script = %v, %v", cmds, err)
	}
	if _, err := ParseRedisScript("SET a 1\nGET \"oops\n"); err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("parse error = %v", err)
	}
}

func TestFormatRedisReply(t *testing.T) {
	cases := []struct {
		v    any
		want string
	}{
		{nil, "(nil)"},
		{"OK", "OK"},
		{int64(42), "(integer) 42"},
		{true, "(boolean) true"},
		{1.5, "(double) 1.5"},
		{[]any{}, "(empty array)"},
		{[]any{"a", int64(2)}, "1) a\n2) (integer) 2"},
		{[]any{"a", nil, []any{"x", "y"}}, "1) a\n2) (nil)\n3) 1) x\n   2) y"},
	}
	for _, tc := range cases {
		if got := FormatRedisReply(tc.v); got != tc.want {
			t.Errorf("FormatRedisReply(%#v) = %q, want %q", tc.v, got, tc.want)
		}
	}
}
