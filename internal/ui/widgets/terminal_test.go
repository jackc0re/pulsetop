package widgets

import (
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestTerminalForeground(t *testing.T) {
	for _, tc := range []struct {
		color color.Color
		want  string
	}{
		{nil, "\x1b[39m"},
		{ansi.Black, "\x1b[30m"},
		{ansi.Blue, "\x1b[34m"},
		{ansi.BrightBlack, "\x1b[90m"},
		{ansi.BrightWhite, "\x1b[97m"},
	} {
		if got := string(AppendForeground(nil, tc.color)); got != tc.want {
			t.Errorf("color %v: got %q, want %q", tc.color, got, tc.want)
		}
	}

	th := terminalTheme()
	got := Meter(8, 100, th.CPU, th)
	want := "\x1b[34m■■■■\x1b[94m■■■■\x1b[90m\x1b[39m"
	if got != want {
		t.Errorf("meter = %q, want %q", got, want)
	}
	checkWidth(t, "terminal meter", got, 8, 1)

	box := BoxWithInfo("cpu", "42%", "load", 20, 3, th)
	for _, want := range []string{"\x1b[39m 42% \x1b[90m╮", "\x1b[90m│\x1b[39mload"} {
		if !strings.Contains(box, want) {
			t.Errorf("box did not restore the default foreground: %q", box)
		}
	}
}

func TestANSIGradientSteps(t *testing.T) {
	stops := []color.Color{ansi.Green, nil, ansi.Yellow, ansi.Red}
	p := paletteOf(stops)
	for _, tc := range []struct {
		t    float64
		want ansi.BasicColor
	}{
		{math.NaN(), ansi.Green}, {-1, ansi.Green}, {0, ansi.Green},
		{0.24, ansi.Green}, {0.25, ansi.Yellow}, {0.5, ansi.Yellow},
		{0.74, ansi.Yellow}, {0.75, ansi.Red}, {1, ansi.Red}, {2, ansi.Red},
	} {
		if got := Gradient(stops, tc.t); got != tc.want {
			t.Errorf("Gradient(%v) = %v, want %v", tc.t, got, tc.want)
		}
		if got, ok := p.atRGB(tc.t); !ok || got != rgbOf(tc.want) {
			t.Errorf("atRGB(%v) = %v, %v, want ANSI %d", tc.t, got, ok, tc.want)
		}
	}
}
