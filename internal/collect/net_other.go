//go:build !windows

package collect

import (
	"context"

	"github.com/shirou/gopsutil/v4/net"
)

func systemIOCounters() func(context.Context, bool) ([]net.IOCountersStat, error) {
	return net.IOCountersWithContext
}
