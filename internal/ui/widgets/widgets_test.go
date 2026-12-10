package widgets

import (
	"image/color"
	"math"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// brailleBlank is what Graph writes for a cell with no dots: U+2800.
const brailleBlank = "\u2800"

// fgOf is the escape sequence the widgets emit for c, so tests can look for it.
func fgOf(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return "\x1b[38;2;" + strconv.Itoa(int(r>>8)) + ";" +
		strconv.Itoa(int(g>>8)) + ";" + strconv.Itoa(int(b>>8)) + "m"
}

func TestMeterSize(t *testing.T) {
	th := DefaultTheme()
	for _, width := range []int{1, 5, 40} {
		for _, pct := range []float64{0, 0.4, 1, 37, 99.9, 100} {
			out := Meter(width, pct, th.CPU, th)
			if n := ansi.StringWidth(out); n != width {
				t.Errorf("Meter(%d, %v) is %d cells wide (%q)", width, pct, n, ansi.Strip(out))
			}
		}
	}
	if out := Meter(0, 50, th.CPU, th); out != "" {
		t.Errorf("Meter(0, 50) = %q, want empty", out)
	}
	if out := Meter(-3, 50, th.CPU, th); out != "" {
		t.Errorf("Meter(-3, 50) = %q, want empty", out)
	}
}

func TestMeterColors(t *testing.T) {
	th := DefaultTheme()
	out := Meter(40, 100, th.CPU, th)
	if !strings.Contains(out, "\x1b[38;2;") {
		t.Fatalf("full meter carries no color: %q", out)
	}
	// One sequence per run of same-colored cells, plus the reset.
	if n := strings.Count(out, "\x1b[38;2;"); n > 40+1 {
		t.Errorf("full meter emits %d color sequences for 40 cells", n)
	}
	if !strings.HasSuffix(out, resetFG) {
		t.Errorf("meter does not reset the color: %q", out)
	}

	// Empty cells use the muted color; a zero meter has no other color.
	empty := Meter(10, 0, th.CPU, th)
	if !strings.Contains(empty, fgOf(th.Muted)) {
		t.Errorf("empty meter does not use th.Muted: %q", empty)
	}
	want := fgOf(th.Muted) + strings.Repeat(cellGlyph, 10) + resetFG
	if empty != want {
		t.Errorf("Meter(10, 0) = %q, want %q", empty, want)
	}
}

func TestMeterClamps(t *testing.T) {
	th := DefaultTheme()
	full := Meter(10, 100, th.CPU, th)
	for _, pct := range []float64{100, 150, math.Inf(1)} {
		if got := Meter(10, pct, th.CPU, th); ansi.Strip(got) != ansi.Strip(full) {
			t.Errorf("Meter(10, %v) does not saturate: %q", pct, ansi.Strip(got))
		}
	}
	zero := Meter(10, 0, th.CPU, th)
	for _, pct := range []float64{0, -10, math.Inf(-1), math.NaN()} {
		if got := Meter(10, pct, th.CPU, th); got != zero {
			t.Errorf("Meter(10, %v) is not empty", pct)
		}
	}
	// Any nonzero load shows at least one cell.
	tiny := ansi.Strip(Meter(40, 0.1, th.CPU, th))
	if !strings.HasPrefix(tiny, cellGlyph) {
		t.Errorf("Meter(40, 0.1) shows no filled cell: %q", tiny)
	}
}

func TestMeterFillCount(t *testing.T) {
	th := DefaultTheme()
	const width = 40
	muted := fgOf(th.Muted)
	for _, tc := range []struct {
		pct float64
		at  int // filled cells, rounded like the widget does
	}{
		{0, 0}, {1, 1}, {2, 1}, {37, 15}, {50, 20}, {99, 40}, {100, 40},
	} {
		out := Meter(width, tc.pct, th.CPU, th)
		filled := width
		if i := strings.Index(out, muted); i >= 0 {
			filled = ansi.StringWidth(out[:i])
		}
		if filled != tc.at {
			t.Errorf("Meter(%d, %v) fills %d cells, want %d", width, tc.pct, filled, tc.at)
		}
	}
}

func TestMeterFallsBackToTextColor(t *testing.T) {
	th := DefaultTheme()
	out := Meter(4, 100, nil, th)
	if !strings.Contains(out, fgOf(th.Text)) {
		t.Errorf("meter without gradient does not use th.Text: %q", out)
	}
}

func TestGradientEndpoints(t *testing.T) {
	stops := []color.Color{color.RGBA{R: 0x2e, G: 0xe3, B: 0x6b, A: 0xff}, color.RGBA{R: 0xe8, G: 0x45, B: 0x3c, A: 0xff}}
	if got := Gradient(stops, 0); got != stops[0] {
		t.Errorf("Gradient(stops, 0) = %v, want the first stop %v", got, stops[0])
	}
	if got := Gradient(stops, 1); got != stops[1] {
		t.Errorf("Gradient(stops, 1) = %v, want the last stop %v", got, stops[1])
	}
	three := DefaultTheme().Temp
	if got := Gradient(three, 0); got != three[0] {
		t.Errorf("Gradient(Temp, 0) = %v, want %v", got, three[0])
	}
	if got := Gradient(three, 1); got != three[2] {
		t.Errorf("Gradient(Temp, 1) = %v, want %v", got, three[2])
	}
}

func TestGradientClamps(t *testing.T) {
	stops := DefaultTheme().Temp
	first, last := stops[0], len(stops)-1
	for _, tc := range []struct {
		t    float64
		want color.Color
	}{
		{-1, first},
		{0, first},
		{math.NaN(), first},
		{1, stops[last]},
		{5, stops[last]},
		{math.Inf(1), stops[last]},
	} {
		if got := Gradient(stops, tc.t); got != tc.want {
			t.Errorf("Gradient(stops, %v) = %v, want %v", tc.t, got, tc.want)
		}
	}
	if got := Gradient(nil, 0.5); got != nil {
		t.Errorf("Gradient(nil, 0.5) = %v, want nil", got)
	}
	one := DefaultTheme().Disk[:1]
	if got := Gradient(one, 0.3); got != one[0] {
		t.Errorf("Gradient(single stop, 0.3) = %v, want %v", got, one[0])
	}
}

func TestGradientInterpolates(t *testing.T) {
	stops := DefaultTheme().Temp
	// Three stops: t=0.5 is the exact middle stop, t=0.25 lies between two.
	if got := Gradient(stops, 0.5); got != stops[1] {
		t.Errorf("Gradient(Temp, 0.5) = %v, want the middle stop %v", got, stops[1])
	}
	mid := Gradient(stops, 0.25)
	if mid == stops[0] || mid == stops[1] {
		t.Fatalf("Gradient(stops, 0.25) = %v, want a color between the stops", mid)
	}
	// Green to red has to pass through yellow, which is much redder than the
	// green start: an sRGB interpolation that never gains red would fail here.
	sr, _, _, _ := stops[0].RGBA()
	mr, _, _, _ := mid.RGBA()
	if mr <= sr {
		t.Errorf("mid gradient red channel %d is not above the start's %d", mr, sr)
	}
	// A perceptual interpolation of black to white lands near L*=50, which is
	// 119 in sRGB; a plain sRGB blend would give 128.
	gray := Gradient([]color.Color{color.RGBA{A: 0xff}, color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}}, 0.5)
	gr, gg, gb, _ := gray.RGBA()
	if r := uint8(gr >> 8); r < 110 || r > 124 || r != uint8(gg>>8) || r != uint8(gb>>8) {
		t.Errorf("black to white midpoint = %v, want a neutral gray near 119", gray)
	}
}

