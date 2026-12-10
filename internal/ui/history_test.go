package ui

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

func TestHistoryPushesOnlyNewSnapshots(t *testing.T) {
	src := &fakeSource{snap: testSnapshot(), interval: time.Second}
	m := New(src)
	m.SetSize(120, 40)

	if got := m.hist.cpu.Len(); got != 0 {
		t.Fatalf("a new model starts with %d samples", got)
	}
	// The snapshot the model was created with is already known: no sample.
	m.Refresh()
	if got := m.hist.cpu.Len(); got != 0 {
		t.Fatalf("an unchanged snapshot pushed %d samples", got)
	}

	// A new snapshot time pushes exactly one sample per series.
	src.snap.Time = src.snap.Time.Add(time.Second)
	m.Refresh()
	if got := m.hist.cpu.Len(); got != 1 {
		t.Fatalf("one new snapshot pushed %d cpu samples", got)
	}
	if got := m.hist.mem.Len(); got != 1 {
		t.Errorf("one new snapshot pushed %d mem samples", got)
	}
	if got := m.hist.gpus[keyOf(src.snap.GPUs[0])].util.Len(); got != 1 {
		t.Errorf("one new snapshot pushed %d gpu samples", got)
	}
	for _, iface := range []string{"Ethernet", "Wi-Fi", "Tailscale"} {
		if got := m.hist.downRing(iface).Len(); got != 1 {
			t.Errorf("one new snapshot pushed %d down samples for %s", got, iface)
		}
		if got := m.hist.upRing(iface).Len(); got != 1 {
			t.Errorf("one new snapshot pushed %d up samples for %s", got, iface)
		}
	}

	// Refreshing twice on the same snapshot is still one sample.
	m.Refresh()
	m.Refresh()
	if got := m.hist.cpu.Len(); got != 1 {
		t.Fatalf("repeated refreshes pushed %d samples", got)
	}

	// Values, not just counts, follow the snapshot.
	src.snap.CPU.TotalPct = 91
	src.snap.Time = src.snap.Time.Add(time.Second)
	m.Refresh()
	if got, _ := m.hist.cpu.Last(); got != 91 {
		t.Errorf("latest cpu sample %v, want 91", got)
	}
	if got := m.hist.cpu.Len(); got != 2 {
		t.Errorf("%d cpu samples, want 2", got)
	}
}

// TestHistorySkipsEmptyMemory makes sure a snapshot without memory data does
// not push a bogus 0 % into the memory graph.
func TestHistorySkipsEmptyMemory(t *testing.T) {
	snap := testSnapshot()
	snap.Mem = metrics.Mem{}
	src := &fakeSource{snap: snap, interval: time.Second}
	m := New(src)
	src.snap.Time = src.snap.Time.Add(time.Second)
	m.Refresh()
	if got := m.hist.mem.Len(); got != 0 {
		t.Errorf("empty memory pushed %d samples", got)
	}
}

func TestHistoryResizeKeepsValues(t *testing.T) {
	m := New(&fakeSource{snap: testSnapshot(), interval: time.Second})
	for i := range 5 {
		m.hist.cpu.Push(float64(i))
	}
	m.SetSize(300, 80)
	if got := m.hist.cpu.Len(); got != 5 {
		t.Fatalf("%d samples after growing, want 5", got)
	}
	if got, _ := m.hist.cpu.Last(); got != 4 {
		t.Errorf("newest sample %v, want 4", got)
	}
}

// TestNoIntervalMeansOneSecond guards the model against a source that reports
// no interval (a zero duration would tick as fast as possible).
func TestNoIntervalMeansOneSecond(t *testing.T) {
	m := New(&fakeSource{snap: testSnapshot()})
	if m.interval != time.Second {
		t.Errorf("interval %v, want 1s", m.interval)
	}
}

// advance republishes the fake snapshot with a later time, so Apply pushes one
// sample.
func advance(src *fakeSource) {
	src.snap.Time = src.snap.Time.Add(time.Second)
}

