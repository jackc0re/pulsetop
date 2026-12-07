package ui

import (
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
	if got := m.hist.gpuRing(0).Len(); got != 1 {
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
