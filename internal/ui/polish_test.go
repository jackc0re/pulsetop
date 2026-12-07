package ui

import (
	"image/color"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/charmbracelet/x/ansi"

	"github.com/jackc0re/pulsetop/internal/ui/widgets"
)

// sgrPrefix is the escape sequence colored() writes for c.
func sgrPrefix(c color.Color) string {
	s := colored(c, "x")
	return s[:strings.Index(s, "x")]
}

// TestHelpOverlayKeepsSurroundingPanels covers the overlay fix: the box only
// replaces its own rectangle, so the panels left and right of it stay visible.
func TestHelpOverlayKeepsSurroundingPanels(t *testing.T) {
	m := newTestModel(testSnapshot(), 120, 40)
	base := strings.Split(m.View().Content, "\n")
	m.help = true
	m.invalidate()
	withHelp := strings.Split(m.View().Content, "\n")

	box := m.helpBox(120)
	if len(box) == 0 {
		t.Fatal("no help box")
	}
	bw := ansi.StringWidth(box[0])
	x := max(0, (120-bw)/2)
	y := max(0, (len(withHelp)-len(box))/2)

	keptLeft, keptRight := 0, 0
	for i, line := range box {
		row := y + i
		if row >= len(base) {
			t.Fatalf("row %d is outside the frame", row)
		}
		if got := ansi.StringWidth(withHelp[row]); got != 120 {
			t.Errorf("help row %d is %d cells wide, want 120", row, got)
		}
		left := ansi.Strip(ansi.Truncate(base[row], x, ""))
		right := ansi.Strip(ansi.TruncateLeft(base[row], x+bw, ""))
		if want := left + ansi.Strip(line) + right; ansi.Strip(withHelp[row]) != want {
			t.Errorf("row %d lost the frame around the box:\n got %q\nwant %q",
				row, ansi.Strip(withHelp[row]), want)
		}
		if strings.TrimSpace(left) != "" {
			keptLeft++
		}
		if strings.TrimSpace(right) != "" {
			keptRight++
		}
	}
	if keptLeft == 0 || keptRight == 0 {
		t.Errorf("the overlay kept only one side (left %d rows, right %d)", keptLeft, keptRight)
	}
	// Rows outside the box are untouched.
	if withHelp[y-1] != base[y-1] {
		t.Error("the row above the box changed")
	}
	if y+len(box) < len(withHelp)-1 && withHelp[y+len(box)] != base[y+len(box)] {
		t.Error("the row below the box changed")
	}
}

// TestOverlayBoxReopensColors checks that a cut row keeps its colors: the left
// part keeps the color it had, the box is isolated by resets, and the right part
// gets its color written again after the cut.
func TestOverlayBoxReopensColors(t *testing.T) {
	green := lipgloss.Color("#00ff00")
	red := lipgloss.Color("#ff0000")
	blue := lipgloss.Color("#0000ff")
	base := fit(colored(green, "AAAA")+colored(red, "BBBB")+colored(blue, "CCCC"), 12)
	// A two-cell box at column 4 cuts the red run in the middle.
	got := overlayBox([]string{base}, []string{"[]", ".."}, 4, 0)

	if len(got) != 1 {
		t.Fatalf("%d rows, want 1", len(got))
	}
	if w := ansi.StringWidth(got[0]); w != 12 {
		t.Fatalf("%d cells, want 12", w)
	}
	if s := ansi.Strip(got[0]); s != "AAAA[]BBCCCC" {
		t.Fatalf("stripped row %q, want %q", s, "AAAA[]BBCCCC")
	}
	if !strings.Contains(got[0], colored(green, "AAAA")) {
		t.Error("the left part lost its color")
	}
	if !strings.Contains(got[0], colored(red, "BB")) {
		t.Errorf("the right part was not re-opened in red: %q", got[0])
	}
	if !strings.Contains(got[0], resetColor+"[]"+resetColor) {
		t.Errorf("the box is not isolated by resets: %q", got[0])
	}
	// A row outside the box is left alone.
	if rows := overlayBox([]string{base}, []string{"[]"}, 0, 3); rows[0] != base {
		t.Error("a row outside the box changed")
	}
}

