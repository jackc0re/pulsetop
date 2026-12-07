package collect

import (
	"context"
	"errors"
	"testing"

	"github.com/shirou/gopsutil/v4/mem"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

var _ Collector = (*Mem)(nil)

// newScriptedMem wires a Mem collector to fake gopsutil functions.
func newScriptedMem(vm *mem.VirtualMemoryStat, sw *mem.SwapMemoryStat, vmErr, swErr error) *Mem {
	m := NewMem()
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
	return m
}

func TestMemCollect(t *testing.T) {
	const gib = uint64(1) << 30
	m := newScriptedMem(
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
		m := newScriptedMem(
			&mem.VirtualMemoryStat{Total: 16 * gib, Used: 20 * gib},
			&mem.SwapMemoryStat{Total: 0, Used: 0, UsedPercent: 0},
			nil, nil,
		)
		var s metrics.Snapshot
		if err := m.Collect(context.Background(), &s); err != nil {
			t.Fatalf("Collect: %v", err)
		}
		approx(t, "UsedPct", s.Mem.UsedPct, 100, 1e-9)
	})
	t.Run("no total falls back to source percent", func(t *testing.T) {
		m := newScriptedMem(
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

func TestMemSwapErrorIsNotFatal(t *testing.T) {
	m := newScriptedMem(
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

func TestMemVirtualError(t *testing.T) {
	m := newScriptedMem(nil, nil, errors.New("GlobalMemoryStatusEx failed"), nil)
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
