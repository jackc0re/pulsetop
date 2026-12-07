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
	// Every digit is 5 pixels wide, so numbers do not shift as they change.
	for d := '0'; d <= '9'; d++ {
		if w := BigDigitsCompactWidth(string(d)); w != 5 {
			t.Errorf("digit %c is %d pixels wide, want 5", d, w)
		}
	}
}

func TestBigDigitsWidths(t *testing.T) {
	accent := DefaultTheme().Accent
	for _, tc := range []struct {
		input string
		px    int
	}{
		{"1", 5},
		{"10", 11},
		{" 37.5%", 30},
		{"7°", 9},
	} {
		if got := BigDigitsWidth(tc.input); got != 2*tc.px {
			t.Errorf("BigDigitsWidth(%q) = %d, want %d", tc.input, got, 2*tc.px)
		}
		if got := BigDigitsCompactWidth(tc.input); got != tc.px {
			t.Errorf("BigDigitsCompactWidth(%q) = %d, want %d", tc.input, got, tc.px)
		}
		checkWidth(t, tc.input, BigDigits(tc.input, accent), 2*tc.px, BigDigitsRows)
		checkWidth(t, tc.input, BigDigitsCompact(tc.input, accent), tc.px, BigDigitsCompactRows)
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
	if got, want := BigDigitsCompact("2", nil), "▄▀▀▀▄\n   ▄▀\n ▄▀  \n▀▀▀▀▀"; got != want {
		t.Errorf("BigDigitsCompact(2) = %q, want %q", got, want)
	}
}
