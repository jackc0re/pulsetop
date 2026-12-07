package collect

import (
	"context"
	"time"

	"github.com/shirou/gopsutil/v4/disk"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

type diskIOCollector struct {
	counters func(context.Context) (map[string]disk.IOCountersStat, error)
	now      func() time.Time

	previous   map[string]disk.IOCountersStat
	previousAt time.Time
}

// NewDiskIO returns a disk throughput collector. It samples independently of
// volume space so that a slow or unavailable mount does not suppress throughput.
func NewDiskIO() *diskIOCollector {
	return &diskIOCollector{counters: physicalDiskCounters, now: time.Now}
}

func (*diskIOCollector) Name() string          { return "diskio" }
func (*diskIOCollector) Fields() metrics.Field { return metrics.FieldDiskIO }

func (d *diskIOCollector) Collect(ctx context.Context, s *metrics.Snapshot) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	counters, err := d.counters(ctx)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	at := d.now()
	var read, write float64
	if elapsed := at.Sub(d.previousAt).Seconds(); elapsed > 0 {
		for name, current := range counters {
			if previous, ok := d.previous[name]; ok {
				// Check each device and direction before summing. An unplugged
				// disk or reset counter cannot mask other disks' traffic.
				r, _ := counterDelta(current.ReadBytes, previous.ReadBytes)
				w, _ := counterDelta(current.WriteBytes, previous.WriteBytes)
				read += float64(r)
				write += float64(w)
			}
		}
		read /= elapsed
		write /= elapsed
	}
	d.previous, d.previousAt = counters, at
	s.DiskIO = metrics.DiskIO{ReadBps: read, WriteBps: write}
	return nil
}
