package collect

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/disk"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

var _ Collector = (*Disk)(nil)

// stepClock is a manual clock shared by the disk and network tests.
type stepClock struct{ t time.Time }

func newStepClock() *stepClock {
	return &stepClock{t: time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)}
}

func (c *stepClock) now() time.Time          { return c.t }
func (c *stepClock) advance(d time.Duration) { c.t = c.t.Add(d) }

// fakeDisk is a scripted disk.Partitions/disk.Usage pair.
type fakeDisk struct {
	parts   []disk.PartitionStat
	usage   map[string]*disk.UsageStat
	bad     map[string]error
	partErr error

	partitionCalls int
	usageCalls     int
}

func (f *fakeDisk) partitions(_ context.Context, all bool) ([]disk.PartitionStat, error) {
	f.partitionCalls++
	if f.partErr != nil {
		return nil, f.partErr
	}
	return f.parts, nil
}

func (f *fakeDisk) use(_ context.Context, path string) (*disk.UsageStat, error) {
	f.usageCalls++
	if err, ok := f.bad[path]; ok {
		return nil, err
	}
	if u, ok := f.usage[path]; ok {
		return u, nil
	}
	return nil, errors.New("no usage for " + path)
}

// newScriptedDisk wires a Disk collector to fake sources and a manual clock.
func newScriptedDisk(f *fakeDisk) (*Disk, *stepClock) {
	clk := newStepClock()
	d := NewDisk()
	d.partitions = f.partitions
	d.usage = f.use
	d.now = clk.now
	return d, clk
}

func TestDiskSkipsBadVolumesAndSorts(t *testing.T) {
	f := &fakeDisk{
		parts: []disk.PartitionStat{
			{Mountpoint: "D:", Fstype: ""}, // fstype comes from usage
			{Mountpoint: "C:", Fstype: "NTFS"},
			{Mountpoint: "E:", Fstype: "CDFS"}, // usage fails (unready CD)
			{Mountpoint: "F:", Fstype: "UDF"},  // usage reports Total 0
		},
		usage: map[string]*disk.UsageStat{
			"D:": {Total: 1000, Used: 250, Free: 750, Fstype: "exFAT", UsedPercent: 99},
			"C:": {Total: 500 << 30, Used: 100 << 30, Free: 400 << 30, UsedPercent: 99},
			"F:": {Total: 0, Used: 0, Free: 0},
		},
		bad: map[string]error{"E:": errors.New("device not ready")},
	}
	d, _ := newScriptedDisk(f)

	var s metrics.Snapshot
	if err := d.Collect(context.Background(), &s); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if len(s.Disks) != 2 {
		t.Fatalf("Disks = %+v, want 2 volumes", s.Disks)
	}
	if s.Disks[0].Mount != "C:" || s.Disks[1].Mount != "D:" {
		t.Fatalf("not sorted by mount: %+v", s.Disks)
	}
	if got := s.Disks[0]; got.FSType != "NTFS" || got.Total != 500<<30 || got.Used != 100<<30 || got.Free != 400<<30 {
		t.Fatalf("C: = %+v", got)
	}
	approx(t, "C: UsedPct", s.Disks[0].UsedPct, 20, 1e-9)
	if got := s.Disks[1]; got.FSType != "exFAT" || got.Total != 1000 {
		t.Fatalf("D: = %+v", got)
	}
	approx(t, "D: UsedPct", s.Disks[1].UsedPct, 25, 1e-9)
	if f.usageCalls != len(f.parts) {
		t.Fatalf("usage calls = %d, want %d", f.usageCalls, len(f.parts))
	}
}

func TestDiskPartitionCacheAndUsagePerCollect(t *testing.T) {
	f := &fakeDisk{
		parts: []disk.PartitionStat{{Mountpoint: "C:", Fstype: "NTFS"}},
		usage: map[string]*disk.UsageStat{"C:": {Total: 100, Used: 40, Free: 60}},
	}
	d, clk := newScriptedDisk(f)

	collect := func() {
		t.Helper()
		var s metrics.Snapshot
		if err := d.Collect(context.Background(), &s); err != nil {
			t.Fatalf("Collect: %v", err)
		}
	}

	collect()
	if f.partitionCalls != 1 || f.usageCalls != 1 {
		t.Fatalf("after 1st: partitions=%d usage=%d", f.partitionCalls, f.usageCalls)
	}

	clk.advance(9 * time.Second)
	collect()
	if f.partitionCalls != 1 {
		t.Fatalf("partition list refreshed inside the TTL: %d calls", f.partitionCalls)
	}
	if f.usageCalls != 2 {
		t.Fatalf("usage calls = %d, want 2", f.usageCalls)
	}

	clk.advance(2 * time.Second) // now 11 s after the first refresh
	collect()
	if f.partitionCalls != 2 {
		t.Fatalf("partition list not refreshed after the TTL: %d calls", f.partitionCalls)
	}
	if f.usageCalls != 3 {
		t.Fatalf("usage calls = %d, want 3", f.usageCalls)
	}
}

func TestDiskPartitionErrorKeepsCache(t *testing.T) {
	f := &fakeDisk{
		parts:   []disk.PartitionStat{{Mountpoint: "C:", Fstype: "NTFS"}},
		usage:   map[string]*disk.UsageStat{"C:": {Total: 100, Used: 40, Free: 60}},
		partErr: errors.New("no volumes"),
	}
	d, clk := newScriptedDisk(f)

	// No cache yet: the failure is reported.
	if err := d.Collect(context.Background(), &metrics.Snapshot{}); err == nil {
		t.Fatal("want error on the first collect")
	}

	f.partErr = nil
	var s metrics.Snapshot
	if err := d.Collect(context.Background(), &s); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if len(s.Disks) != 1 {
		t.Fatalf("Disks = %+v", s.Disks)
	}

	// Cached list + failing refresh: keep serving the volumes.
	f.partErr = errors.New("drive enumeration failed")
	clk.advance(partitionCacheTTL + time.Second)
	var s2 metrics.Snapshot
	if err := d.Collect(context.Background(), &s2); err != nil {
		t.Fatalf("Collect with cache: %v", err)
	}
	if len(s2.Disks) != 1 || s2.Disks[0].Mount != "C:" {
		t.Fatalf("Disks = %+v", s2.Disks)
	}
	if f.partitionCalls != 3 {
		t.Fatalf("partition calls = %d, want 3", f.partitionCalls)
	}
}

func TestDiskEmptyResultIsEmptySlice(t *testing.T) {
	d, _ := newScriptedDisk(&fakeDisk{})
	var s metrics.Snapshot
	if err := d.Collect(context.Background(), &s); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if s.Disks == nil || len(s.Disks) != 0 {
		t.Fatalf("Disks = %#v, want empty non-nil slice", s.Disks)
	}
}

func TestDiskSmoke(t *testing.T) {
	d := NewDisk()
	var s metrics.Snapshot
	if err := d.Collect(context.Background(), &s); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if len(s.Disks) < 1 {
		t.Fatalf("want at least one volume, got %+v", s.Disks)
	}
	for i, v := range s.Disks {
		if v.Mount == "" {
			t.Fatalf("volume %d has no mount point", i)
		}
		if v.Total == 0 {
			t.Fatalf("%s: Total = 0", v.Mount)
		}
		if v.UsedPct < 0 || v.UsedPct > 100 {
			t.Fatalf("%s: UsedPct = %v", v.Mount, v.UsedPct)
		}
		if i > 0 && s.Disks[i-1].Mount > v.Mount {
			t.Fatalf("not sorted by mount: %q after %q", v.Mount, s.Disks[i-1].Mount)
		}
	}
}