// TestTempHeatScale pins the temperature palette and the hot-spot color.
func TestTempHeatScale(t *testing.T) {
	th := widgets.DefaultTheme()
	want := []color.Color{
		lipgloss.Color("#3ddc97"),
		lipgloss.Color("#f2cc60"),
		lipgloss.Color("#ff6b6b"),
	}
	if len(th.Temp) != len(want) {
		t.Fatalf("%d temp stops, want %d", len(th.Temp), len(want))
	}
	for i := range want {
		if th.Temp[i] != want[i] {
			t.Errorf("temp stop %d = %v, want %v", i, th.Temp[i], want[i])
		}
	}
	// Still mapped over 30-95 °C: cold is the green stop, hot the red one.
	if got := widgets.Gradient(th.Temp, tempFraction(tempsLow)); got != want[0] {
		t.Errorf("at %v °C the scale starts at %v, want %v", tempsLow, got, want[0])
	}
	if got := widgets.Gradient(th.Temp, tempFraction(tempsHigh)); got != want[len(want)-1] {
		t.Errorf("at %v °C the scale ends at %v, want %v", tempsHigh, got, want[len(want)-1])
	}

	// The GPU hot-spot value is colored with the same scale.
	m := newTestModel(testSnapshot(), 120, 40)
	wantHot := colored(widgets.Gradient(m.th.Temp, tempFraction(78)), "hot 78°")
	if frame := m.View().Content; !strings.Contains(frame, wantHot) {
		t.Error("the hot spot is not drawn with the heat scale")
	}
}

// TestCoreGridHasTwoSpaceGaps checks the per-core grid spacing: "25%  C02".
func TestCoreGridHasTwoSpaceGaps(t *testing.T) {
	pcts := make([]float64, 24)
	for i := range pcts {
		pcts[i] = float64(i * 4)
	}
	for _, w := range []int{38, 62, 78, 108, 148} {
		cols := coreColumns(w, len(pcts))
		lines := coreLines(pcts, cols, w, widgets.DefaultTheme(), 8)
		if len(lines) == 0 {
			t.Fatalf("width %d: no core rows", w)
		}
		for _, line := range lines {
			text := ansi.Strip(line)
			if n := ansi.StringWidth(text); n > w {
				t.Errorf("width %d: row is %d cells wide: %q", w, n, text)
			}
			// Every core label after the first is preceded by two spaces.
			for i := 3; i+2 < len(text); i++ {
				if text[i] != 'C' || text[i+1] < '0' || text[i+1] > '9' || text[i+2] < '0' || text[i+2] > '9' {
					continue
				}
				if text[i-1] != ' ' || text[i-2] != ' ' {
					t.Errorf("width %d: no two-space gap before %q in %q", w, text[i:i+3], text)
					break
				}
			}
		}
	}
}

// TestFooterColorsKeys checks the footer: keys in the text color, descriptions
// and errors in the muted one.
func TestFooterColorsKeys(t *testing.T) {
	m := newTestModel(testSnapshot(), 120, 40)
	footer := m.footer(120)
	text, muted := sgrPrefix(m.th.Text), sgrPrefix(m.th.Muted)
	for _, key := range []string{"q", "  t", "  + -", "  1-5", "  h"} {
		if !strings.Contains(footer, text+key) {
			t.Errorf("key %q is not drawn in the text color: %q", key, footer)
		}
	}
	for _, desc := range []string{" quit", " theme dusk", " refresh 1s", " panels", " help"} {
		if !strings.Contains(footer, muted+desc) {
			t.Errorf("description %q is not muted: %q", desc, footer)
		}
	}
	if w := ansi.StringWidth(footer); w != 120 {
		t.Errorf("footer is %d cells wide, want 120", w)
	}

	// Errors stay muted, and a narrow footer still fits exactly.
	snap := testSnapshot()
	snap.Errors = map[string]string{"lhm": "down"}
	m = newTestModel(snap, 120, 40)
	if footer := m.footer(120); !strings.Contains(footer, muted+"  ! lhm: down") {
		t.Errorf("the collector error is not muted: %q", footer)
	}
	for _, w := range []int{1, 8, 20, 33, 60} {
		if got := ansi.StringWidth(m.footer(w)); got != w {
			t.Errorf("footer(%d) is %d cells wide", w, got)
		}
	}
}

