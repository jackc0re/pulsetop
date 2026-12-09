package ui

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc0re/pulsetop/internal/metrics"
	"github.com/jackc0re/pulsetop/internal/ui/widgets"
)

func TestFocusCockpitFrame(t *testing.T) {
	m := newTestModel(testSnapshot(), 152, 50)
	frame := m.View().Content
	checkFrame(t, "cockpit", frame, 152, 50)
	text := plain(frame)
	rows := strings.Split(text, "\n")
	labels := strings.Split(rows[2], "│")
	digits := strings.Split(rows[3], "│")
	units := strings.Split(rows[5], "│")
	if len(labels) != 5 || len(digits) != 5 || len(units) != 5 {
		t.Fatalf("CPU and GPU gauge rows are not side by side:\n%s", strings.Join(rows[2:7], "\n"))
	}
	for _, panel := range []int{1, 3} {
		if !strings.Contains(digits[panel], "┏┓") {
			t.Errorf("missing big temperature in panel %d: %q", panel, digits[panel])
		}
	}
	colW := (width(labels[1]) - 6) / 3
	for _, panel := range []int{1, 3} {
		label, _, ok := strings.Cut(labels[panel], "temp")
		if !ok || width(label) != colW+3 {
			t.Errorf("second gauge column is misaligned: %q", labels[panel])
		}
	}
	for i, want := range []string{"clock", "4.21 GHz", "", "CCD1 · CCD2", "56° · 48°"} {
		cells := strings.Split(rows[2+i], "│")
		got := strings.TrimSpace(string([]rune(cells[1])[2*(colW+3):]))
		if got != want {
			t.Errorf("CPU gauge detail row %d = %q, want %q", i, got, want)
		}
	}
	stats := strings.Split(rows[8], "│")
	if len(stats) != 5 || !strings.HasPrefix(stats[1], "history") {
		t.Fatalf("CPU history should follow the gauges directly: %q", rows[8])
	}
	prefix, _, ok := strings.Cut(stats[3], "power")
	if !ok || width(prefix) != colW+3 {
		t.Errorf("GPU power should align with the temperature gauge: %q", stats[3])
	}
	if !strings.Contains(units[3], "/ 8.0 GB") {
		t.Errorf("bottom GPU digit row should show VRAM capacity: %q", units[3])
	}
	_, mem, ok := strings.Cut(text, "╭─ mem")
	if !ok {
		t.Fatal("missing memory panel")
	}
	memRows := strings.Split(mem, "\n")
	for i, line := range strings.Split(widgets.Digits("24.0", nil), "\n") {
		if !strings.HasPrefix(memRows[2+i], " │"+line) {
			t.Errorf("memory digit row %d should show large 24.0: %q", i, memRows[2+i])
		}
	}
	if !strings.Contains(memRows[4], "/ 64.0 GB") || !strings.Contains(memRows[6], "available") || !strings.Contains(memRows[6], "pagefile") {
		t.Error("memory gauge should show capacity, available memory, and pagefile")
	}
	if strings.Contains(text, "vram history") {
		t.Error("focus frame contains VRAM history")
	}
}

func TestFocusCompactCPUGaugesKeepStats(t *testing.T) {
	m := newTestModel(testSnapshot(), 152, 50)
	for h := 8; h <= 11; h++ {
		lines := m.focusCPU(72, h)
		text := plain(strings.Join(lines, "\n"))
		if !strings.HasPrefix(text, "load 37%") || strings.Count(text, "clock") != 1 || !strings.Contains(text, "4.21 GHz") {
			t.Errorf("CPU at height %d should show compact gauges and a separate clock:\n%s", h, text)
		}
	}
}

func TestFocusTwoColumnCPUStatsFollowGaugeGrid(t *testing.T) {
	m := newTestModel(testSnapshot(), 120, 40)
	lines := m.focusCPU(56, 29)
	prefix, _, ok := strings.Cut(plain(lines[0]), "temp")
	if !ok {
		t.Fatal("missing temperature gauge")
	}
	for _, line := range lines[gaugeRows:] {
		before, _, ok := strings.Cut(plain(line), "CCD1 · CCD2")
		if ok {
			if width(before) != width(prefix) {
				t.Errorf("CCD stats should align with the temperature gauge: %q", plain(line))
			}
			return
		}
	}
	t.Error("missing separate CCD stats below the two-column CPU gauge row")
}

func TestFocusCockpitWithoutSensors(t *testing.T) {
	m := newTestModel(noSensorSnapshot(), 152, 50)
	frame := m.View().Content
	checkFrame(t, "cockpit without sensors", frame, 152, 50)
	rows := strings.Split(plain(frame), "\n")
	if !strings.Contains(rows[2], "n/a") || !strings.Contains(rows[4], "╺━━╸ ╺━━╸ ┗┛") {
		t.Errorf("CPU should show the missing temperature gauge:\n%s", strings.Join(rows[2:7], "\n"))
	}
}

