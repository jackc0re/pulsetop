package ui

import "testing"

func TestSanitizeTextControls(t *testing.T) {
	for in, want := range map[string]string{
		"plain.exe":         "plain.exe",
		"a\x1b[41mb":        "a [41mb",
		"tab\there":         "tab here",
		"\u009b41mevil.exe": " 41mevil.exe",
		"\x9b41mraw.exe":    " 41mraw.exe",
		"del\x7f":           "del ",
		"日本語.exe":           "日本語.exe",
		"keep � literal":    "keep � literal",
	} {
		if got := sanitizeText(in); got != want {
			t.Errorf("sanitizeText(%q) = %q, want %q", in, got, want)
		}
	}
}
