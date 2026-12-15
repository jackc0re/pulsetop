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
	if !strings.Contains(got[0], resetStyle+"[]"+resetStyle) {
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
	m := newDashboardTestModel(testSnapshot(), 120, 40)
	wantHot := colored(widgets.Gradient(m.th.Temp, tempFraction(78)), "hot 78°")
	if frame := m.View().Content; !strings.Contains(frame, wantHot) {
		t.Error("the hot spot is not drawn with the heat scale")
	}
}

// TestCoreTiles checks the 12-column arrangement and readable heat tiles.
func TestCoreTiles(t *testing.T) {
	m := newDashboardTestModel(testSnapshot(), 160, 50)
	lines := m.coreTiles(m.snap.CPU.PerCorePct, 12, 2)
	if len(lines) != 2 {
		t.Fatalf("core tile rows: got %d, want 2", len(lines))
	}
	for i, line := range lines {
		if got := strings.Count(line, ";48;2;"); got != 12 {
			t.Errorf("row %d: %d heat backgrounds, want 12", i, got)
		}
		if w := width(line); w != 12*4+11 {
			t.Errorf("row %d: width %d, want 59", i, w)
		}
	}
}

// TestOverlayBoxReopensTile checks the foreground and background at a cut
// through the per-core strip.
func TestOverlayBoxReopensTile(t *testing.T) {
	m := newDashboardTestModel(testSnapshot(), 160, 50)
	tile := m.coreTiles([]float64{90}, 1, 1)[0]
	base := "  " + tile + "  "
	got := overlayBox([]string{base}, []string{"[]"}, 1, 0)[0]
	if prefix, _, ok := strings.Cut(tile, " 90%"); !ok || !strings.Contains(got, resetStyle+prefix+"90%") {
		t.Errorf("overlay did not restore the heat tile: %q", got)
	}
}

// TestFooterColorsKeys checks the colors and status in both modes.
func TestFooterColorsKeys(t *testing.T) {
	for _, mode := range []layoutMode{focusMode, dashboardMode} {
		m := newTestModelWithLayout(testSnapshot(), 120, 40, mode)
		rows := strings.Split(m.View().Content, "\n")
		footer := rows[len(rows)-1]
		helpKey := "?"
		if mode == dashboardMode {
			helpKey = "h"
		}
		for _, key := range []string{"q", "m", "t", "+ -", helpKey} {
			if !strings.Contains(footer, colored(m.th.Text, key)) {
				t.Errorf("%s: key %q is missing or uncolored", mode, key)
			}
		}
		for _, desc := range []string{" quit", " mode", " theme", " help"} {
			if !strings.Contains(footer, colored(m.th.Dim, desc)) {
				t.Errorf("%s: description %q is missing or uncolored", mode, desc)
			}
		}
		if (mode == dashboardMode) != strings.Contains(plain(footer), "1-5 panels") {
			t.Errorf("%s: panel keys in wrong footer: %q", mode, plain(footer))
		}
		status := footer
		if mode == focusMode {
			status = rows[0]
		}
		if !strings.Contains(plain(status), "theme dusk") || !strings.Contains(plain(status), "1s") {
			t.Errorf("%s: missing theme or refresh status: %q", mode, plain(status))
		}
	}
}

func TestDashboardNetUsesSelectedAdapter(t *testing.T) {
	m := newDashboardTestModel(testSnapshot(), 160, 50)
	lines := m.netContent(70, 20)
	if got := plain(lines[0]); got != "↓ 12.3 MB/s ↑ 1.2 MB/s · top Ethernet" {
		t.Errorf("net header %q", got)
	}
	if len(lines) != 20 || plain(lines[10]) != strings.Repeat("─", 70) {
		t.Errorf("mirrored graph did not fill the space around its axis: %q", lines)
	}
	pressKey(m, "n")
	if got := plain(m.netContent(70, 20)[0]); !strings.Contains(got, "↓ 250 KB/s ↑ 40.0 KB/s · top Wi-Fi") {
		t.Errorf("net header after cycling: %q", got)
	}
}

func TestFocusNetSessionSummaryUsesArrows(t *testing.T) {
	m := newTestModel(testSnapshot(), 160, 50)
	info, rows := m.focusNet(60, 6)
	if info != "‹ Ethernet ›" {
		t.Errorf("net panel info %q, want the adapter between cycling arrows", info)
	}
	if got := plain(rows[len(rows)-1]); got != "session ↓ 4.0G ↑ 812M" {
		t.Errorf("net session summary %q, want both direction arrows", got)
	}
}

func TestDashboardDisksShowIO(t *testing.T) {
	m := newDashboardTestModel(testSnapshot(), 160, 50)
	info, lines := m.disksContent(42, 6)
	if info != "r 42.0 MB/s w 3.0 MB/s" {
		t.Errorf("disk I/O header: %q", info)
	}
	if len(lines) != len(m.snap.Disks) || !strings.Contains(plain(lines[0]), "C:") {
		t.Errorf("missing volumes under the header: %q", lines)
	}
}

// TestHelpKeysAlign checks the key column: every description starts at the same
// column and "n" sits in the key part of the adapter line.
func TestHelpKeysAlign(t *testing.T) {
	m, _ := newModelForKeys()
	helpLines := m.helpLines()
	descriptions := []string{"quit", "refresh faster", "toggle cpu", "cycle the graphed", "theme dusk", "switch layout", "sort CPU", "sort GPU", "close this help"}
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
