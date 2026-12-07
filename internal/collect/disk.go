package collect

import (
	"context"
	"sort"
	"time"

	"github.com/shirou/gopsutil/v4/disk"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

// partitionCacheTTL is how long the volume list is reused. The list changes
// rarely (USB sticks, mounted ISOs), while usage is cheap and read every sample.
const partitionCacheTTL = 10 * time.Second

// Disk samples used/free space per mounted volume.
type Disk struct {
	partitions func(ctx context.Context, all bool) ([]disk.PartitionStat, error)
	usage      func(ctx context.Context, path string) (*disk.UsageStat, error)
	now        func() time.Time

	cached   []disk.PartitionStat
	cachedAt time.Time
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

// Fields lists the Snapshot fields this collector owns.
func (d *Disk) Fields() metrics.Field { return metrics.FieldDisks }

// Collect samples every mounted volume and writes metrics.Snapshot.Disks.
// Volumes that fail (empty card readers, unready CD drives) or report no size
// are skipped instead of failing the whole collector.
func (d *Disk) Collect(ctx context.Context, s *metrics.Snapshot) error {
	parts, err := d.partitionsFor(ctx)
	if err != nil {
		return err
	}

	out := make([]metrics.Disk, 0, len(parts))
	for _, p := range parts {
		u, err := d.usage(ctx, p.Mountpoint)
		if err != nil || u == nil || u.Total == 0 {
			continue
		}
		v := metrics.Disk{
			Mount:   p.Mountpoint,
			FSType:  p.Fstype,
			Total:   u.Total,
			Used:    u.Used,
			Free:    u.Free,
			UsedPct: pctOf(u.Used, u.Total, u.UsedPercent),
		}
		if v.FSType == "" {
			v.FSType = u.Fstype
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Mount < out[j].Mount })
	s.Disks = out
	return nil
}

// partitionsFor returns the cached volume list, refreshing it at most every
// partitionCacheTTL. A refresh failure keeps the previous list when there is
// one, so a temporarily unreadable drive does not blank the panel.
func (d *Disk) partitionsFor(ctx context.Context) ([]disk.PartitionStat, error) {
	now := d.now()
	if !d.cachedAt.IsZero() && now.Sub(d.cachedAt) < partitionCacheTTL {
		return d.cached, nil
	}

	parts, err := d.partitions(ctx, false)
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