// TestHistoryPushesEmptySampleForFailedCollectors covers the staleness fix:
// Snapshot.Time advances when any collector reports, so a failing collector
// would otherwise replay its old value into the history forever.
func TestHistoryPushesEmptySampleForFailedCollectors(t *testing.T) {
	snap := testSnapshot()
	snap.Errors = map[string]string{
		"cpu": "boom", "mem": "boom", "gpu": "boom", "net": "boom", "diskio": "boom",
	}
	src := &fakeSource{snap: snap, interval: time.Second}
	m := New(src)
	m.SetSize(120, 40)
	advance(src)
	m.Refresh()

	if v, ok := m.hist.cpu.Last(); !ok || !math.IsNaN(v) {
		t.Errorf("cpu sample %v, want NaN", v)
	}
	if v, ok := m.hist.mem.Last(); !ok || !math.IsNaN(v) {
		t.Errorf("mem sample %v, want NaN", v)
	}
	gpu := m.hist.gpus[keyOf(snap.GPUs[0])]
	for name, ring := range map[string]*metrics.Ring[float64]{
		"gpu": gpu.util, "vram": gpu.vram, "power": gpu.power, "temp": gpu.temp, "disk I/O": m.hist.diskIO,
	} {
		if v, ok := ring.Last(); !ok || !math.IsNaN(v) {
			t.Errorf("%s sample %v, want NaN", name, v)
		}
	}
	for _, iface := range snap.Net {
		if v, ok := m.hist.downRing(iface.Name).Last(); !ok || !math.IsNaN(v) {
			t.Errorf("%s down sample %v, want NaN", iface.Name, v)
		}
		if v, ok := m.hist.upRing(iface.Name).Last(); !ok || !math.IsNaN(v) {
			t.Errorf("%s up sample %v, want NaN", iface.Name, v)
		}
	}

	// The graph draws an empty column for those samples instead of a stale bar:
	// blank braille is U+2800, so nothing else may be left after trimming it.
	graph := strings.Join(graphLines(ringValues(m.hist.cpu), 20, 3, 100, nil), "\n")
	if strings.Trim(graph, "\u2800\n") != "" {
		t.Errorf("the graph of a failed series is not empty: %q", graph)
	}

	// A collector that recovers pushes real values again.
	src.snap.Errors = map[string]string{"lhm": "down"}
	src.snap.CPU.TotalPct = 42
	advance(src)
	m.Refresh()
	if v, ok := m.hist.cpu.Last(); !ok || v != 42 {
		t.Errorf("recovered cpu sample %v, want 42", v)
	}
}

// TestHistoryPrunesVanishedSeries drops the rings of adapters and cards that
// left the snapshot.
func TestHistoryPrunesVanishedSeries(t *testing.T) {
	snap := testSnapshot()
	src := &fakeSource{snap: snap, interval: time.Second}
	m := New(src)
	m.SetSize(120, 40)
	advance(src)
	m.Refresh()
	if len(m.hist.down) != 3 || len(m.hist.up) != 3 || len(m.hist.gpus) != 1 {
		t.Fatalf("after one sample: %d down, %d up, %d gpu rings",
			len(m.hist.down), len(m.hist.up), len(m.hist.gpus))
	}

	src.snap.Net = snap.Net[:1]
	src.snap.GPUs = nil
	advance(src)
	m.Refresh()
	if len(m.hist.down) != 1 || len(m.hist.up) != 1 {
		t.Errorf("adapter rings left: %d down, %d up", len(m.hist.down), len(m.hist.up))
	}
	if _, ok := m.hist.down["Ethernet"]; !ok {
		t.Error("the surviving adapter lost its ring")
	}
	if len(m.hist.gpus) != 0 {
		t.Errorf("%d gpu rings left after the card went away", len(m.hist.gpus))
	}
}

