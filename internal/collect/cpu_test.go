package collect

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

var _ Collector = (*CPU)(nil)

// approx fails when got is outside want±tol.
func approx(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Fatalf("%s = %v, want %v (±%v)", what, got, want, tol)
	}
}

// fakeTimes is a scripted cpu.TimesWithContext. It returns the next sample per
// call and keeps repeating the last one once the script is exhausted.
type fakeTimes struct {
	total   []cpu.TimesStat
	perCore [][]cpu.TimesStat
	err     error

	totalCalls int
	perCalls   int
}

func (f *fakeTimes) times(_ context.Context, percpu bool) ([]cpu.TimesStat, error) {
	if f.err != nil {
		return nil, f.err
	}
	if percpu {
		n := f.perCalls
		f.perCalls++
		if len(f.perCore) == 0 {
			return nil, nil
		}
		return f.perCore[min(n, len(f.perCore)-1)], nil
	}
	n := f.totalCalls
	f.totalCalls++
	if len(f.total) == 0 {
		return nil, nil
	}
	return []cpu.TimesStat{f.total[min(n, len(f.total)-1)]}, nil
}

// fakeCPUMeta stubs cpu.Info and cpu.Counts and counts the calls.
type fakeCPUMeta struct {
	model    string
	mhz      float64
	logical  int
	physical int
	err      error

	infoCalls   int
	countsCalls int
}

func (f *fakeCPUMeta) info(context.Context) ([]cpu.InfoStat, error) {
	f.infoCalls++
	if f.err != nil {
		return nil, f.err
	}
	return []cpu.InfoStat{{ModelName: f.model, Mhz: f.mhz}}, nil
}

func (f *fakeCPUMeta) counts(_ context.Context, logical bool) (int, error) {
	f.countsCalls++
	if f.err != nil {
		return 0, f.err
	}
	if logical {
		return f.logical, nil
	}
	return f.physical, nil
}

// newScriptedCPU wires a CPU collector to scripted fake sources.
func newScriptedCPU(times *fakeTimes) (*CPU, *fakeCPUMeta) {
	meta := &fakeCPUMeta{model: "Fake Ryzen 9", mhz: 3600, logical: 2, physical: 1}
	c := NewCPU()
	c.times = times.times
	c.info = meta.info
	c.counts = meta.counts
	return c, meta
}

func TestCPUBusyPct(t *testing.T) {
	tests := []struct {
		name string
		prev cpu.TimesStat
		cur  cpu.TimesStat
		want float64
	}{
		{
			name: "three quarters busy",
			prev: cpu.TimesStat{Idle: 100, User: 100}, // total 200
			cur:  cpu.TimesStat{Idle: 150, User: 250}, // total 400: +200 wall, +50 idle
			want: 75,
		},
		{
			name: "idle only",
			prev: cpu.TimesStat{Idle: 100},
			cur:  cpu.TimesStat{Idle: 200},
			want: 0,
		},
		{
			name: "fully busy",
			prev: cpu.TimesStat{},
			cur:  cpu.TimesStat{User: 100},
			want: 100,
		},
		{
			// The idle counter went backwards: that is a reset, not a
			// "more than fully busy" sample, so report 0 instead of 100.
			name: "negative idle delta is a reset",
			prev: cpu.TimesStat{Idle: 100, User: 100},
			cur:  cpu.TimesStat{Idle: 50, User: 300},
			want: 0,
		},
		{
			// Idle grew by more than the whole sample: the counters disagree
			// (reset mid-interval), so there is no meaningful percentage.
			name: "idle delta larger than total delta",
			prev: cpu.TimesStat{Idle: 0, User: 100},
			cur:  cpu.TimesStat{Idle: 150, User: 0},
			want: 0,
		},
		{
			name: "no progress",
			prev: cpu.TimesStat{Idle: 100, User: 100},
			cur:  cpu.TimesStat{Idle: 100, User: 100},
			want: 0,
		},
		{
			// Windows: Irq (InterruptTime) is already inside System, so it
			// must not add to the total: 50 busy of 100 wall = 50 %.
			name: "irq not double counted",
			prev: cpu.TimesStat{},
			cur:  cpu.TimesStat{Idle: 50, User: 30, System: 20, Irq: 10},
			want: 50,
		},
		{
			name: "counter reset",
			prev: cpu.TimesStat{Idle: 1000, User: 500},
			cur:  cpu.TimesStat{Idle: 400, User: 100},
			want: 0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := busyPct(tt.prev, tt.cur)
			approx(t, "busyPct", got, tt.want, 1e-9)
			if got < 0 || got > 100 {
				t.Fatalf("busyPct = %v, outside 0–100", got)
			}
		})
	}
}

