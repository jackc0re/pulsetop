package widgets

import (
	"strings"
	"testing"
)

func TestDigits(t *testing.T) {
	got := Digits("14", nil)
	want := "╺┓   ╻  ╻\n ┃   ┗━━┫\n╺┻╸     ╹"
	if got != want {
		t.Errorf("Digits(14) =\n%s\nwant\n%s", got, want)
	}
	for glyph, want := range map[string]string{
		"°": "┏┓\n┗┛\n  ",
		"-": "    \n╺━━╸\n    ",
	} {
		if got := Digits(glyph, nil); got != want {
			t.Errorf("Digits(%q) = %q, want %q", glyph, got, want)
		}
	}
	for _, s := range []string{"0", "7", "100", "8.5", " 3", "61°", "--°"} {
		rows := strings.Split(Digits(s, nil), "\n")
		if len(rows) != DigitRows {
			t.Fatalf("Digits(%q) has %d rows", s, len(rows))
		}
		for _, r := range rows {
			if w := ansiWidth(r); w != DigitsWidth(s) {
				t.Errorf("Digits(%q) row %q is %d wide, DigitsWidth says %d", s, r, w, DigitsWidth(s))
			}
		}
	}
	if DigitsWidth("") != 0 || Digits("", nil) != "" {
		t.Error("empty input should render nothing")
	}
}

func TestBlockGraph(t *testing.T) {
	got := BlockGraph([]float64{0, 25, 50, 100}, 6, 2, 100, nil)
	want := "     ▄█\n   ▄██"
	want = "    " + "  " // placeholder replaced below
	_ = want
	rows := strings.Split(got, "\n")
	if len(rows) != 2 {
		t.Fatalf("got %d rows", len(rows))
	}
	if rows[0] != "     █" || rows[1] != "   ▄██" {
		t.Errorf("BlockGraph rows = %q", rows)
	}
	for _, r := range strings.Split(BlockGraph([]float64{1, 2, 3}, 10, 3, 0, nil), "\n") {
		if ansiWidth(r) != 10 {
			t.Errorf("row %q is not 10 wide", r)
		}
	}
}
