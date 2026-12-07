//go:build !windows && !linux

package collect

import (
	"context"

	"github.com/shirou/gopsutil/v4/disk"
)

func physicalDiskCounters(ctx context.Context) (map[string]disk.IOCountersStat, error) {
	return disk.IOCountersWithContext(ctx)
}