func TestFocusGaugeGridFallbacks(t *testing.T) {
	for _, tc := range []struct {
		name       string
		w          int
		has, omits []string
	}{
		{"three columns", 152, []string{"┏┓", "hot 78°", "5.0 GB free", "/ 8.0 GB"}, []string{"3.0 / 8.0 GB", "temp Tctl"}},
		{"two columns", 120, []string{"┏┓", "hot 78°", "3.0 / 8.0 GB"}, []string{"temp Tctl"}},
		{"legacy", 40, []string{"37%", "62%", "temp Tctl", "64.8°", "3.0 / 8.0 GB", "24.0 / 64"}, []string{"┏┓"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const h = 50
			m := newTestModel(testSnapshot(), tc.w, h)
			frame := m.View().Content
			checkFrame(t, tc.name, frame, tc.w, h)
			text := plain(frame)
			for _, s := range tc.has {
				if !strings.Contains(text, s) {
					t.Errorf("frame at width %d is missing %q", tc.w, s)
				}
			}
			for _, s := range tc.omits {
				if strings.Contains(text, s) {
					t.Errorf("frame at width %d unexpectedly contains %q", tc.w, s)
				}
			}
		})
	}
}

func TestFocusGPUOptionalGauges(t *testing.T) {
	snap := testSnapshot()
	snap.GPUs[0].HasTemp = false
	snap.GPUs[0].MemTotal, snap.GPUs[0].MemUsed = 512<<20, 128<<20
	m := newTestModel(snap, 152, 50)
	lines := m.focusGPU(snap.GPUs[0], 73, 37)
	labels := plain(lines[0])
	before, _, ok := strings.Cut(labels, "vram")
	if !ok || width(before) != 25 || !strings.Contains(labels, "384M free") {
		t.Errorf("VRAM should fill the second column when GPU temperature is absent: %q", labels)
	}
	if strings.Count(plain(lines[3]), " %") != 2 || !strings.Contains(plain(strings.Join(lines, "\n")), "hot spot") {
		t.Error("sub-GiB VRAM should show a percentage and hot spot should stay in the stats")
	}
	snap.GPUs[0].MemTotal, snap.GPUs[0].MemUsed = 0, 0
	if labels := plain(m.focusGPU(snap.GPUs[0], 73, 37)[0]); strings.Contains(labels, "vram") {
		t.Errorf("GPU without VRAM data drew a VRAM gauge: %q", labels)
	}
}

func TestGaugeRowFitsWidthAndHeight(t *testing.T) {
	m := newTestModel(testSnapshot(), 152, 50)
	load := percentGauge("load", 3, m.th.Accent, m.th.CPU)
	load.note, load.shortNote = "peak 100% · avg 100%", "peak 100%"
	vram := capacityGauge("vram", 3<<30, 8<<30, 37.5, m.th.VRAM)
	widths := gridWidths(66, 3, gaugeGap)
	b := m.gaugeRow(widths, nil, load, m.tempGauge(61, "Tctl"), vram)
	for h := 1; h <= 5; h++ {
		lines := b.render(h)
		for _, line := range lines {
			if width(line) != 66 {
				t.Errorf("at height %d, row width is %d, want 66", h, width(line))
			}
		}
		if h < 5 {
			if len(lines) != 1 || !strings.Contains(plain(lines[0]), "load 3%") || !strings.Contains(plain(lines[0]), "vram 3.0 / 8.0 GB") {
				t.Errorf("expected compact gauge values at height %d: %q", h, lines)
			}
			continue
		}
		if len(lines) != 5 {
			t.Fatalf("full gauge has %d rows, want 5", len(lines))
		}
		if !strings.Contains(plain(lines[0]), "peak 100%") || strings.Contains(plain(lines[0]), "avg") || !strings.Contains(plain(lines[3]), "/ 8.0 GB") {
			t.Error("the gauge should shorten the note but keep the VRAM unit")
		}
	}
	wide := capacityGauge("vram", 1024<<30, 2048<<30, 50, m.th.VRAM)
	if b := m.gaugeRow(widths, nil, load, m.tempGauge(61, "Tctl"), wide); b.min != 0 {
		t.Error("the grid should fall back when a numeric value alone is too wide")
	}
}

func TestPrintFocusFrames(t *testing.T) {
	if os.Getenv("PULSETOP_PRINT_FRAME") != "1" {
		t.Skip("set PULSETOP_PRINT_FRAME=1 to print focus frames")
	}
	for _, tc := range []struct {
		name string
		w, h int
		snap metrics.Snapshot
	}{
		{"testSnapshot", 152, 50, testSnapshot()},
		{"noSensorSnapshot", 152, 50, noSensorSnapshot()},
		{"testSnapshot", 100, 30, testSnapshot()},
	} {
		t.Run(fmt.Sprintf("%s_%dx%d", tc.name, tc.w, tc.h), func(t *testing.T) {
			const interval = 250 * time.Millisecond
			theme, _ := widgets.ThemeByName("ember")
			src := &fakeSource{snap: tc.snap, interval: interval}
			m := NewWithOptions(src, Options{Theme: theme, Layout: string(focusMode), Version: "0.6.0"})
			m.SetSize(tc.w, tc.h)
			for range 8 {
				src.snap.Time = src.snap.Time.Add(interval)
				m.Refresh()
			}
			frame := m.View().Content
			checkFrame(t, tc.name, frame, tc.w, tc.h)
			t.Log("\n" + plain(frame))
		})
	}
}
