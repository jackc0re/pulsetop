package ui

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/jackc0re/pulsetop/internal/metrics"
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
					if f := plain(frame); name == "no processes" && !strings.Contains(f, "top …") && !strings.Contains(f, "process …") {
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

func TestFocusFitsEverySize(t *testing.T) {
	for _, gpu := range []bool{false, true} {
		for _, w := range []int{MinWidth, 80, 99, 100, 120, 200} {
			for h := MinHeight; h <= 60; h++ {
				snap := testSnapshot()
				if !gpu {
					snap.GPUs = nil
				}
				m := newTestModel(snap, w, h)
				checkFrame(t, fmt.Sprintf("focus %dx%d gpu %v", w, h, gpu), m.View().Content, w, h)
			}
		}
	}
}

// Each device keeps its own readings in its own panel: VRAM in GB next to the
// GPU load, processes under the device they use.
func TestFocusGroupsReadingsByDevice(t *testing.T) {
	m := newTestModel(testSnapshot(), 120, 40)
	frame := plain(m.View().Content)
	for _, text := range []string{"╭─ cpu", "╭─ gpu", "╭─ mem", "╭─ disks", "╭─ net", " GB", "vram", "used", "free", "history", "cores", "process", "chrome.exe"} {
		if !strings.Contains(frame, text) {
			t.Errorf("focus frame is missing %q", text)
		}
	}
	rows := strings.Split(frame, "\n")
	gpuCol := strings.Index(rows[1], "╭─ gpu")
	if gpuCol >= 0 {
		gpuCol = width(rows[1][:gpuCol])
	} else {
		t.Fatalf("cpu and gpu are not side by side: %q", rows[1])
	}
	for _, row := range rows {
		if i := strings.Index(row, "vram"); i >= 0 && width(row[:i]) < gpuCol {
			t.Errorf("vram reading outside the gpu panel: %q", row)
		}
	}
	if !strings.Contains(frame, "┏━━┓") && !strings.Contains(frame, "╺━━┓") && !strings.Contains(frame, "╻  ╻") {
		t.Error("a 120x40 terminal should show the big load numbers")
	}
}

func TestStackBlocksDropsAndGrowsByPriority(t *testing.T) {
	rows := func(s string) func(int) []string {
		return func(n int) []string {
			out := make([]string, n)
			for i := range out {
				out[i] = s
			}
			return out
		}
	}
	blocks := []block{
		{min: 1, want: 3, prio: 0, render: rows("hero")},
		{min: 2, want: 2, prio: 3, render: rows("stat")},
		{min: 2, want: elastic, prio: 2, render: rows("graph")},
		{min: 3, want: 5, prio: 1, render: rows("proc")},
	}
	if got := stackBlocks(blocks, 6); strings.Join(got, ",") != "hero,graph,graph,proc,proc,proc" {
		t.Errorf("short panel kept %q, want the stats dropped first", got)
	}
	got := stackBlocks(blocks, 20)
	if len(got) != 20 || got[0] != "hero" || got[2] != "hero" || got[3] != "" {
		t.Errorf("tall panel %q: want a full hero and gaps", got)
	}
	if n := strings.Count(strings.Join(got, ","), "proc"); n != 5 {
		t.Errorf("processes got %d rows, want all 5 before the graph grows", n)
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
	if got := focusTimeAxis(256 * 250 * time.Millisecond); got != "-64s ····· now" {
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
	m.SetSize(160, 50) // 76 graph cells per panel, two samples each
	m.hist.cpu.Push(73.0)
	m.hist.cpu.Push(17.0)
	for _, text := range []string{"pulsetop v0.1.0", "peak 73%", "-38s ····· now", "scale 100%", "chrome.exe", "14.2%"} {
		if !strings.Contains(plain(m.View().Content), text) {
			t.Errorf("focus frame is missing %q", text)
		}
	}
	pressKey(m, "-")
	if !strings.Contains(plain(m.View().Content), "-76s ····· now") {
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
	if got := spanText(m.hist.span(2*w, m.interval)); got != "69s" {
		t.Fatalf("full 250ms history spans %s, want 69s", got)
	}
	pressKey(m, "-")
	if got := spanText(m.hist.span(2*w, m.interval)); got != "69s" {
		t.Errorf("right after the interval change the span is %s, want still 69s", got)
	}
	last := start.Add(time.Duration(2*w-1) * 250 * time.Millisecond)
	for i := range w { // half the graph is now 500ms samples
		m.hist.times.Push(last.Add(time.Duration(i+1) * 500 * time.Millisecond))
	}
	if got := spanText(m.hist.span(2*w, m.interval)); got != "104s" {
		t.Errorf("half 250ms, half 500ms samples span %s, want 104s", got)
	}
	empty := NewWithOptions(&fakeSource{snap: testSnapshot(), interval: time.Second}, Options{})
	if got := empty.hist.span(10, time.Second); got != 10*time.Second {
		t.Errorf("empty history spans %v, want the interval times the samples", got)
	}
}
