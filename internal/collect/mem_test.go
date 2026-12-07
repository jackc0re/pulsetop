package collect

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/mem"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

var _ Collector = (*Mem)(nil)

// newScriptedMem wires a Mem collector to fake gopsutil functions and a manual
// clock (used only by the swap circuit breaker).
func newScriptedMem(vm *mem.VirtualMemoryStat, sw *mem.SwapMemoryStat, vmErr, swErr error) (*Mem, *stepClock) {
	clk := newStepClock()
	m := NewMem()
	m.now = clk.now
	m.virtual = func(context.Context) (*mem.VirtualMemoryStat, error) {
		if vmErr != nil {
			return nil, vmErr
		}
		return vm, nil
	}
	m.swap = func(context.Context) (*mem.SwapMemoryStat, error) {
		if swErr != nil {
			return nil, swErr
		}
		return sw, nil
	}
	return m, clk
}

func TestMemCollect(t *testing.T) {
	const gib = uint64(1) << 30
	m, _ := newScriptedMem(
		&mem.VirtualMemoryStat{
			Total: 16 * gib, Used: 4 * gib, Available: 12 * gib,
			UsedPercent: 99, // deliberately wrong: the collector must compute it
		},
		&mem.SwapMemoryStat{
			Total: 2 * gib, Used: gib,
			UsedPercent: 99,
		},
		nil, nil,
	)

	var s metrics.Snapshot
	if err := m.Collect(context.Background(), &s); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	want := metrics.Mem{
		Total:     16 * gib,
		Used:      4 * gib,
		Available: 12 * gib,
		SwapTotal: 2 * gib,
		SwapUsed:  gib,
	}
	got := s.Mem
	got.UsedPct, got.SwapPct = 0, 0
	if got != want {
		t.Fatalf("Mem = %+v, want %+v", got, want)
	}
	approx(t, "UsedPct", s.Mem.UsedPct, 25, 1e-9)
	approx(t, "SwapPct", s.Mem.SwapPct, 50, 1e-9)
}

func TestMemPercentGuards(t *testing.T) {
	const gib = uint64(1) << 30
	t.Run("used exceeds total clamps", func(t *testing.T) {
		m, _ := newScriptedMem(
			&mem.VirtualMemoryStat{Total: 16 * gib, Used: 20 * gib},
			&mem.SwapMemoryStat{},
			nil, nil,
		)
		var s metrics.Snapshot
		if err := m.Collect(context.Background(), &s); err != nil {
			t.Fatalf("Collect: %v", err)
		}
		approx(t, "UsedPct", s.Mem.UsedPct, 100, 1e-9)
	})
	t.Run("no total falls back to source percent", func(t *testing.T) {
		m, _ := newScriptedMem(
			&mem.VirtualMemoryStat{UsedPercent: 43.5},
			&mem.SwapMemoryStat{UsedPercent: 12.5},
			nil, nil,
		)
		var s metrics.Snapshot
		if err := m.Collect(context.Background(), &s); err != nil {
			t.Fatalf("Collect: %v", err)
		}
		approx(t, "UsedPct", s.Mem.UsedPct, 43.5, 1e-9)
		approx(t, "SwapPct", s.Mem.SwapPct, 12.5, 1e-9)
	})
}

func TestMemSwapImplausible(t *testing.T) {
	const gib = uint64(1) << 30
	vm := &mem.VirtualMemoryStat{Total: 8 * gib, Used: 2 * gib, Available: 6 * gib}

	tests := []struct {
		name string
		swap *mem.SwapMemoryStat
	}{
		{"used greater than total", &mem.SwapMemoryStat{Total: 2 * gib, Used: 3 * gib, UsedPercent: 150}},
		{"total beyond any pagefile", &mem.SwapMemoryStat{Total: maxSwapTotal + 1, Used: 1, UsedPercent: 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := newScriptedMem(vm, tt.swap, nil, nil)
			var s metrics.Snapshot
			if err := m.Collect(context.Background(), &s); err != nil {
				t.Fatalf("Collect: %v", err)
			}
			if s.Mem.Total != 8*gib {
				t.Fatalf("Mem.Total = %d", s.Mem.Total)
			}
			if s.Mem.SwapTotal != 0 || s.Mem.SwapUsed != 0 || s.Mem.SwapPct != 0 {
				t.Fatalf("implausible swap reported: %+v", s.Mem)
			}
		})
	}
}

