package collect

import (
	"context"
	"errors"

	"github.com/shirou/gopsutil/v4/cpu"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

// CPU samples processor load from kernel time counters (NtQuerySystemInformation
// on Windows, /proc/stat on Linux). Percentages are deltas between two samples,
// so the first Collect only establishes the baseline and reports 0 %.
//
// Windows note: gopsutil's windows implementation already subtracts Idle from
// System (System = KernelTime - IdleTime, because the kernel counter includes
// idle time). Summing System and Idle is therefore the real whole-machine
// total there, and busy % = delta(total-idle)/delta(total) matches Task
// Manager. One known quirk: gopsutil also reports Irq = InterruptTime, which is
// already part of KernelTime (and thus of System), so cpuTotal counts interrupt
// time twice. Measured effect on this machine: +0.2–0.5 percentage points
// versus Task Manager's own counter (typeperf "\Processor(_Total)\% Processor
// Time"), i.e. noise level. The total formula stays as the brief specifies.
type CPU struct {
	times  func(ctx context.Context, percpu bool) ([]cpu.TimesStat, error)
	info   func(ctx context.Context) ([]cpu.InfoStat, error)
	counts func(ctx context.Context, logical bool) (int, error)

	// static caches the slow, unchanging facts (WMI/registry lookups).
	static   bool
	model    string
	physical int
	logical  int
	freqMHz  float64

	havePrev  bool
	prevTotal cpu.TimesStat
	prevPer   []cpu.TimesStat
}

// NewCPU returns a CPU collector.
func NewCPU() *CPU {
	return &CPU{
		times:  cpu.TimesWithContext,
		info:   cpu.InfoWithContext,
		counts: cpu.CountsWithContext,
	}
}

// Name identifies the collector in Snapshot.Errors.
func (c *CPU) Name() string { return "cpu" }

// Fields lists the Snapshot fields this collector owns.
func (c *CPU) Fields() metrics.Field { return metrics.FieldCPU }

// Collect samples the CPU and writes metrics.Snapshot.CPU.
func (c *CPU) Collect(ctx context.Context, s *metrics.Snapshot) error {
	if !c.static {
		c.loadStatic(ctx)
	}

	total, err := c.times(ctx, false)
	if err != nil {
		return err
	}
	if len(total) == 0 {
		return errors.New("cpu: no total times returned")
	}
	perCore, err := c.times(ctx, true)
	if err != nil {
		return err
	}

	out := metrics.CPU{
		Model:         c.model,
		PhysicalCores: c.physical,
		LogicalCores:  c.logical,
		FreqMHz:       c.freqMHz,
	}
	// cpu.Counts supplies the advertised core count, but the per-core samples
	// are what we actually publish, and the count can change at runtime
	// (hot-plug, VM resize). Keep len(PerCorePct) == LogicalCores, which the
	// UI relies on, and fall back to the counts only when there are no samples.
	if len(perCore) > 0 {
		out.LogicalCores = len(perCore)
	}
	out.PerCorePct = make([]float64, len(perCore))

	if c.havePrev {
		// A changed core count (hot-plug, VM resize) is a discontinuity for the
		// whole sample, not just for the cores that appeared: report 0 % for
		// this sample and start over rather than mixing incomparable counters.
		if len(c.prevPer) == len(perCore) {
			out.TotalPct = busyPct(c.prevTotal, total[0])
			for i := range perCore {
				out.PerCorePct[i] = busyPct(c.prevPer[i], perCore[i])
			}
		}
	}

	c.havePrev = true
	c.prevTotal = total[0]
	c.prevPer = perCore
	s.CPU = out
	return nil
}

// loadStatic fetches Model, core counts and clock once. It stays uncached when
// cpu.Info fails so a transient error does not leave the model empty forever.
func (c *CPU) loadStatic(ctx context.Context) {
	infos, err := c.info(ctx)
	if err != nil || len(infos) == 0 {
		return
	}
	c.model = infos[0].ModelName
	c.freqMHz = infos[0].Mhz
	c.static = true

	if n, err := c.counts(ctx, true); err == nil && n > 0 {
		c.logical = n
	}
	if n, err := c.counts(ctx, false); err == nil && n > 0 {
		c.physical = n
	}
}

// cpuTotal is the sum of every counter that contributes to wall-clock time.
// On Windows gopsutil reports System = KernelTime - IdleTime, which already
// includes InterruptTime (also exposed as Irq), so Irq is left out to avoid
// counting it twice: User+System+Idle is exactly what Task Manager uses.
// Nice/Iowait/Softirq/Steal are always 0 on Windows. (Linux's /proc/stat has
// different semantics and needs its own total when that port is added.)
func cpuTotal(t cpu.TimesStat) float64 {
	return t.User + t.System + t.Idle + t.Nice + t.Iowait + t.Softirq + t.Steal
}

// busyPct is the busy share of the time elapsed between two samples, clamped
// to 0–100. Any counter that cannot be trusted — no progress, a reset, an idle
// counter that went backwards, or more idle time than total time — yields 0
// instead of a NaN, a negative value or a bogus 100 %.
func busyPct(prev, cur cpu.TimesStat) float64 {
	dt := cpuTotal(cur) - cpuTotal(prev)
	if dt <= 0 {
		return 0
	}
	idle := cur.Idle - prev.Idle
	if idle < 0 {
		return 0 // idle went backwards: a reset, not "more than fully busy"
	}
	busy := dt - idle
	if busy < 0 {
		return 0 // idle grew by more than the whole sample: counters disagree
	}
	return clampPct(busy / dt * 100)
}
