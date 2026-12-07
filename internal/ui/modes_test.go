package ui

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/jackc0re/pulsetop/internal/metrics"
	"github.com/jackc0re/pulsetop/internal/ui/widgets"
)

func TestLayoutModesFit(t *testing.T) {
	failed := testSnapshot()
	failed.Errors = map[string]string{
		"cpu": "unavailable", "gpu": "unavailable", "mem": "unavailable",
		"net": "unavailable", "diskio": "unavailable", "temps": "unavailable",
	}
	noProcs := testSnapshot()
	noProcs.Procs = metrics.Procs{}
	for _, mode := range []layoutMode{focusMode, dashboardMode} {
		for _, size := range [][2]int{{80, 24}, {120, 40}, {160, 50}, {220, 60}} {
			for name, snap := range map[string]metrics.Snapshot{
				"full": testSnapshot(), "no GPU": noSensorSnapshot(),
				"no processes": noProcs, "collector errors": failed, "zero history": {},
			} {
				t.Run(fmt.Sprintf("%s/%dx%d/%s", mode, size[0], size[1], name), func(t *testing.T) {
					m := newTestModelWithLayout(snap, size[0], size[1], mode)
					if name == "zero history" {
						m = NewWithOptions(&fakeSource{}, Options{Layout: string(mode)})
						m.SetSize(size[0], size[1])
					}
					frame := m.View().Content
					checkFrame(t, name, frame, size[0], size[1])
					if name == "no GPU" && strings.Contains(plain(frame), "gpu") {
						t.Error("GPU readings displayed without a card")
					}
					if name == "no processes" && !strings.Contains(plain(frame), "top …") {
						t.Error("missing the empty-process placeholder")
					}
					pressKey(m, "?")
					frame = m.View().Content
					checkFrame(t, name+" help", frame, size[0], size[1])
					if !strings.Contains(plain(frame), "switch layout ("+string(mode)+")") {
						t.Error("help overlay is missing the current mode")
					}
				})
			}
		}
	}
}

func TestFocusSectionsGiveSpaceToGraph(t *testing.T) {
	for _, gpu := range []bool{false, true} {
		for h := MinHeight; h <= 60; h++ {
			plan := focusBudget(focusWidth(80, h), h, gpu)
			if plan.graph < 4 {
				t.Errorf("height %d with GPU %v only has %d graph rows", h, gpu, plan.graph)
			}
			snap := testSnapshot()
			if !gpu {
				snap.GPUs = nil
			}
			m := newTestModel(snap, 80, h)
			checkFrame(t, "focus", m.View().Content, 80, h)
		}
	}
	if plan := focusBudget(focusWidth(160, 50), 50, true); plan.digits != widgets.BigDigitsRows || !plan.identity || plan.strip != 3 {
		t.Errorf("large focus layout lost detail: %+v", plan)
	}
	if plan := focusBudget(focusWidth(80, 24), 24, true); plan.digits != widgets.BigDigitsCompactRows {
		t.Errorf("small focus layout should use compact digits: %+v", plan)
	}
}

func TestLayoutKeyReportsPreferencesAndKeepsRecentHistory(t *testing.T) {
	src := &fakeSource{snap: testSnapshot(), interval: 250 * time.Millisecond}
	var saved []string
	m := NewWithOptions(src, Options{
		KeepTerminalColors: true,
		OnChange: func(theme string, refresh time.Duration, layout string) {
			if theme != "dusk" || refresh != src.interval {
				t.Errorf("layout change altered other preferences: %q, %v", theme, refresh)
			}
			saved = append(saved, layout)
		},
	})
	m.SetSize(160, 50)
	if m.mode != focusMode || m.hist.capacity != 2*focusWidth(160, 50) {
		t.Fatalf("default layout %q with history capacity %d", m.mode, m.hist.capacity)
	}
	initialCap := m.hist.capacity
	g := keyOf(src.snap.GPUs[0])
	for range initialCap {
		advance(src)
		m.Refresh()
	}
	first := m.View()
	pressKey(m, "1")
	if m.visible != AllPanels() || m.View().Content != first.Content {
		t.Error("focus changed when pressing a panel key")
	}
	pressKey(m, "m")
	if m.mode != dashboardMode || m.View().Content == first.Content {
		t.Fatal("m did not switch the frame to dashboard")
	}
	capacity := historyCap(m.lay)
	if m.hist.capacity != capacity || capacity >= initialCap {
		t.Fatalf("dashboard capacity %d, want %d below %d", m.hist.capacity, capacity, initialCap)
	}
	pressKey(m, "m")
	if m.mode != focusMode || m.hist.capacity != initialCap {
		t.Fatalf("m did not restore focus and its capacity: %q, %d", m.mode, m.hist.capacity)
	}
	if got := strings.Join(saved, ","); got != "dashboard,focus" {
		t.Errorf("preference callback recorded %q", got)
	}
	gpu := m.hist.gpus[g]
	for _, series := range []struct {
		name string
		ring *metrics.Ring[float64]
		last float64
	}{
		{"cpu", m.hist.cpu, src.snap.CPU.TotalPct},
		{"mem", m.hist.mem, src.snap.Mem.UsedPct},
		{"gpu util", gpu.util, 62}, {"gpu VRAM", gpu.vram, 37.5},
		{"gpu power", gpu.power, 128}, {"gpu temp", gpu.temp, 64},
		{"disk I/O", m.hist.diskIO, 45e6},
		{"net down", m.hist.down["Ethernet"], 12.3e6},
		{"net up", m.hist.up["Ethernet"], 1.2e6},
	} {
		v, ok := series.ring.Last()
		if !ok || v != series.last || series.ring.Len() != capacity || series.ring.Cap() != initialCap {
			t.Errorf("%s after switching: last=%v, count=%d, capacity=%d", series.name, v, series.ring.Len(), series.ring.Cap())
		}
	}
	for range 2 {
		view := m.View()
		if view.BackgroundColor != nil || view.ForegroundColor != nil {
			t.Errorf("layout %q overrode terminal colors", m.mode)
		}
		pressKey(m, "m")
	}
}

