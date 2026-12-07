package collect

import (
	"context"
	"os"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

func TestLiveProcessAndDiskIO(t *testing.T) {
	if os.Getenv("PULSETOP_LIVE") != "1" {
		t.Skip("set PULSETOP_LIVE=1 to sample this host")
	}
	// Go's Windows clock may return the same timestamp for both ends of a
	// sub-millisecond call. Use QPC for the two Collect timings.
	kernel := windows.NewLazySystemDLL("kernel32.dll")
	qpc := kernel.NewProc("QueryPerformanceCounter")
	qpf := kernel.NewProc("QueryPerformanceFrequency")
	var frequency int64
	if success, _, err := qpf.Call(uintptr(unsafe.Pointer(&frequency))); success == 0 || frequency <= 0 {
		t.Fatalf("query performance frequency: %v", err)
	}
	ticks := func() int64 {
		var count int64
		if success, _, err := qpc.Call(uintptr(unsafe.Pointer(&count))); success == 0 {
			t.Fatalf("query performance counter: %v", err)
		}
		return count
	}
	ticks() // resolve the DLL procedure before timing

	procs, driveIO := NewProcs(), NewDiskIO()
	defer func() {
		if err := procs.Close(); err != nil {
			t.Error(err)
		}
	}()
	collect := func() (metrics.Procs, time.Duration) {
		ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
		defer cancel()
		var s metrics.Snapshot
		start := ticks()
		err := procs.Collect(ctx, &s)
		duration := time.Duration((ticks() - start) * int64(time.Second) / frequency)
		if err != nil || duration >= 250*time.Millisecond {
			t.Fatalf("process Collect took %s, err = %v", duration, err)
		}
		return s.Procs, duration
	}
	sample := func(previous time.Time) metrics.Procs {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if got, _ := collect(); got.Sampled.After(previous) {
				return got
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("no fresh process sample within five seconds")
		return metrics.Procs{}
	}
	diskSample := func() metrics.DiskIO {
		ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
		defer cancel()
		var s metrics.Snapshot
		if err := driveIO.Collect(ctx, &s); err != nil {
			t.Fatal(err)
		}
		if len(driveIO.previous) == 0 {
			t.Fatal("no disk I/O counters returned")
		}
		return s.DiskIO
	}
	show := func(p metrics.Procs, d metrics.DiskIO) {
		t.Logf("sample %s, %d processes", p.Sampled.Format(time.RFC3339Nano), p.Total)
		t.Logf("top CPU: %+v", p.CPU)
		t.Logf("top GPU: %+v", p.GPU)
		t.Logf("disk I/O: read %.0f B/s, write %.0f B/s", d.ReadBps, d.WriteBps)
	}

	_, uncached := collect()
	first := sample(time.Time{})
	firstDisk := diskSample()
	firstDiskAt := driveIO.previousAt
	_, cached := collect()
	show(first, firstDisk)
	time.Sleep(time.Until(firstDiskAt.Add(1200 * time.Millisecond)))
	collect()
	nextDisk := diskSample()
	second := sample(first.Sampled)
	show(second, nextDisk)
	t.Logf("process Collect: %s uncached (scheduled), %s cached", uncached, cached)
	t.Logf("intervals: %s between process results, %s between disk samples", second.Sampled.Sub(first.Sampled), driveIO.previousAt.Sub(firstDiskAt))
	if len(first.CPU) == 0 || len(second.CPU) == 0 || len(first.GPU) != 0 || firstDisk != (metrics.DiskIO{}) {
		t.Fatal("unexpected baseline or empty CPU data")
	}
}