func TestCPUFirstSampleAndBusyMath(t *testing.T) {
	times := &fakeTimes{
		total: []cpu.TimesStat{
			{Idle: 100, System: 50, User: 30}, // total 180
			{Idle: 200, System: 60, User: 90}, // total 350: +170 wall, +100 idle
		},
		perCore: [][]cpu.TimesStat{
			{
				{Idle: 50, System: 25, User: 15}, // total 90
				{Idle: 50, System: 25, User: 15}, // total 90
			},
			{
				{Idle: 100, System: 30, User: 45}, // total 175: +85 wall, +50 idle
				{Idle: 100, System: 30, User: 30}, // total 160: +70 wall, +50 idle
			},
		},
	}
	c, meta := newScriptedCPU(times)

	// First Collect only establishes the baseline.
	var first metrics.Snapshot
	if err := c.Collect(context.Background(), &first); err != nil {
		t.Fatalf("first Collect: %v", err)
	}
	if first.CPU.Model != "Fake Ryzen 9" {
		t.Fatalf("Model = %q", first.CPU.Model)
	}
	if first.CPU.LogicalCores != 2 || first.CPU.PhysicalCores != meta.physical {
		t.Fatalf("cores = %d/%d", first.CPU.PhysicalCores, first.CPU.LogicalCores)
	}
	approx(t, "FreqMHz", first.CPU.FreqMHz, 3600, 1e-9)
	if first.CPU.TotalPct != 0 {
		t.Fatalf("first TotalPct = %v, want 0", first.CPU.TotalPct)
	}
	if len(first.CPU.PerCorePct) != 2 || first.CPU.PerCorePct[0] != 0 || first.CPU.PerCorePct[1] != 0 {
		t.Fatalf("first PerCorePct = %v", first.CPU.PerCorePct)
	}

	var second metrics.Snapshot
	if err := c.Collect(context.Background(), &second); err != nil {
		t.Fatalf("second Collect: %v", err)
	}
	approx(t, "TotalPct", second.CPU.TotalPct, 70.0/170.0*100, 1e-9)
	if len(second.CPU.PerCorePct) != 2 {
		t.Fatalf("PerCorePct len = %d", len(second.CPU.PerCorePct))
	}
	approx(t, "PerCorePct[0]", second.CPU.PerCorePct[0], 35.0/85.0*100, 1e-9)
	approx(t, "PerCorePct[1]", second.CPU.PerCorePct[1], 20.0/70.0*100, 1e-9)
}

func TestCPUPerCoreCountChange(t *testing.T) {
	times := &fakeTimes{
		total: []cpu.TimesStat{
			{},
			{Idle: 100, User: 100},
			{Idle: 200, User: 300},
		},
		perCore: [][]cpu.TimesStat{
			{{Idle: 0}, {Idle: 0}},
			{{Idle: 100}, {Idle: 100}, {Idle: 100}},
			{{Idle: 150, User: 50}, {Idle: 200}, {Idle: 200}},
		},
	}
	c, _ := newScriptedCPU(times)

	for i := range 3 {
		var s metrics.Snapshot
		if err := c.Collect(context.Background(), &s); err != nil {
			t.Fatalf("Collect %d: %v", i, err)
		}
		switch i {
		case 0:
			if len(s.CPU.PerCorePct) != 2 || s.CPU.LogicalCores != 2 {
				t.Fatalf("collect 0: %v / %d", s.CPU.PerCorePct, s.CPU.LogicalCores)
			}
		case 1:
			// One more core: the baseline is reset, nothing is computed.
			if len(s.CPU.PerCorePct) != 3 || s.CPU.LogicalCores != 3 {
				t.Fatalf("collect 1: %v / %d", s.CPU.PerCorePct, s.CPU.LogicalCores)
			}
			for i, p := range s.CPU.PerCorePct {
				if p != 0 {
					t.Fatalf("collect 1: PerCorePct[%d] = %v, want 0 after resize", i, p)
				}
			}
			// A changed core count is a discontinuity for the whole sample: the
			// aggregate baseline is reset too, not just the per-core ones.
			approx(t, "collect 1 TotalPct", s.CPU.TotalPct, 0, 1e-9)
		case 2:
			// Baseline was refreshed, per-core deltas are real again.
			approx(t, "PerCorePct[0]", s.CPU.PerCorePct[0], 50, 1e-9)
			approx(t, "PerCorePct[1]", s.CPU.PerCorePct[1], 0, 1e-9)
			approx(t, "PerCorePct[2]", s.CPU.PerCorePct[2], 0, 1e-9)
			approx(t, "TotalPct", s.CPU.TotalPct, 200.0/300.0*100, 1e-9)
		}
	}
}