func TestGraphSize(t *testing.T) {
	th := DefaultTheme()
	values := ramp(50, 100)
	for _, width := range []int{1, 2, 7, 25} {
		for _, height := range []int{1, 2, 5} {
			checkWidth(t, "Graph", Graph(values, width, height, 100, th.CPU), width, height)
			checkWidth(t, "GraphInverted", GraphInverted(values, width, height, 100, th.NetUp), width, height)
		}
	}
	if out := Graph(values, 0, 5, 100, th.CPU); out != "" {
		t.Errorf("Graph with width 0 = %q, want empty", out)
	}
	if out := Graph(values, 5, 0, 100, th.CPU); out != "" {
		t.Errorf("Graph with height 0 = %q, want empty", out)
	}
}

func TestGraphEmptyData(t *testing.T) {
	th := DefaultTheme()
	for _, values := range [][]float64{nil, {}, {0, 0, 0}, {math.NaN(), math.NaN()}} {
		out := Graph(values, 4, 2, 100, th.CPU)
		if strings.Contains(out, "\x1b[") {
			t.Errorf("empty graph %v carries color: %q", values, out)
		}
		blankLine := strings.Repeat(brailleBlank, 4)
		if got, want := ansi.Strip(out), blankLine+"\n"+blankLine; got != want {
			t.Errorf("empty graph %v = %q, want %q", values, got, want)
		}
	}
}

