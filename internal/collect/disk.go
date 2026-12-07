package collect

import (
	"context"
	"sort"
	"time"

	"github.com/shirou/gopsutil/v4/disk"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

const (
	// partitionCacheTTL is how long the volume list is reused. The list changes
	// rarely (USB sticks, mounted ISOs), while usage is cheap and read every sample.
	partitionCacheTTL = 10 * time.Second
	// slowVolumeThreshold is how long one usage query may take before the mount
	// is treated as unresponsive. A disconnected network drive can block for
	// many seconds, and gopsutil's Windows usage call ignores ctx, so such a
	// call cannot be interrupted once it has started.
	slowVolumeThreshold = 500 * time.Millisecond
	// slowVolumeSkip is how long an unresponsive mount stays out of the result.
	slowVolumeSkip = 60 * time.Second
)

// Disk samples used/free space per mounted volume.
type Disk struct {
	partitions func(ctx context.Context, all bool) ([]disk.PartitionStat, error)
	usage      func(ctx context.Context, path string) (*disk.UsageStat, error)
	now        func() time.Time

	cached   []disk.PartitionStat
	cachedAt time.Time

	// skipped maps a mount whose usage query was too slow to the time until
	// which it is left out of the result.
	skipped map[string]time.Time
}

// NewDisk returns a disk collector.
func NewDisk() *Disk {
	return &Disk{
		partitions: disk.PartitionsWithContext,
		usage:      disk.UsageWithContext,
		now:        time.Now,
	}
}

// Name identifies the collector in Snapshot.Errors.
func (d *Disk) Name() string { return "disk" }

// MinInterval: free space changes slowly, and every volume is queried.
func (d *Disk) MinInterval() time.Duration { return 5 * time.Second }

// Fields lists the Snapshot fields this collector owns.
func (d *Disk) Fields() metrics.Field { return metrics.FieldDisks }

// Collect samples every mounted volume and writes metrics.Snapshot.Disks.
// Volumes that fail (empty card readers, unready CD drives), report no size, or
// block for too long are skipped instead of failing the whole collector.
func (d *Disk) Collect(ctx context.Context, s *metrics.Snapshot) error {
	parts, err := d.partitionsFor(ctx)
	if err != nil {
		return err
	}

	out := make([]metrics.Disk, 0, len(parts))
	for _, p := range parts {
		if err := ctx.Err(); err != nil {
			// The usage query cannot be interrupted once started, so stop before
			// starting another one. Keep what we already have; only an empty
			// result is a failure.
			if len(out) == 0 {
				return err
			}
			break
		}
		now := d.now()
		if until, ok := d.skipped[p.Mountpoint]; ok && now.Before(until) {
			continue
		}

		start := d.now()
		u, err := d.usage(ctx, usagePath(p.Mountpoint))
		if d.now().Sub(start) > slowVolumeThreshold {
			if d.skipped == nil {
				d.skipped = map[string]time.Time{}
			}
			d.skipped[p.Mountpoint] = d.now().Add(slowVolumeSkip)
		}
		if err != nil || u == nil || u.Total == 0 {
			continue
		}
		out = append(out, volumeFrom(p, u))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Mount < out[j].Mount })
	s.Disks = out
	return nil
}

// partitionsFor returns the cached volume list, refreshing it at most every
// partitionCacheTTL. gopsutil reports warnings (unreadable volumes) as an error
// argument even when it also returns a usable list, so a non-empty list always
// wins; only an empty list with an error is a failure. A failed refresh keeps
// the previous list so an unreadable drive does not blank the panel.
func (d *Disk) partitionsFor(ctx context.Context) ([]disk.PartitionStat, error) {
	now := d.now()
	if !d.cachedAt.IsZero() && now.Sub(d.cachedAt) < partitionCacheTTL {
		return d.cached, nil
	}

	parts, err := d.partitions(ctx, false)
	if len(parts) > 0 {
		d.cached = parts
		d.cachedAt = now
		return d.cached, nil
	}
	if err != nil {
		if d.cachedAt.IsZero() {
			return nil, err
		}
		// Back off until the next TTL window instead of retrying every sample.
		d.cachedAt = now
		return d.cached, nil
	}
	d.cached = parts
	d.cachedAt = now
	return d.cached, nil
}

// volumeFrom builds the published volume. Used is derived from Total-Free
// because some filesystems and quota-limited shares report a Used that does not
// match the free space; Used must never underflow, and Free is clamped to Total.
func volumeFrom(p disk.PartitionStat, u *disk.UsageStat) metrics.Disk {
	free := min(u.Free, u.Total)
	used := u.Total - free
	v := metrics.Disk{
		Mount:   p.Mountpoint,
		FSType:  p.Fstype,
		Total:   u.Total,
		Used:    used,
		Free:    free,
		UsedPct: pctOf(used, u.Total, u.UsedPercent),
	}
	if v.FSType == "" {
		v.FSType = u.Fstype
	}
	return v
}

// usagePath returns the path passed to the usage query. Windows volumes are
// drive letters ("C:"), and GetDiskFreeSpaceEx would resolve a bare "C:"
// against that drive's current directory, so the root path "C:\" is used
// instead. The published Mount stays "C:".
func usagePath(mount string) string {
	if len(mount) == 2 && mount[1] == ':' && isDriveLetter(mount[0]) {
		return mount + `\`
	}
	return mount
}

func isDriveLetter(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}