func TestMemSwapErrorIsNotFatal(t *testing.T) {
	m, _ := newScriptedMem(
		&mem.VirtualMemoryStat{Total: 8 << 30, Used: 2 << 30, Available: 6 << 30},
		nil,
		nil, errors.New("no pagefile"),
	)
	var s metrics.Snapshot
	if err := m.Collect(context.Background(), &s); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if s.Mem.Total != 8<<30 || s.Mem.SwapTotal != 0 || s.Mem.SwapPct != 0 {
		t.Fatalf("Mem = %+v", s.Mem)
	}
}

func TestMemSwapBreaker(t *testing.T) {
	const gib = uint64(1) << 30
	m, clk := newScriptedMem(
		&mem.VirtualMemoryStat{Total: 8 * gib, Used: 2 * gib, Available: 6 * gib},
		nil, nil, nil,
	)
	swapCalls := 0
	m.swap = func(context.Context) (*mem.SwapMemoryStat, error) {
		swapCalls++
		return nil, errors.New("paging counter missing")
	}

	collect := func() {
		t.Helper()
		var s metrics.Snapshot
		if err := m.Collect(context.Background(), &s); err != nil {
			t.Fatalf("Collect: %v", err)
		}
		if s.Mem.Total != 8*gib {
			t.Fatalf("memory missing while swap fails: %+v", s.Mem)
		}
	}

	// Three failures open the breaker; the following samples do not even call
	// the leaky gopsutil swap function.
	for i := 0; i < 5; i++ {
		collect()
	}
	if swapCalls != swapErrorLimit {
		t.Fatalf("swap calls = %d, want %d", swapCalls, swapErrorLimit)
	}

	// After the pause it is tried again (and fails, so it pauses again).
	clk.advance(swapRetryDelay + time.Second)
	collect()
	if swapCalls != swapErrorLimit+1 {
		t.Fatalf("swap calls after pause = %d, want %d", swapCalls, swapErrorLimit+1)
	}
	collect()
	collect()
	if swapCalls != swapErrorLimit+3 {
		t.Fatalf("swap calls = %d, want %d", swapCalls, swapErrorLimit+3)
	}
	// Breaker open again: no more calls.
	collect()
	if swapCalls != swapErrorLimit+3 {
		t.Fatalf("swap calls = %d, want %d (breaker should be open)", swapCalls, swapErrorLimit+3)
	}
}

func TestMemSwapRecoversAfterFailures(t *testing.T) {
	const gib = uint64(1) << 30
	m, _ := newScriptedMem(
		&mem.VirtualMemoryStat{Total: 8 * gib, Used: 2 * gib, Available: 6 * gib},
		&mem.SwapMemoryStat{Total: gib, Used: gib / 2},
		nil, nil,
	)
	fails := 2
	m.swap = func(ctx context.Context) (*mem.SwapMemoryStat, error) {
		if fails > 0 {
			fails--
			return nil, errors.New("transient")
		}
		return &mem.SwapMemoryStat{Total: gib, Used: gib / 2}, nil
	}

	var s metrics.Snapshot
	for i := 0; i < 3; i++ {
		if err := m.Collect(context.Background(), &s); err != nil {
			t.Fatalf("Collect %d: %v", i, err)
		}
	}
	if s.Mem.SwapTotal != gib || s.Mem.SwapUsed != gib/2 {
		t.Fatalf("swap not reported after recovery: %+v", s.Mem)
	}
	approx(t, "SwapPct", s.Mem.SwapPct, 50, 1e-9)
}

func TestMemVirtualError(t *testing.T) {
	m, _ := newScriptedMem(nil, nil, errors.New("GlobalMemoryStatusEx failed"), nil)
	if err := m.Collect(context.Background(), &metrics.Snapshot{}); err == nil {
		t.Fatal("want error")
	}
}

func TestMemSmoke(t *testing.T) {
	m := NewMem()
	var s metrics.Snapshot
	if err := m.Collect(context.Background(), &s); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if s.Mem.Total == 0 {
		t.Fatal("Mem.Total = 0")
	}
	if s.Mem.Used > s.Mem.Total {
		t.Fatalf("Used %d > Total %d", s.Mem.Used, s.Mem.Total)
	}
	if p := s.Mem.UsedPct; p < 0 || p > 100 {
		t.Fatalf("UsedPct = %v", p)
	}
	if s.Mem.SwapTotal > 0 {
		if p := s.Mem.SwapPct; p < 0 || p > 100 {
			t.Fatalf("SwapPct = %v", p)
		}
	}
}