func TestGraphScaling(t *testing.T) {
	th := DefaultTheme()
	// A single sample is drawn in the rightmost cell, whatever the padding.
	out := Graph([]float64{5}, 5, 2, 0, th.CPU)
	plain := ansi.Strip(out)
	last := plain[strings.LastIndexByte(plain, '\n')+1:]
	runes := []rune(last)
	if len(runes) != 5 {
		t.Fatalf("last line %q has %d cells", last, len(runes))
	}
	if string(runes[4]) == brailleBlank {
		t.Errorf("single sample drew nothing in the newest cell: %q", last)
	}

	// Values above max saturate; the same data with a big max nearly empties.
	full := ansi.Strip(Graph([]float64{200, 200}, 1, 1, 100, th.CPU))
	if full == brailleBlank {
		t.Errorf("a value above max drew nothing: %q", full)
	}
	// Auto scaling takes the largest value, so the smallest max renders the
	// same picture as max=100 on this ramp... but a larger max cannot.
	low := ansi.Strip(Graph(ramp(8, 100), 4, 2, 100, th.CPU))
	high := ansi.Strip(Graph(ramp(8, 100), 4, 2, 1000, th.CPU))
	if low == high {
		t.Errorf("scaling by max had no effect: %q", low)
	}
}

func TestGraphInvertedMirrors(t *testing.T) {
	th := DefaultTheme()
	values := make([]float64, 20)
	for i := range values {
		values[i] = 100 // every column full
	}
	up := ansi.Strip(Graph(values, 10, 4, 100, th.CPU))
	down := ansi.Strip(GraphInverted(values, 10, 4, 100, th.CPU))
	if up != down {
		t.Errorf("full graph differs from its inverted form:\n%q\n%q", up, down)
	}
	if GraphInverted(values, 10, 4, 100, th.CPU) == "" {
		t.Error("inverted graph is empty")
	}
}

func TestBoxSize(t *testing.T) {
	th := DefaultTheme()
	for _, width := range []int{1, 2, 3, 4, 12, 40} {
		for _, height := range []int{1, 2, 3, 6} {
			checkWidth(t, "Box", Box("title", "a\nb\nc\nd", width, height, th), width, height)
			checkWidth(t, "BoxWithInfo", BoxWithInfo("cpu", "42%", "a", width, height, th), width, height)
		}
	}
	if out := Box("t", "c", 0, 5, th); out != "" {
		t.Errorf("Box with width 0 = %q, want empty", out)
	}
	if out := Box("t", "c", 5, 0, th); out != "" {
		t.Errorf("Box with height 0 = %q, want empty", out)
	}
}

func TestBoxContent(t *testing.T) {
	th := DefaultTheme()
	out := Box("cpu", "too long for the inner width", 10, 3, th)
	plain := ansi.Strip(out)
	lines := strings.Split(plain, "\n")
	if len(lines) != 3 {
		t.Fatalf("box has %d lines, want 3: %q", len(lines), plain)
	}
	if lines[1] != "│too long│" {
		t.Errorf("content line = %q, want %q", lines[1], "│too long│")
	}
	// Extra content lines are dropped, missing ones pad with blanks.
	tall := ansi.Strip(Box("t", "a\nb\nc\nd", 8, 4, th))
	if strings.Contains(tall, "c") || strings.Contains(tall, "d") {
		t.Errorf("content beyond the box height leaked: %q", tall)
	}
	short := ansi.Strip(Box("t", "a", 8, 4, th))
	if got := strings.Split(short, "\n")[2]; got != "│      │" {
		t.Errorf("blank content line = %q", got)
	}
}

