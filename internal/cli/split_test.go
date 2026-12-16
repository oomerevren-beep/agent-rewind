package cli

import (
	"reflect"
	"testing"
)

func TestSplitCommandLine(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"codex", []string{"codex"}},
		{`codex "try a different approach"`, []string{"codex", "try a different approach"}},
		{`aider --model 'gpt oss 120b'`, []string{"aider", "--model", "gpt oss 120b"}},
		{`agent "say \"hi\" now"`, []string{"agent", `say "hi" now`}},
		{`agent "" empty`, []string{"agent", "", "empty"}},
		{`a"b c"d`, []string{"ab cd"}},
		// windows paths: backslash before a normal char is literal,
		// backslash-space escapes the space
		{`C:\Program\ Files\agent\run.exe arg`, []string{`C:\Program Files\agent\run.exe`, "arg"}},
		{`dir\file.txt`, []string{`dir\file.txt`}},
		{`run --name "x y"`, []string{"run", "--name", "x y"}},
	}
	for _, tc := range cases {
		got, err := splitCommandLine(tc.in)
		if err != nil {
			t.Fatalf("%q: unexpected error %v", tc.in, err)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%q = %#v, want %#v", tc.in, got, tc.want)
		}
	}
}

func TestSplitCommandLineUnterminated(t *testing.T) {
	for _, in := range []string{`codex "open`, `codex 'open`} {
		if _, err := splitCommandLine(in); err == nil {
			t.Fatalf("%q must error (unterminated quote)", in)
		}
	}
}
