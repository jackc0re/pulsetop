package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

// plain strips the ANSI colors from rendered panel content.
func plain(s string) string { return ansi.Strip(s) }

// TestHotSpotOnlyOnSingleCardMachines covers the hot-spot rule: NVML and
// LibreHardwareMonitor number GPUs independently, so a hot-spot reading is only
// trusted when there is exactly one card and exactly one reading.
func TestHotSpotOnlyOnSingleCardMachines(t *testing.T) {
	single := plain(newTestModel(testSnapshot(), 120, 40).View().Content)
	if !strings.Contains(single, "hot 78°") {
		t.Errorf("a single GPU with one LHM reading lost its hot spot:\n%s", single)
	}

	twoCards := testSnapshot()
	twoCards.GPUs = append(twoCards.GPUs, metrics.GPU{
		Index: 1, Name: "NVIDIA GeForce RTX 3060", UtilPct: 12, HasTemp: true, TempC: 40,
	})
	if got := plain(newTestModel(twoCards, 200, 60).View().Content); strings.Contains(got, "hot ") {
		t.Errorf("two cards must not show a hot spot:\n%s", got)
	}

	twoReadings := testSnapshot()
	twoReadings.Temps.GPU = append(twoReadings.Temps.GPU,
		metrics.TempReading{Label: "Hot Spot", Celsius: 81, Index: 1})
	if got := plain(newTestModel(twoReadings, 200, 60).View().Content); strings.Contains(got, "hot ") {
		t.Errorf("two LHM readings must not show a hot spot:\n%s", got)
	}

	noTemps := testSnapshot()
	noTemps.Temps = metrics.Temps{Source: "LibreHardwareMonitor"}
	if got := plain(newTestModel(noTemps, 200, 60).View().Content); strings.Contains(got, "hot ") {
		t.Errorf("an unavailable source must not show a hot spot:\n%s", got)
	}
}

// TestGPUSectionsShareTheRows makes every card render into its own row budget,
// so the first card cannot push the second one out of the panel.
func TestGPUSectionsShareTheRows(t *testing.T) {
	snap := testSnapshot()
	snap.GPUs = append(snap.GPUs, metrics.GPU{
		Index: 1, Name: "NVIDIA GeForce RTX 3060", UtilPct: 12,
		MemUsed: 1 << 30, MemTotal: 12 << 30, HasTemp: true, TempC: 40,
	})
	m := newTestModel(snap, 200, 60)

	cases := []struct {
		height int
		want   int
	}{
		{9, 9},
		{6, 6},
		{4, 4},
		{3, 3},
		{2, 2},
	}
	for _, c := range cases {
		_, lines := m.gpuContent(80, c.height)
		if len(lines) != c.want {
			t.Fatalf("budget %d: %d lines, want exactly %d", c.height, len(lines), c.want)
		}
		got := plain(strings.Join(lines, "\n"))
		if n := strings.Count(got, "util"); n != 2 {
			t.Errorf("budget %d: %d utilization meters, want one per card:\n%s", c.height, n, got)
		}
		if c.height >= 4 {
			for _, name := range []string{"RTX 3070", "RTX 3060"} {
				if !strings.Contains(got, name) {
					t.Errorf("budget %d: %s is missing:\n%s", c.height, name, got)
				}
			}
		}
	}

	// A whole frame with two cards shows both sections.
	frame := plain(newTestModel(snap, 200, 60).View().Content)
	for _, name := range []string{"RTX 3070", "RTX 3060"} {
		if !strings.Contains(frame, name) {
			t.Errorf("%s missing from the frame", name)
		}
	}
}

// TestGraphScalesToTheVisibleWindow covers the auto-scale fix: a spike that has
// already scrolled out of the graph must not flatten what is on screen.
func TestGraphScalesToTheVisibleWindow(t *testing.T) {
	values := make([]float64, 40)
	values[0] = 1000 // long gone
	for i := 1; i < len(values); i++ {
		values[i] = 10
	}
	if got := graphWindow(values, 10); len(got) != 20 || got[0] != 10 {
		t.Fatalf("graphWindow = %d samples starting at %v, want 20 starting at 10", len(got), got[0])
	}
	lines := graphLines(values, 10, 2, 0, nil)
	if len(lines) != 2 {
		t.Fatalf("%d graph lines, want 2", len(lines))
	}
	// All visible samples are 10, so they fill the graph: the top row is solid.
	if !strings.Contains(lines[0], "⣿") {
		t.Errorf("the top row is empty; the graph scaled to the scrolled-out spike: %q", lines[0])
	}
}

// TestDiskRowsDropFreeSpaceFirst covers the disk row details: free space is the
// first thing to go on a narrow panel, then the file system name, and the meter
// only after that.
func TestDiskRowsDropFreeSpaceFirst(t *testing.T) {
	m := newTestModel(testSnapshot(), 120, 40)

	wide := plain(strings.Join(mustLines(m.disksContent(80, 6)), "\n"))
	for _, want := range []string{"NTFS", "used", "free /"} {
		if !strings.Contains(wide, want) {
			t.Errorf("wide row misses %q:\n%s", want, wide)
		}
	}

	// Free space needs the most room, so it is the first detail dropped.
	medium := plain(strings.Join(mustLines(m.disksContent(40, 6)), "\n"))
	if !strings.Contains(medium, "NTFS") || strings.Contains(medium, "free") {
		t.Errorf("at 40 cells the row should keep the FS name and drop the free space:\n%s", medium)
	}
	if !strings.Contains(medium, " / ") {
		t.Errorf("at 40 cells the used/total sizes should stay:\n%s", medium)
	}

	narrow := plain(strings.Join(mustLines(m.disksContent(31, 6)), "\n"))
	if strings.Contains(narrow, "NTFS") || strings.Contains(narrow, "free") {
		t.Errorf("at 31 cells only the mount point and the sizes fit:\n%s", narrow)
	}
	if !strings.Contains(narrow, "■") {
		t.Errorf("the meter must survive at 31 cells:\n%s", narrow)
	}

	// Below the meter's minimum the numbers alone are printed, never nothing.
	tiny := plain(strings.Join(mustLines(m.disksContent(18, 6)), "\n"))
	if strings.Contains(tiny, "■") {
		t.Errorf("at 18 cells there is no room for a meter:\n%s", tiny)
	}
	if !strings.Contains(tiny, "C:") {
		t.Errorf("the volume is still named at 18 cells:\n%s", tiny)
	}
}

// mustLines is a tiny helper for the content functions' two return values.
func mustLines(_ string, lines []string) []string { return lines }