func TestBoxTitleAndInfo(t *testing.T) {
	th := DefaultTheme()
	top := strings.Split(ansi.Strip(Box("cpu", "", 20, 3, th)), "\n")[0]
	if want := "╭─ cpu " + strings.Repeat("─", 12) + "╮"; top != want {
		t.Errorf("top border = %q, want %q", top, want)
	}
	out := BoxWithInfo("cpu", "42%", "", 20, 3, th)
	infoTop := strings.Split(ansi.Strip(out), "\n")[0]
	if want := "╭─ cpu " + strings.Repeat("─", 7) + " 42% ╮"; infoTop != want {
		t.Errorf("info top border = %q, want %q", infoTop, want)
	}
	if !strings.Contains(out, fgOf(th.Title)) {
		t.Error("title is not drawn in th.Title")
	}
	if !strings.Contains(out, fgOf(th.Border)) {
		t.Error("frame is not drawn in th.Border")
	}
	// An info string that does not fit is truncated, never widening the box.
	wide := BoxWithInfo("a", "very long info string", "", 14, 3, th)
	checkWidth(t, "wide info", wide, 14, 3)
}

func TestBoxStyledContentKeepsWidth(t *testing.T) {
	th := DefaultTheme()
	content := "\x1b[38;2;255;0;0mred\x1b[0m and \x1b[1mbold\x1b[0m"
	out := Box("t", content, 14, 3, th)
	checkWidth(t, "styled box", out, 14, 3)
	if !strings.Contains(out, "\x1b[38;2;255;0;0m") {
		t.Error("content styling was stripped")
	}
	if !strings.HasSuffix(ansi.Strip(out), "╯") {
		t.Errorf("box does not end with its bottom corner: %q", ansi.Strip(out))
	}
}

// TestNilColorsDrawNothing covers fix 1: a nil color is "no color", never a
// panic and never an escape sequence. A zero Theme is the easy way to hit every
// nil at once.
func TestNilColorsDrawNothing(t *testing.T) {
	var zero Theme
	th := DefaultTheme()
	cases := map[string]string{
		"meter-empty-theme":  Meter(1, 0, nil, zero),
		"meter-half":         Meter(4, 50, nil, zero),
		"meter-nil-stops":    Meter(4, 50, []color.Color{nil, nil}, zero),
		"meter-theme-only":   Meter(4, 50, nil, zero),
		"graph-empty-theme":  Graph(nil, 2, 1, 0, zero.CPU),
		"graph-nil-grad":     Graph([]float64{1, 2}, 2, 2, 0, nil),
		"graphinverted-nil":  GraphInverted([]float64{1, 2}, 2, 2, 0, nil),
		"graph-nil-stop":     Graph([]float64{1, 2}, 2, 2, 0, []color.Color{nil}),
		"box-empty-theme":    Box("t", "c", 6, 3, zero),
		"boxinfo-empty":      BoxWithInfo("t", "i", "c", 10, 3, zero),
		"box-nil-title-info": BoxWithInfo("", "", "", 8, 3, zero),
	}
	for name, out := range cases {
		if strings.Contains(out, "\x1b") {
			t.Errorf("%s emitted ANSI with a nil color: %q", name, out)
		}
	}
	// Colors that are set must still be emitted (the guard is not too broad).
	if out := Meter(4, 100, th.CPU, th); !strings.Contains(out, "\x1b[38;2;") {
		t.Errorf("meter lost its colors: %q", out)
	}
}

// TestGraphWithoutGradientHasNoColor covers fix 2: an empty gradient used to
// paint the rows black, which is a color. It must draw the dots only.
func TestGraphWithoutGradientHasNoColor(t *testing.T) {
	values := []float64{1, 5, 9, 3}
	for _, grad := range [][]color.Color{nil, {}, {nil, nil}} {
		for name, out := range map[string]string{
			"Graph":         Graph(values, 4, 2, 10, grad),
			"GraphInverted": GraphInverted(values, 4, 2, 10, grad),
		} {
			if strings.Contains(out, "\x1b") {
				t.Errorf("%s with grad %v emitted ANSI: %q", name, grad, out)
			}
			checkWidth(t, name, out, 4, 2)
			if ansi.Strip(out) == strings.Repeat(brailleBlank, 4)+"\n"+strings.Repeat(brailleBlank, 4) {
				t.Errorf("%s with grad %v drew nothing", name, grad)
			}
		}
	}
}