// TestHistoryKeysGPUsByIndexAndName makes sure a replacement card does not
// inherit the graph of the one it replaced.
func TestHistoryKeysGPUsByIndexAndName(t *testing.T) {
	snap := testSnapshot()
	src := &fakeSource{snap: snap, interval: time.Second}
	m := New(src)
	m.SetSize(120, 40)
	advance(src)
	m.Refresh()

	old := keyOf(snap.GPUs[0])
	src.snap.GPUs = []metrics.GPU{{Index: 0, Name: "NVIDIA GeForce RTX 4070", UtilPct: 12}}
	advance(src)
	m.Refresh()

	if _, ok := m.hist.gpus[old]; ok {
		t.Error("the old card kept its ring")
	}
	ring, ok := m.hist.gpus[keyOf(src.snap.GPUs[0])]
	if !ok {
		t.Fatal("the new card has no ring")
	}
	if ring.util.Len() != 1 {
		t.Errorf("new card ring holds %d samples, want 1", ring.util.Len())
	}
}

// TestHistoryCapacityFollowsLayout ties the ring size to the rects the frame
// really draws: hiding the cpu panel moves the remaining panels up, so the
// widest graph shrinks and the rings must shrink with it.
func TestHistoryCapacityFollowsLayout(t *testing.T) {
	m := newDashboardTestModel(testSnapshot(), 120, 40)
	m.SetSize(120, 40)
	if got, want := m.hist.cpu.Cap(), historyCap(m.lay); got != want {
		t.Fatalf("capacity %d, want %d from the drawn layout", got, want)
	}
	if cpu := m.lay.Panels[PanelCPU]; historyCap(m.lay) != 2*(cpu.W-2) {
		t.Fatalf("capacity %d is not two samples per cpu graph cell (%d)", m.hist.cpu.Cap(), cpu.W-2)
	}
	all := m.hist.cpu.Cap()

	pressKey(m, "1") // cpu off: mem|disks take the whole left column
	if got, want := m.hist.cpu.Cap(), historyCap(m.lay); got != want {
		t.Fatalf("after hiding cpu: capacity %d, want %d", got, want)
	}
	if m.hist.cpu.Cap() >= all {
		t.Errorf("after hiding cpu the rings did not shrink: %d >= %d", m.hist.cpu.Cap(), all)
	}
}

// TestHistoryCapacityFollowsGPUPresence: losing the card drops the gpu panel, so
// the layout (and the ring capacity) changes on the next sample.
func TestHistoryCapacityFollowsGPUPresence(t *testing.T) {
	src := &fakeSource{snap: testSnapshot(), interval: time.Second}
	m := NewWithOptions(src, Options{Layout: string(dashboardMode)})
	m.visible = AllPanels() &^ (panelBit(PanelCPU) | panelBit(PanelNet))
	m.SetSize(300, 80)
	withGPU := m.hist.cpu.Cap()
	if want := historyCap(layout(300, 80, m.visiblePanels())); withGPU != want {
		t.Fatalf("capacity %d, want %d", withGPU, want)
	}

	src.snap.GPUs = nil
	advance(src)
	m.Refresh()
	without := m.hist.cpu.Cap()
	if want := historyCap(layout(300, 80, m.visiblePanels())); without != want {
		t.Fatalf("after losing the GPU: capacity %d, want %d", without, want)
	}
	if without == withGPU {
		t.Errorf("capacity did not follow the gpu panel: %d both times", without)
	}
}

func TestPercentScale(t *testing.T) {
	for _, c := range []struct {
		vals []float64
		want float64
	}{
		{nil, 10},
		{[]float64{2, 5, math.NaN()}, 10},
		{[]float64{9}, 25},
		{[]float64{30}, 50},
		{[]float64{60}, 100},
		{[]float64{100, math.Inf(1)}, 100},
	} {
		if got := percentScale(c.vals); got != c.want {
			t.Errorf("percentScale(%v) = %v, want %v", c.vals, got, c.want)
		}
	}
}