// TestOtherAdaptersAlignColumns checks the non-graphed adapter lines: aligned
// ↓/↑ columns, names cut to fit, and idle adapters in the muted color.
func TestOtherAdaptersAlignColumns(t *testing.T) {
	m := newTestModel(testSnapshot(), 120, 40)
	_, lines := m.netContent(60, 20)

	var adapterRows []string
	for _, line := range lines[1:] {
		text := ansi.Strip(line)
		if strings.Contains(text, "↓") && strings.Contains(text, "B/s") && !strings.Contains(text, "session") {
			adapterRows = append(adapterRows, line)
		}
	}
	if len(adapterRows) != 2 {
		t.Fatalf("%d adapter rows, want 2: %q", len(adapterRows), adapterRows)
	}
	column := -1
	for _, line := range adapterRows {
		text := ansi.Strip(line)
		i := strings.Index(text, "↓")
		if column < 0 {
			column = i
		} else if i != column {
			t.Errorf("↓ at column %d, want %d: %q", i, column, text)
		}
		if ansi.StringWidth(text) > 60 {
			t.Errorf("adapter row is %d cells wide: %q", ansi.StringWidth(text), text)
		}
	}
	// "Tailscale" moved nothing, so it is muted; "Wi-Fi" is not.
	muted := sgrPrefix(m.th.Muted)
	if !strings.HasPrefix(adapterRows[1], muted) {
		t.Errorf("the idle adapter is not muted: %q", adapterRows[1])
	}
	if strings.HasPrefix(adapterRows[0], muted) {
		t.Errorf("the busy adapter is muted: %q", adapterRows[0])
	}
}

// TestNetSessionSummaryUsesArrows covers the summary format:
// "session ↓ 4.0G ↑ 812M".
func TestNetSessionSummaryUsesArrows(t *testing.T) {
	m := newTestModel(testSnapshot(), 120, 40)
	_, lines := m.netContent(80, 20)
	head := ansi.Strip(lines[0])
	if !strings.Contains(head, "session ↓ 4.0G ↑ 812M") {
		t.Errorf("net summary %q, want it with direction arrows", head)
	}
	if !strings.Contains(head, "↓ 12.3 MB/s") || !strings.Contains(head, "↑ 1.2 MB/s") {
		t.Errorf("net rates changed: %q", head)
	}
}

// TestDisksInfoShowsAggregateSizes covers the disks title row: "42% 5.4T/12.7T"
// on a wide panel, the percentage alone when it is too narrow.
func TestDisksInfoShowsAggregateSizes(t *testing.T) {
	m := newTestModel(testSnapshot(), 200, 60)
	wide, _ := m.disksContent(63, 6)
	if !strings.Contains(wide, "/") || !strings.Contains(wide, "%") {
		t.Errorf("wide disks info %q, want percent and used/total", wide)
	}
	narrow, _ := m.disksContent(disksInfoMin-6, 6)
	if strings.Contains(narrow, "/") || !strings.Contains(narrow, "%") {
		t.Errorf("narrow disks info %q, want the percentage alone", narrow)
	}
}

// TestHelpKeysAlign checks the key column: every description starts at the same
// column and "n" sits in the key part of the adapter line.
func TestHelpKeysAlign(t *testing.T) {
	m, _ := newModelForKeys()
	helpLines := m.helpLines()
	descriptions := []string{"quit", "refresh faster", "toggle cpu", "cycle the graphed", "theme dusk", "close this help"}
	column := -1
	for i, line := range helpLines {
		at := strings.Index(line, descriptions[i])
		if at < 0 {
			t.Fatalf("help line %d has no description: %q", i, line)
		}
		if column < 0 {
			column = at
		} else if at != column {
			t.Errorf("help line %d puts the description at column %d, want %d: %q", i, at, column, line)
		}
		if strings.TrimSpace(line[:at]) == "" {
			t.Errorf("help line %d has no key part: %q", i, line)
		}
	}
	if adapter := helpLines[3]; !strings.HasPrefix(adapter, "left, right, n ") {
		t.Errorf("the adapter line does not keep n in the key column: %q", adapter)
	}
}