func TestHistoryStatsAndFocusAxis(t *testing.T) {
	if peak, avg, ok := historyStats([]float64{100, 0, math.NaN(), 20, 40, math.Inf(1)}, 2); !ok || peak != 40 || avg != 30 {
		t.Errorf("visible peak %v, average %v, available %v", peak, avg, ok)
	}
	if _, _, ok := historyStats([]float64{math.NaN()}, 2); ok {
		t.Error("a history gap produced statistics")
	}
	if peak, avg, ok := historyStats([]float64{0, 0}, 2); !ok || peak != 0 || avg != 0 {
		t.Error("zero-utilization samples should count")
	}
	if got := focusTimeAxis(256 * 250 * time.Millisecond); got != "-64s ····· now ▏" {
		t.Errorf("128 graph cells, 250ms: %q", got)
	}
	for d, want := range map[time.Duration]string{
		7500 * time.Millisecond:  "7.5s",
		37500 * time.Millisecond: "38s",
		138 * time.Second:        "2m18s",
	} {
		if got := spanText(d); got != want {
			t.Errorf("spanText(%v) = %q, want %q", d, got, want)
		}
	}
	m := NewWithOptions(&fakeSource{snap: testSnapshot(), interval: 250 * time.Millisecond}, Options{Version: "0.1.0"})
	m.SetSize(160, 50) // 138 graph cells or 276 samples
	m.hist.cpu.Push(73.0)
	m.hist.cpu.Push(17.0)
	for _, text := range []string{"pulsetop v0.1.0", "peak 73%", "-69s ····· now", "gpu ↓", "top chrome.exe 14.2%"} {
		if !strings.Contains(plain(m.View().Content), text) {
			t.Errorf("focus frame is missing %q", text)
		}
	}
	pressKey(m, "-")
	if !strings.Contains(plain(m.View().Content), "-2m18s ····· now") {
		t.Error("changing the interval did not update the focus time axis")
	}
	pressKey(m, "m")
	for _, text := range []string{"peak 73%", "avg 45%", "procs 186", "go.exe 3.2%", "128M", "power", "lim 220W"} {
		if !strings.Contains(plain(m.View().Content), text) {
			t.Errorf("dashboard frame is missing %q", text)
		}
	}
}

// The time axis follows the samples on screen: after "-" doubles the interval,
// a graph still full of 250ms samples keeps its span until they scroll away.
func TestFocusTimeAxisFollowsSamples(t *testing.T) {
	m := NewWithOptions(&fakeSource{snap: testSnapshot(), interval: 250 * time.Millisecond}, Options{})
	m.SetSize(160, 50)
	const w = 138 // graph cells at 160x50
	start := time.Unix(1_700_000_000, 0)
	for i := range 2 * w {
		m.hist.times.Push(start.Add(time.Duration(i) * 250 * time.Millisecond))
	}
	if got := spanText(m.graphSpan(w)); got != "69s" {
		t.Fatalf("full 250ms history spans %s, want 69s", got)
	}
	pressKey(m, "-")
	if got := spanText(m.graphSpan(w)); got != "69s" {
		t.Errorf("right after the interval change the span is %s, want still 69s", got)
	}
	last := start.Add(time.Duration(2*w-1) * 250 * time.Millisecond)
	for i := range w { // half the graph is now 500ms samples
		m.hist.times.Push(last.Add(time.Duration(i+1) * 500 * time.Millisecond))
	}
	if got := spanText(m.graphSpan(w)); got != "104s" {
		t.Errorf("half 250ms, half 500ms samples span %s, want 104s", got)
	}
	empty := NewWithOptions(&fakeSource{snap: testSnapshot(), interval: time.Second}, Options{})
	if got := empty.hist.span(10, time.Second); got != 10*time.Second {
		t.Errorf("empty history spans %v, want the interval times the samples", got)
	}
}