// TestBoxSanitizesControlCharacters covers fix 3: line breaks, tabs and other
// control characters must not break the frame.
func TestBoxSanitizesControlCharacters(t *testing.T) {
	th := DefaultTheme()
	out := Box("a\nb", "x\ty\r\nz\x00q", 12, 4, th)
	plain := ansi.Strip(out)
	lines := strings.Split(plain, "\n")
	if len(lines) != 4 {
		t.Fatalf("box has %d lines, want 4: %q", len(lines), plain)
	}
	if want := "╭─ a b " + strings.Repeat("─", 4) + "╮"; lines[0] != want {
		t.Errorf("top border = %q, want %q", lines[0], want)
	}
	if want := "│x y       │"; lines[1] != want {
		t.Errorf("tab was not turned into a space: %q, want %q", lines[1], want)
	}
	if want := "│zq        │"; lines[2] != want {
		t.Errorf("NUL was not dropped: %q, want %q", lines[2], want)
	}
	checkWidth(t, "sanitized box", out, 12, 4)
	for _, r := range plain {
		if r != '\n' && (r < 0x20 || r == 0x7f) {
			t.Errorf("box output still contains the control character %q", r)
		}
	}

	// The info string is sanitized the same way as the title.
	info := BoxWithInfo("t", "4\n2%", "", 14, 3, th)
	infoTop := strings.Split(ansi.Strip(info), "\n")[0]
	if !strings.Contains(infoTop, "4 2%") {
		t.Errorf("info newline was not turned into a space: %q", infoTop)
	}
	checkWidth(t, "info with newline", info, 14, 3)

	// A title carrying a tab keeps its shape too.
	tabbed := Box("a\tb", "", 12, 3, th)
	if top := strings.Split(ansi.Strip(tabbed), "\n")[0]; top != "╭─ a b "+strings.Repeat("─", 4)+"╮" {
		t.Errorf("tabbed title = %q", top)
	}

	// Escape sequences in a title are stripped, so they cannot leak into the
	// border, while content keeps its own styling.
	styled := BoxWithInfo("\x1b[31mcpu\x1b[0m", "\x1b[32m42%\x1b[0m", "\x1b[33mhot\x1b[0m", 20, 3, th)
	styledTop := strings.Split(ansi.Strip(styled), "\n")[0]
	if want := "╭─ cpu " + strings.Repeat("─", 7) + " 42% ╮"; styledTop != want {
		t.Errorf("styled label = %q, want %q", styledTop, want)
	}
	if !strings.Contains(styled, "\x1b[33m") {
		t.Error("content styling was stripped")
	}
}

// dotMask is the braille dot mask of the first cell of a one-cell graph.
func dotMask(t *testing.T, out string) int {
	t.Helper()
	plain := ansi.Strip(out)
	if w := ansi.StringWidth(plain); w != 1 {
		t.Fatalf("graph %q is %d cells wide, want 1", plain, w)
	}
	return int([]rune(plain)[0]) - 0x2800
}

// TestGraphSaturates covers fix 4: a value above max must fill the column, even
// when the division overflows (math.MaxFloat64, +Inf). Converting an infinite
// float to int used to wrap around and leave a single dot.
func TestGraphSaturates(t *testing.T) {
	th := DefaultTheme()
	full := ansi.Strip(Graph([]float64{100, 100}, 1, 2, 100, th.CPU))
	// One row is four dots per sample column; with both samples full that is
	// every braille dot, 0x47 on the left and 0xb8 on the right.
	if got := dotMask(t, Graph([]float64{100, 100}, 1, 1, 100, th.CPU)); got != 0xFF {
		t.Fatalf("a full 1-row cell has mask %#x, want 0xff", got)
	}
	for _, v := range []float64{math.MaxFloat64, math.Inf(1), 200, 100} {
		if got := ansi.Strip(Graph([]float64{v, v}, 1, 2, 100, th.CPU)); got != full {
			t.Errorf("Graph(%v) = %q, want a saturated column %q", v, got, full)
		}
		if got := dotMask(t, Graph([]float64{v}, 1, 1, 100, th.CPU)); got != 0xB8 {
			t.Errorf("Graph(%v) mask = %#x, want 0xb8", v, got)
		}
	}
}

