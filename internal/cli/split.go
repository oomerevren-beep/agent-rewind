package cli

import (
	"fmt"
	"strings"
)

// splitCommandLine splits a user-typed command line into argv, honoring
// single and double quotes so prompts like
//
//	codex "try a different approach"
//
// pass the quoted text as ONE argument (strings.Fields would shred it).
//
// Rules (POSIX-flavored, Windows-friendly):
//   - "..." groups literally; \" and \\ inside are escapes, other backslashes literal
//   - '...' groups literally (no escapes inside)
//   - unquoted \ escapes the next char only if it is space, tab, ', " or \;
//     otherwise the backslash is kept (so C:\path\file.exe survives intact)
//   - adjacent quoted/unquoted fragments concatenate (a"b c"d -> ab cd)
//   - an unterminated quote is an error rather than a silent mis-split
func splitCommandLine(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	hasTok := false
	runes := []rune(s)
	i := 0
	flush := func() {
		if hasTok {
			out = append(out, cur.String())
			cur.Reset()
			hasTok = false
		}
	}
	for i < len(runes) {
		c := runes[i]
		switch {
		case c == ' ' || c == '\t':
			flush()
			i++
		case c == '"':
			hasTok = true
			i++
			closed := false
			for i < len(runes) {
				if runes[i] == '\\' && i+1 < len(runes) && (runes[i+1] == '"' || runes[i+1] == '\\') {
					cur.WriteRune(runes[i+1])
					i += 2
					continue
				}
				if runes[i] == '"' {
					closed = true
					i++
					break
				}
				cur.WriteRune(runes[i])
				i++
			}
			if !closed {
				return nil, fmt.Errorf("unterminated double quote in command")
			}
		case c == '\'':
			hasTok = true
			i++
			closed := false
			for i < len(runes) {
				if runes[i] == '\'' {
					closed = true
					i++
					break
				}
				cur.WriteRune(runes[i])
				i++
			}
			if !closed {
				return nil, fmt.Errorf("unterminated single quote in command")
			}
		case c == '\\' && i+1 < len(runes) && strings.ContainsRune(" \t'\"\\", runes[i+1]):
			hasTok = true
			cur.WriteRune(runes[i+1])
			i += 2
		default:
			hasTok = true
			cur.WriteRune(c)
			i++
		}
	}
	flush()
	return out, nil
}
