package collect

import (
	"context"
	"errors"
	"slices"
	"strings"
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

// fakeDisk is a scripted disk.Partitions/disk.Usage pair. Usage lookups are
// keyed by the plain mount ("C:") even though the collector queries "C:\".
type fakeDisk struct {
	parts   []disk.PartitionStat
	usage   map[string]*disk.UsageStat
	bad     map[string]error
	delay   map[string]time.Duration // simulated slow volume
	partErr error
	clock   *stepClock
	onUsage func(path string, call int)

	partitionCalls int
	usageCalls     int
	usagePaths     []string
}

func (f *fakeDisk) partitions(_ context.Context, all bool) ([]disk.PartitionStat, error) {
	f.partitionCalls++
	// Like gopsutil: warnings (unreadable volumes) are returned as an error even
	// when the list itself is usable.
	return f.parts, f.partErr
}

func (f *fakeDisk) use(_ context.Context, path string) (*disk.UsageStat, error) {
	f.usageCalls++
	f.usagePaths = append(f.usagePaths, path)
	if f.onUsage != nil {
		f.onUsage(path, f.usageCalls)
	}
	mount := strings.TrimSuffix(path, `\`)
	if d := f.delay[mount]; d > 0 && f.clock != nil {
		f.clock.advance(d)
	}
	if err, ok := f.bad[mount]; ok {
		return nil, err
	}
	if u, ok := f.usage[mount]; ok {
		return u, nil
	}
	return nil, errors.New("no usage for " + path)
}

// newScriptedDisk wires a Disk collector to fake sources and a manual clock.
func newScriptedDisk(f *fakeDisk) (*Disk, *stepClock) {
	clk := newStepClock()
	f.clock = clk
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
	// Windows volumes are queried with a trailing backslash so the API does not
	// resolve the path against the drive's current directory.
	wantPaths := []string{`D:\`, `C:\`, `E:\`, `F:\`}
	if !slices.Equal(f.usagePaths, wantPaths) {
		t.Fatalf("usage paths = %q, want %q", f.usagePaths, wantPaths)
	}
}

func TestDiskUsedDerivedFromFree(t *testing.T) {
	f := &fakeDisk{
		parts: []disk.PartitionStat{
			{Mountpoint: "C:", Fstype: "NTFS"},
			{Mountpoint: "D:", Fstype: "NTFS"},
		},
		usage: map[string]*disk.UsageStat{
			// Used disagrees with Total-Free (quota-limited share): Free wins.
			"C:": {Total: 1000, Free: 400, Used: 999},
			// Free larger than the volume: Free is clamped to Total, Used becomes 0.
			"D:": {Total: 1000, Free: 5000, Used: 7},
		},
	}
	d, _ := newScriptedDisk(f)

	var s metrics.Snapshot
	if err := d.Collect(context.Background(), &s); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if len(s.Disks) != 2 {
		t.Fatalf("Disks = %+v", s.Disks)
	}
	if c := s.Disks[0]; c.Used != 600 || c.Free != 400 || c.Total != 1000 {
		t.Fatalf("C: = %+v, want used 600 free 400", c)
	}
	if d := s.Disks[1]; d.Used != 0 || d.Free != 1000 {
		t.Fatalf("D: = %+v, want used 0 free 1000", d)
	}
	approx(t, "D: UsedPct", s.Disks[1].UsedPct, 0, 1e-9)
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

func TestDiskPartitionWarningsWithUsableList(t *testing.T) {
	f := &fakeDisk{
		parts: []disk.PartitionStat{{Mountpoint: "C:", Fstype: "NTFS"}},
		usage: map[string]*disk.UsageStat{"C:": {Total: 100, Used: 40, Free: 60}},
		// gopsutil reports unreadable volumes as a warning alongside a usable list.
		partErr: errors.New("could not read volume X:"),
	}
	d, _ := newScriptedDisk(f)

	var s metrics.Snapshot
	if err := d.Collect(context.Background(), &s); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if len(s.Disks) != 1 || s.Disks[0].Mount != "C:" {
		t.Fatalf("Disks = %+v", s.Disks)
	}
	// The usable list was cached, so the next sample does not re-enumerate.
	d.Collect(context.Background(), &s)
	if f.partitionCalls != 1 {
		t.Fatalf("partition calls = %d, want 1 (usable list must be cached)", f.partitionCalls)
	}
}

func TestDiskPartitionErrorKeepsCache(t *testing.T) {
	// An empty list plus an error is a real failure, not a warning.
	f := &fakeDisk{
		usage:   map[string]*disk.UsageStat{"C:": {Total: 100, Used: 40, Free: 60}},
		partErr: errors.New("no volumes"),
	}
	d, clk := newScriptedDisk(f)

	// No cache yet: the failure is reported.
	if err := d.Collect(context.Background(), &metrics.Snapshot{}); err == nil {
		t.Fatal("want error on the first collect")
	}

	f.parts = []disk.PartitionStat{{Mountpoint: "C:", Fstype: "NTFS"}}
	f.partErr = nil
	var s metrics.Snapshot
	if err := d.Collect(context.Background(), &s); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if len(s.Disks) != 1 {
		t.Fatalf("Disks = %+v", s.Disks)
	}

	// Cached list + failing refresh (empty result, real error): keep serving
	// the volumes instead of blanking the panel.
	f.parts = nil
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

func TestDiskSlowVolumeIsSkipped(t *testing.T) {
	f := &fakeDisk{
		parts: []disk.PartitionStat{
			{Mountpoint: "C:", Fstype: "NTFS"},
			{Mountpoint: "N:", Fstype: "NTFS"}, // disconnected network drive
		},
		usage: map[string]*disk.UsageStat{
			"C:": {Total: 100, Used: 40, Free: 60},
			"N:": {Total: 200, Used: 50, Free: 150},
		},
		// The call itself takes 2 s (a fake clock, so the test stays instant).
		delay: map[string]time.Duration{"N:": 2 * time.Second},
	}
	d, clk := newScriptedDisk(f)

	var s metrics.Snapshot
	if err := d.Collect(context.Background(), &s); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if len(s.Disks) != 2 {
		t.Fatalf("Disks = %+v, want both volumes (the slow one is reported once)", s.Disks)
	}
	if f.usageCalls != 2 {
		t.Fatalf("usage calls = %d, want 2", f.usageCalls)
	}

	// Inside the 60 s skip window the slow mount is not queried at all.
	if err := d.Collect(context.Background(), &s); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if len(s.Disks) != 1 || s.Disks[0].Mount != "C:" {
		t.Fatalf("Disks = %+v, want only C: while N: is skipped", s.Disks)
	}
	if f.usageCalls != 3 {
		t.Fatalf("usage calls = %d, want 3 (N: must not be queried)", f.usageCalls)
	}

	// Once the window expires the mount is queried again (and is slow again,
	// so it is reported and re-skipped).
	clk.advance(slowVolumeSkip + time.Second)
	if err := d.Collect(context.Background(), &s); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if len(s.Disks) != 2 {
		t.Fatalf("Disks = %+v, want both volumes again", s.Disks)
	}
	if f.usageCalls != 5 {
		t.Fatalf("usage calls = %d, want 5", f.usageCalls)
	}
}

func TestDiskStopsOnCancelledContext(t *testing.T) {
	t.Run("cancelled before the first volume", func(t *testing.T) {
		f := &fakeDisk{
			parts: []disk.PartitionStat{{Mountpoint: "C:", Fstype: "NTFS"}},
			usage: map[string]*disk.UsageStat{"C:": {Total: 100, Used: 40, Free: 60}},
		}
		d, _ := newScriptedDisk(f)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		if err := d.Collect(ctx, &metrics.Snapshot{}); err == nil {
			t.Fatal("want the context error when nothing was collected")
		}
		if f.usageCalls != 0 {
			t.Fatalf("usage calls = %d, want 0", f.usageCalls)
		}
	})

	t.Run("cancelled mid-loop keeps the volumes collected so far", func(t *testing.T) {
		f := &fakeDisk{
			parts: []disk.PartitionStat{
				{Mountpoint: "C:", Fstype: "NTFS"},
				{Mountpoint: "D:", Fstype: "NTFS"},
				{Mountpoint: "E:", Fstype: "NTFS"},
			},
			usage: map[string]*disk.UsageStat{
				"C:": {Total: 100, Used: 40, Free: 60},
				"D:": {Total: 200, Used: 50, Free: 150},
				"E:": {Total: 300, Used: 60, Free: 240},
			},
		}
		d, _ := newScriptedDisk(f)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		// The deadline expires while the second query is running.
		f.onUsage = func(_ string, call int) {
			if call == 2 {
				cancel()
			}
		}

		var s metrics.Snapshot
		if err := d.Collect(ctx, &s); err != nil {
			t.Fatalf("Collect: %v (partial results must not be an error)", err)
		}
		if len(s.Disks) != 2 || s.Disks[0].Mount != "C:" || s.Disks[1].Mount != "D:" {
			t.Fatalf("Disks = %+v, want C: and D:", s.Disks)
		}
		if f.usageCalls != 2 {
			t.Fatalf("usage calls = %d, want 2 (E: must not be queried)", f.usageCalls)
		}
	})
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
		if v.Used+v.Free != v.Total {
			t.Fatalf("%s: used %d + free %d != total %d", v.Mount, v.Used, v.Free, v.Total)
		}
		if i > 0 && s.Disks[i-1].Mount > v.Mount {
			t.Fatalf("not sorted by mount: %q after %q", v.Mount, s.Disks[i-1].Mount)
		}
	}
}
