package collect

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/net"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

var _ Collector = (*Net)(nil)

// fakeIOCounters is a scripted net.IOCounters; the last sample repeats.
type fakeIOCounters struct {
	samples [][]net.IOCountersStat
	err     error

	calls      int
	lastPernic bool
}

func (f *fakeIOCounters) io(_ context.Context, pernic bool) ([]net.IOCountersStat, error) {
	f.calls++
	f.lastPernic = pernic
	if f.err != nil {
		return nil, f.err
	}
	if len(f.samples) == 0 {
		return nil, nil
	}
	return f.samples[min(f.calls-1, len(f.samples)-1)], nil
}

// newScriptedNet wires a Net collector to fake counters and a manual clock.
func newScriptedNet(samples ...[]net.IOCountersStat) (*Net, *fakeIOCounters, *stepClock) {
	f := &fakeIOCounters{samples: samples}
	clk := newStepClock()
	n := NewNet()
	n.ioCounters = f.io
	n.now = clk.now
	return n, f, clk
}

// collectNet runs one sample and returns the resulting adapter list.
func collectNet(t *testing.T, n *Net) []metrics.NetIface {
	t.Helper()
	var s metrics.Snapshot
	if err := n.Collect(context.Background(), &s); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	return s.Net
}

func TestNetFirstSampleFilters(t *testing.T) {
	n, f, _ := newScriptedNet([]net.IOCountersStat{
		{Name: "Loopback Pseudo-Interface 1", BytesRecv: 5000, BytesSent: 5000},
		{Name: "Ethernet", BytesRecv: 1000, BytesSent: 2000},
		{Name: "vEthernet (Idle)", BytesRecv: 0, BytesSent: 0},
	})

	got := collectNet(t, n)
	if !f.lastPernic {
		t.Fatal("IOCounters must be called with pernic=true")
	}
	if len(got) != 1 || got[0].Name != "Ethernet" {
		t.Fatalf("adapters = %+v, want only Ethernet", got)
	}
	if got[0].RxBps != 0 || got[0].TxBps != 0 || got[0].RxTotal != 0 || got[0].TxTotal != 0 {
		t.Fatalf("first sample must be silent: %+v", got[0])
	}
}

// TestNetZeroCounterBaseline checks that an adapter with no traffic yet keeps a
// baseline: the first bytes after it comes up are a proper delta, not a lost
// sample or a bogus burst.
func TestNetZeroCounterBaseline(t *testing.T) {
	n, _, clk := newScriptedNet(
		[]net.IOCountersStat{{Name: "Wi-Fi", BytesRecv: 0, BytesSent: 0}},
		[]net.IOCountersStat{{Name: "Wi-Fi", BytesRecv: 1000, BytesSent: 400}},
		[]net.IOCountersStat{{Name: "Wi-Fi", BytesRecv: 3000, BytesSent: 1400}},
	)

	if got := collectNet(t, n); len(got) != 0 {
		t.Fatalf("adapters = %+v, want none for an all-zero adapter", got)
	}

	clk.advance(time.Second)
	got := collectNet(t, n)
	if len(got) != 1 {
		t.Fatalf("adapters = %+v, want Wi-Fi", got)
	}
	approx(t, "RxBps", got[0].RxBps, 1000, 1e-9)
	approx(t, "TxBps", got[0].TxBps, 400, 1e-9)
	if got[0].RxTotal != 1000 || got[0].TxTotal != 400 {
		t.Fatalf("totals = %d/%d, want 1000/400", got[0].RxTotal, got[0].TxTotal)
	}

	clk.advance(time.Second)
	got = collectNet(t, n)
	approx(t, "RxBps", got[0].RxBps, 2000, 1e-9)
	if got[0].RxTotal != 3000 || got[0].TxTotal != 1400 {
		t.Fatalf("totals = %d/%d, want 3000/1400", got[0].RxTotal, got[0].TxTotal)
	}
}

func TestNetRatesUseRealElapsedTime(t *testing.T) {
	n, _, clk := newScriptedNet(
		[]net.IOCountersStat{
			{Name: "Ethernet", BytesRecv: 1000, BytesSent: 2000},
		},
		[]net.IOCountersStat{
			{Name: "Wi-Fi", BytesRecv: 500, BytesSent: 500},
			{Name: "Ethernet", BytesRecv: 6000, BytesSent: 7000},
		},
		[]net.IOCountersStat{
			{Name: "Wi-Fi", BytesRecv: 1500, BytesSent: 1500},
			{Name: "Ethernet", BytesRecv: 7000, BytesSent: 8000},
		},
	)

	collectNet(t, n) // baseline at t0

	clk.advance(2500 * time.Millisecond)
	got := collectNet(t, n)
	if len(got) != 2 || got[0].Name != "Ethernet" || got[1].Name != "Wi-Fi" {
		t.Fatalf("adapters = %+v, want sorted [Ethernet Wi-Fi]", got)
	}
	approx(t, "Ethernet RxBps", got[0].RxBps, 5000.0/2.5, 1e-9)
	approx(t, "Ethernet TxBps", got[0].TxBps, 5000.0/2.5, 1e-9)
	if got[0].RxTotal != 5000 || got[0].TxTotal != 5000 {
		t.Fatalf("Ethernet totals = %d/%d", got[0].RxTotal, got[0].TxTotal)
	}
	// A newly appeared adapter has no baseline: rate 0, no bogus total.
	if got[1].RxBps != 0 || got[1].TxBps != 0 || got[1].RxTotal != 0 || got[1].TxTotal != 0 {
		t.Fatalf("new adapter must start silent: %+v", got[1])
	}

	clk.advance(500 * time.Millisecond)
	got = collectNet(t, n)
	approx(t, "Ethernet RxBps", got[0].RxBps, 1000.0/0.5, 1e-9)
	approx(t, "Ethernet TxBps", got[0].TxBps, 1000.0/0.5, 1e-9)
	if got[0].RxTotal != 6000 || got[0].TxTotal != 6000 {
		t.Fatalf("Ethernet totals = %d/%d", got[0].RxTotal, got[0].TxTotal)
	}
	approx(t, "Wi-Fi RxBps", got[1].RxBps, 1000.0/0.5, 1e-9)
}

