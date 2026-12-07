package collect

import (
	"context"
	"os"
	"path/filepath"

	"github.com/shirou/gopsutil/v4/disk"
)

func physicalDiskCounters(ctx context.Context) (map[string]disk.IOCountersStat, error) {
	counters, err := disk.IOCountersWithContext(ctx)
	if err != nil {
		return nil, err
	}
	for name := range counters {
		// /proc/diskstats includes partitions and stacked devices. Only whole
		// disks backed by a device have this link under /sys/block.
		if _, err := os.Stat(filepath.Join("/sys/block", name, "device")); err != nil {
			delete(counters, name)
		}
	}
	return counters, nil
}
