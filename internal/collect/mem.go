package collect

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/shirou/gopsutil/v4/mem"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

const (
	// maxSwapTotal is a sanity ceiling for the pagefile/swap size (1 PiB).
	// Anything larger is a garbage counter, not a real swap file.
	maxSwapTotal = uint64(1) << 50
	// swapErrorLimit and swapRetryDelay form a short circuit breaker: gopsutil
	// leaks a PDH query on every failed swap read when the paging counter is
	// missing, so after a few consecutive failures the swap source is left
	// alone for a while.
	swapErrorLimit = 3
	swapRetryDelay = 5 * time.Minute
)

// Mem samples physical memory and the swap/pagefile. The gopsutil functions
// and the clock are injectable so tests can use fake counters.
type Mem struct {
	virtual func(ctx context.Context) (*mem.VirtualMemoryStat, error)
	swap    func(ctx context.Context) (*mem.SwapMemoryStat, error)
	now     func() time.Time

	swapErrs    int       // consecutive swap failures
	swapPauseTo time.Time // while after this, swap is not queried at all
}

// NewMem returns a memory collector.
func NewMem() *Mem {
	return &Mem{
		virtual: mem.VirtualMemoryWithContext,
		swap:    mem.SwapMemoryWithContext,
		now:     time.Now,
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
	// so an unavailable swap source leaves the swap fields zero.
	if sw := m.readSwap(ctx); sw != nil {
		out.SwapTotal = sw.Total
		out.SwapUsed = sw.Used
		out.SwapPct = pctOf(sw.Used, sw.Total, sw.UsedPercent)
	}
	s.Mem = out
	return nil
}

// readSwap returns the swap stats, or nil when swap is unavailable: the read
// failed, the breaker is open, the source returned nothing, or the numbers are
// implausible (used > total, or a total beyond any real pagefile).
func (m *Mem) readSwap(ctx context.Context) *mem.SwapMemoryStat {
	if m.now().Before(m.swapPauseTo) {
		return nil
	}
	m.swapPauseTo = time.Time{}

	sw, err := m.swap(ctx)
	if err != nil || sw == nil {
		m.swapErrs++
		if m.swapErrs >= swapErrorLimit {
			m.swapErrs = 0
			m.swapPauseTo = m.now().Add(swapRetryDelay)
		}
		return nil
	}
	m.swapErrs = 0

	if sw.Used > sw.Total || sw.Total > maxSwapTotal {
		return nil
	}
	return sw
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
