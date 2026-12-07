package collect

import (
	"context"
	"errors"
	"math"

	"github.com/shirou/gopsutil/v4/mem"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

// Mem samples physical memory and the swap/pagefile. The gopsutil functions
// are injectable so tests can use fake counters.
type Mem struct {
	virtual func(ctx context.Context) (*mem.VirtualMemoryStat, error)
	swap    func(ctx context.Context) (*mem.SwapMemoryStat, error)
}

// NewMem returns a memory collector.
func NewMem() *Mem {
	return &Mem{
		virtual: mem.VirtualMemoryWithContext,
		swap:    mem.SwapMemoryWithContext,
	}
}

// Name identifies the collector in Snapshot.Errors.
func (m *Mem) Name() string { return "mem" }

// Fields lists the Snapshot fields this collector owns.
func (m *Mem) Fields() metrics.Field { return metrics.FieldMem }

// Collect samples memory and writes metrics.Snapshot.Mem.
func (m *Mem) Collect(ctx context.Context, s *metrics.Snapshot) error {
	vm, err := m.virtual(ctx)
	if err != nil {
		return err
	}
	if vm == nil {
		return errors.New("mem: no virtual memory stats")
	}

	out := metrics.Mem{
		Total:     vm.Total,
		Used:      vm.Used,
		Available: vm.Available,
		UsedPct:   pctOf(vm.Used, vm.Total, vm.UsedPercent),
	}
	// Swap is best effort: a machine without a pagefile must still show memory,
	// so a swap error leaves the swap fields zero instead of failing the sample.
	if sw, err := m.swap(ctx); err == nil && sw != nil {
		out.SwapTotal = sw.Total
		out.SwapUsed = sw.Used
		out.SwapPct = pctOf(sw.Used, sw.Total, sw.UsedPercent)
	}
	s.Mem = out
	return nil
}

// clampPct limits a percentage to 0–100 and turns NaN into 0.
func clampPct(v float64) float64 {
	switch {
	case math.IsNaN(v) || v < 0:
		return 0
	case v > 100:
		return 100
	default:
		return v
	}
}

// pctOf returns used/total as a percentage, falling back to the source's own
// percentage when total is unknown (0).
func pctOf(used, total uint64, fallback float64) float64 {
	if total == 0 {
		return clampPct(fallback)
	}
	return clampPct(float64(used) / float64(total) * 100)
}
