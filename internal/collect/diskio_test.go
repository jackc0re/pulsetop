package collect

import (
	"context"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/disk"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

var _ Collector = (*diskIOCollector)(nil)

func TestDiskIORates(t *testing.T) {
	clock := newStepClock()
	steps := []struct {
		after    time.Duration
		counters map[string]disk.IOCountersStat
		want     metrics.DiskIO
	}{
		{counters: map[string]disk.IOCountersStat{
			"disk0": {ReadBytes: 1000, WriteBytes: 100},
			"disk1": {ReadBytes: 2000, WriteBytes: 50},
		}},
		{after: 2 * time.Second, counters: map[string]disk.IOCountersStat{
			"disk0": {ReadBytes: 1200, WriteBytes: 130},
			"disk1": {ReadBytes: 2200, WriteBytes: 80},
		}, want: metrics.DiskIO{ReadBps: 200, WriteBps: 30}},
		{after: time.Second / 2, counters: map[string]disk.IOCountersStat{
			"disk0": {ReadBytes: 10, WriteBytes: 150}, // read reset
			"disk1": {ReadBytes: 2300, WriteBytes: 5}, // write reset
			"disk2": {ReadBytes: 9999, WriteBytes: 9999},
		}, want: metrics.DiskIO{ReadBps: 200, WriteBps: 40}},
		{after: time.Second, counters: map[string]disk.IOCountersStat{
			"disk0": {ReadBytes: 56, WriteBytes: 180}, // rebaselined; disk1 removed
			"disk2": {ReadBytes: 9999, WriteBytes: 10004},
		}, want: metrics.DiskIO{ReadBps: 46, WriteBps: 35}},
	}
	var counters map[string]disk.IOCountersStat
	d := &diskIOCollector{
		now: clock.now,
		counters: func(context.Context) (map[string]disk.IOCountersStat, error) {
			return counters, nil
		},
	}
	for i, step := range steps {
		clock.advance(step.after)
		counters = step.counters
		var s metrics.Snapshot
		if err := d.Collect(t.Context(), &s); err != nil {
			t.Fatal(err)
		}
		if s.DiskIO != step.want {
			t.Errorf("sample %d = %+v, want %+v", i, s.DiskIO, step.want)
		}
	}
}