// TestGraphAutoScaleMinimum covers the rest of fix 4: auto-scaling ignores
// NaN/Inf samples, applies the documented minimum of 1, and still saturates an
// infinite sample.
func TestGraphAutoScaleMinimum(t *testing.T) {
	th := DefaultTheme()
	// A lone 0.25 with auto-scaling: the limit is the minimum 1, so one dot out
	// of four, not a full column.
	if got := dotMask(t, Graph([]float64{0.25}, 1, 1, 0, th.CPU)); got != 0x80 {
		t.Errorf("Graph(0.25) mask = %#x, want 0x80 (one dot in the newest column)", got)
	}
	// The same while an infinite sample is also present: the limit stays 1 for
	// the finite value and the infinite one fills its column.
	if got, want := dotMask(t, Graph([]float64{0.5, math.Inf(1)}, 1, 1, 0, th.CPU)), 0x44|0xB8; got != want {
		t.Errorf("Graph(0.5, +Inf) mask = %#x, want %#x", got, want)
	}
	// A NaN sample draws nothing and does not scale the graph either.
	if got := dotMask(t, Graph([]float64{math.NaN(), 0.5}, 1, 1, 0, th.CPU)); got != 0xA0 {
		t.Errorf("Graph(NaN, 0.5) mask = %#x, want 0xa0 (two dots, nothing for NaN)", got)
	}
}

// TestBoxDoesNotSplitHugeContent covers fix 6: only the visible lines are
// processed, so a huge content string does not allocate per line.
func TestBoxDoesNotSplitHugeContent(t *testing.T) {
	th := DefaultTheme()
	const line = "a line that is far too wide for the box\n"
	huge := strings.Repeat(line, 200_000) // ~7.8 MB, 200k lines

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	out := Box("t", huge, 20, 4, th)
	runtime.ReadMemStats(&after)

	checkWidth(t, "huge content", out, 20, 4)
	plain := ansi.Strip(out)
	if !strings.Contains(plain, "a line that is far") {
		t.Errorf("first content line missing: %q", plain)
	}
	// strings.Split of that content alone allocates ~200k string headers (3 MB).
	if grew := after.TotalAlloc - before.TotalAlloc; grew > 1<<20 {
		t.Errorf("Box allocated %d bytes for %d bytes of content", grew, len(huge))
	}
}

// Lab interpolation between saturated stops leaves the sRGB gamut; every
// emitted component must still be a valid 0–255 value.
func TestGradientStaysInGamut(t *testing.T) {
	th := DefaultTheme()
	for _, grad := range [][]color.Color{th.CPU, th.GPU, th.Mem, th.NetDown, th.NetUp, th.Temp, th.Disk} {
		for i := 0; i <= 200; i++ {
			c := Gradient(grad, float64(i)/200)
			r, g, b, _ := c.RGBA()
			if r > 0xffff || g > 0xffff || b > 0xffff {
				t.Fatalf("Gradient(%v) out of gamut: %d %d %d", float64(i)/200, r, g, b)
			}
		}
	}
	out := Meter(200, 100, th.Temp, th)
	for _, m := range regexp.MustCompile(`\x1b\[38;2;(\d+);(\d+);(\d+)m`).FindAllStringSubmatch(out, -1) {
		for _, v := range m[1:] {
			if n, _ := strconv.Atoi(v); n > 255 {
				t.Fatalf("meter emitted component %d", n)
			}
		}
	}
}

// Every border row must open with the border color itself, so a box rendered
// after another one's reset (panels joined side by side) keeps its color.
func TestBoxBottomBorderColored(t *testing.T) {
	th := DefaultTheme()
	lines := strings.Split(Box("cpu", "x", 10, 3, th), "\n")
	last := lines[len(lines)-1]
	if !strings.HasPrefix(last, "\x1b[38;2;") {
		t.Fatalf("bottom border starts without a color: %q", last)
	}
}

func TestAreaGraphGuides(t *testing.T) {
	// One row, four dots: a guide at half scale is the second dot from the
	// bottom, drawn in the left column of every other empty cell.
	got := AreaGraph(nil, 4, 1, 100, nil, GraphStyle{Guides: []float64{0.5}})
	if want := "⠄⠀⠄⠀"; got != want {
		t.Errorf("guide row = %q, want %q", got, want)
	}
	// A covered cell keeps the graph; the guide shows only in empty cells.
	got = AreaGraph([]float64{100, 100}, 2, 1, 100, nil, GraphStyle{Guides: []float64{0.5}})
	if want := "⠄⣿"; got != want { // newest samples sit on the right
		t.Errorf("covered guide row = %q, want %q", got, want)
	}
	// Without guides AreaGraph matches Graph.
	vals := []float64{10, 40, 80, 20}
	if AreaGraph(vals, 3, 2, 100, nil, GraphStyle{Inverted: true}) != GraphInverted(vals, 3, 2, 100, nil) {
		t.Error("AreaGraph without guides differs from GraphInverted")
	}
}
