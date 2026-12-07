package widgets

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestBigDigitsGlyphs(t *testing.T) {
	for i, pixels := range []string{
		"111/101/101/101/111",
		"110/010/010/010/111",
		"111/001/111/100/111",
		"111/001/111/001/111",
		"101/101/111/001/001",
		"111/100/111/001/111",
		"111/100/111/101/111",
		"111/001/001/001/001",
		"111/101/111/101/111",
		"111/101/111/001/111",
	} {
		s := string(rune('0' + i))
		want := strings.NewReplacer("1", "██", "0", "  ", "/", "\n").Replace(pixels)
		if got := BigDigits(s, nil); got != want {
			t.Errorf("BigDigits(%s) = %q, want %q", s, got, want)
		}
	}
}

func TestBigDigitsWidths(t *testing.T) {
	accent := DefaultTheme().Accent
	for _, tc := range []struct {
		input string
		width int
	}{
		{"1", 6},
		{"10", 14},
		{" 37.5%", 46},
		{"7°", 14},
	} {
		if got := BigDigitsWidth(tc.input); got != tc.width {
			t.Errorf("BigDigitsWidth(%q) = %d, want %d", tc.input, got, tc.width)
		}
		checkWidth(t, tc.input, BigDigits(tc.input, accent), tc.width, 5)
		checkWidth(t, tc.input, BigDigitsCompact(tc.input, accent), tc.width, 3)
	}
	if BigDigitsWidth("") != 0 || BigDigits("", accent) != "" || BigDigitsCompact("", accent) != "" {
		t.Error("empty input should yield no cells")
	}
	got := BigDigits("10", accent)
	plain := strings.Split(ansi.Strip(got), "\n")
	if plain[0] != "████    ██████" {
		t.Errorf("first row of 10 = %q", plain[0])
	}
	if strings.Count(got, fgOf(accent)) != 5 || strings.Count(got, resetFG) != 5 {
		t.Errorf("BigDigits did not set and reset the foreground once per row: %q", got)
	}
	if got, want := BigDigitsCompact("2", nil), "▀▀▀▀██\n██▀▀▀▀\n▀▀▀▀▀▀"; got != want {
		t.Errorf("BigDigitsCompact(2) = %q, want %q", got, want)
	}
}
