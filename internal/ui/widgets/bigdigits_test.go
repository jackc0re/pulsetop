package widgets

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestBigDigitsGlyphs(t *testing.T) {
	for s, pixels := range map[string]string{
		"0": "01110/10001/10001/10001/10001/10001/01110",
		"1": "00100/01100/00100/00100/00100/00100/01110",
		"7": "11111/00001/00010/00100/01000/01000/01000",
		"%": "11001/11001/00010/00100/01000/10011/10011",
		".": "00/00/00/00/00/11/11",
	} {
		want := strings.NewReplacer("1", "██", "0", "  ", "/", "\n").Replace(pixels)
		if got := BigDigits(s, nil); got != want {
			t.Errorf("BigDigits(%s) = %q, want %q", s, got, want)
		}
	}
	// Every digit has the same width, so numbers do not shift as they change.
	for d := '0'; d <= '9'; d++ {
		if w := BigDigitsWidth(string(d)); w != 10 {
			t.Errorf("digit %c is %d cells wide, want 10", d, w)
		}
		if w := BigDigitsCompactWidth(string(d)); w != 6 {
			t.Errorf("bold digit %c is %d cells wide, want 6", d, w)
		}
	}
}

func TestBigDigitsWidths(t *testing.T) {
	accent := DefaultTheme().Accent
	for _, tc := range []struct {
		input       string
		px, compact int
	}{
		{"1", 5, 6},
		{"10", 11, 13},
		{" 37.5%", 30, 36},
		{"7°", 9, 11},
	} {
		if got := BigDigitsWidth(tc.input); got != 2*tc.px {
			t.Errorf("BigDigitsWidth(%q) = %d, want %d", tc.input, got, 2*tc.px)
		}
		if got := BigDigitsCompactWidth(tc.input); got != tc.compact {
			t.Errorf("BigDigitsCompactWidth(%q) = %d, want %d", tc.input, got, tc.compact)
		}
		checkWidth(t, tc.input, BigDigits(tc.input, accent), 2*tc.px, BigDigitsRows)
		checkWidth(t, tc.input, BigDigitsCompact(tc.input, accent), tc.compact, BigDigitsCompactRows)
	}
	if BigDigitsWidth("") != 0 || BigDigits("", accent) != "" || BigDigitsCompact("", accent) != "" {
		t.Error("empty input should yield no cells")
	}
	got := BigDigits("10", accent)
	plain := strings.Split(ansi.Strip(got), "\n")
	if want := "    ██        ██████  "; plain[0] != want {
		t.Errorf("first row of 10 = %q, want %q", plain[0], want)
	}
	if strings.Count(got, fgOf(accent)) != BigDigitsRows || strings.Count(got, resetFG) != BigDigitsRows {
		t.Errorf("BigDigits did not set and reset the foreground once per row: %q", got)
	}
	if got, want := BigDigitsCompact("2", nil), "▄████▄\n▀▀ ▄██\n ▄██▀ \n██████"; got != want {
		t.Errorf("BigDigitsCompact(2) = %q, want %q", got, want)
	}
}