func TestCPUStaticInfoCachedOnce(t *testing.T) {
	times := &fakeTimes{
		total:   []cpu.TimesStat{{Idle: 10}, {Idle: 20}, {Idle: 30}},
		perCore: [][]cpu.TimesStat{{{Idle: 10}}, {{Idle: 20}}, {{Idle: 30}}},
	}
	c, meta := newScriptedCPU(times)
	for i := range 3 {
		var s metrics.Snapshot
		if err := c.Collect(context.Background(), &s); err != nil {
			t.Fatalf("Collect %d: %v", i, err)
		}
	}
	if meta.infoCalls != 1 {
		t.Fatalf("cpu.Info called %d times, want 1", meta.infoCalls)
	}
	if meta.countsCalls != 2 {
		t.Fatalf("cpu.Counts called %d times, want 2 (logical+physical)", meta.countsCalls)
	}
}

func TestCPUCollectErrors(t *testing.T) {
	t.Run("times error", func(t *testing.T) {
		c, _ := newScriptedCPU(&fakeTimes{err: errors.New("counters unavailable")})
		if err := c.Collect(context.Background(), &metrics.Snapshot{}); err == nil {
			t.Fatal("want error")
		}
	})
	t.Run("no total times", func(t *testing.T) {
		c, _ := newScriptedCPU(&fakeTimes{})
		if err := c.Collect(context.Background(), &metrics.Snapshot{}); err == nil {
			t.Fatal("want error")
		}
	})
	t.Run("metadata error still collects", func(t *testing.T) {
		c, meta := newScriptedCPU(&fakeTimes{
			total:   []cpu.TimesStat{{Idle: 10}, {Idle: 20}},
			perCore: [][]cpu.TimesStat{{{Idle: 10}}, {{Idle: 20}}},
		})
		meta.err = errors.New("wmi broken")
		var s metrics.Snapshot
		if err := c.Collect(context.Background(), &s); err != nil {
			t.Fatalf("Collect: %v", err)
		}
		if s.CPU.Model != "" || s.CPU.LogicalCores != 1 {
			t.Fatalf("fallback CPU = %+v", s.CPU)
		}
		// A failed metadata lookup is retried on the next sample.
		c.Collect(context.Background(), &s)
		if meta.infoCalls < 2 {
			t.Fatalf("cpu.Info calls = %d, want retries", meta.infoCalls)
		}
	})
}

func TestCPUSmoke(t *testing.T) {
	c := NewCPU()
	var first metrics.Snapshot
	if err := c.Collect(context.Background(), &first); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if first.CPU.Model == "" {
		t.Fatal("no CPU model")
	}
	if first.CPU.LogicalCores <= 0 {
		t.Fatalf("LogicalCores = %d", first.CPU.LogicalCores)
	}
	if first.CPU.PhysicalCores <= 0 || first.CPU.PhysicalCores > first.CPU.LogicalCores {
		t.Fatalf("PhysicalCores = %d (logical %d)", first.CPU.PhysicalCores, first.CPU.LogicalCores)
	}

	time.Sleep(50 * time.Millisecond)
	var second metrics.Snapshot
	if err := c.Collect(context.Background(), &second); err != nil {
		t.Fatalf("second Collect: %v", err)
	}
	if p := second.CPU.TotalPct; p < 0 || p > 100 {
		t.Fatalf("TotalPct = %v", p)
	}
	if len(second.CPU.PerCorePct) != second.CPU.LogicalCores {
		t.Fatalf("len(PerCorePct) = %d, LogicalCores = %d",
			len(second.CPU.PerCorePct), second.CPU.LogicalCores)
	}
	for i, p := range second.CPU.PerCorePct {
		if p < 0 || p > 100 {
			t.Fatalf("PerCorePct[%d] = %v", i, p)
		}
	}
}