func TestNetCounterReset(t *testing.T) {
	n, _, clk := newScriptedNet(
		[]net.IOCountersStat{{Name: "Ethernet", BytesRecv: 1000, BytesSent: 1000}},
		[]net.IOCountersStat{{Name: "Ethernet", BytesRecv: 5000, BytesSent: 6000}},
		// Adapter re-enabled: counters start over.
		[]net.IOCountersStat{{Name: "Ethernet", BytesRecv: 100, BytesSent: 200}},
		[]net.IOCountersStat{{Name: "Ethernet", BytesRecv: 1100, BytesSent: 1200}},
	)

	collectNet(t, n) // baseline
	clk.advance(time.Second)
	got := collectNet(t, n)
	approx(t, "RxBps", got[0].RxBps, 4000, 1e-9)
	approx(t, "TxBps", got[0].TxBps, 5000, 1e-9)
	if got[0].RxTotal != 4000 || got[0].TxTotal != 5000 {
		t.Fatalf("totals = %d/%d", got[0].RxTotal, got[0].TxTotal)
	}

	clk.advance(time.Second)
	got = collectNet(t, n)
	if got[0].RxBps != 0 || got[0].TxBps != 0 {
		t.Fatalf("reset must yield rate 0, got %+v", got[0])
	}
	if got[0].RxTotal != 4000 || got[0].TxTotal != 5000 {
		t.Fatalf("reset must not change totals: %d/%d", got[0].RxTotal, got[0].TxTotal)
	}

	clk.advance(time.Second)
	got = collectNet(t, n)
	approx(t, "RxBps after reset", got[0].RxBps, 1000, 1e-9)
	approx(t, "TxBps after reset", got[0].TxBps, 1000, 1e-9)
	if got[0].RxTotal != 5000 || got[0].TxTotal != 6000 {
		t.Fatalf("totals after reset = %d/%d", got[0].RxTotal, got[0].TxTotal)
	}
}

func TestNetAdapterDisappearsAndReturns(t *testing.T) {
	n, _, clk := newScriptedNet(
		[]net.IOCountersStat{{Name: "Ethernet", BytesRecv: 1000}},
		[]net.IOCountersStat{{Name: "Ethernet", BytesRecv: 3000}},
		nil, // unplugged: disappears from the list
		[]net.IOCountersStat{{Name: "Ethernet", BytesRecv: 4000}},
	)

	collectNet(t, n)
	clk.advance(time.Second)
	got := collectNet(t, n)
	if got[0].RxTotal != 2000 {
		t.Fatalf("RxTotal = %d, want 2000", got[0].RxTotal)
	}

	clk.advance(time.Second)
	if got = collectNet(t, n); len(got) != 0 {
		t.Fatalf("adapters = %+v, want none", got)
	}

	clk.advance(time.Second)
	got = collectNet(t, n)
	if len(got) != 1 {
		t.Fatalf("adapters = %+v", got)
	}
	// Session totals survive; the rate restarts from a fresh baseline.
	if got[0].RxTotal != 2000 {
		t.Fatalf("RxTotal = %d, want 2000", got[0].RxTotal)
	}
	if got[0].RxBps != 0 {
		t.Fatalf("RxBps = %v, want 0 for a re-appearing adapter", got[0].RxBps)
	}
}

func TestNetError(t *testing.T) {
	n, f, _ := newScriptedNet()
	f.err = errors.New("GetIfTable2 failed")
	if err := n.Collect(context.Background(), &metrics.Snapshot{}); err == nil {
		t.Fatal("want error")
	}
}

func TestNetSmoke(t *testing.T) {
	n := NewNet()
	var first metrics.Snapshot
	if err := n.Collect(context.Background(), &first); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	for _, v := range first.Net {
		if v.RxBps != 0 || v.TxBps != 0 {
			t.Fatalf("first sample rate on %s = %v/%v", v.Name, v.RxBps, v.TxBps)
		}
	}

	time.Sleep(50 * time.Millisecond)
	var second metrics.Snapshot
	if err := n.Collect(context.Background(), &second); err != nil {
		t.Fatalf("second Collect: %v", err)
	}
	for i, v := range second.Net {
		if v.Name == "" {
			t.Fatalf("adapter %d has no name", i)
		}
		if v.RxBps < 0 || v.TxBps < 0 {
			t.Fatalf("%s: negative rate %v/%v", v.Name, v.RxBps, v.TxBps)
		}
		if i > 0 && second.Net[i-1].Name > v.Name {
			t.Fatalf("adapters not sorted: %q after %q", v.Name, second.Net[i-1].Name)
		}
	}
}
