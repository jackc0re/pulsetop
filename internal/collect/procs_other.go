//go:build !windows

package collect

import (
	"context"
	"runtime"
	"time"

	"github.com/shirou/gopsutil/v4/process"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

func newProcessSampler() processSampler {
	return processSampler{cpu: sampleProcessCPU, cores: runtime.NumCPU, now: time.Now}
}

func sampleProcessCPU(ctx context.Context) ([]processCPU, error) {
	processes, err := process.ProcessesWithContext(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]processCPU, 0, len(processes))
	for _, p := range processes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if p.Pid <= 0 {
			continue
		}
		proc := processCPU{ProcCPU: metrics.ProcCPU{PID: uint32(p.Pid)}, cpuTime: -1}
		name, nameErr := p.NameWithContext(ctx)
		if nameErr == nil {
			proc.Name = name
			if mem, err := p.MemoryInfoWithContext(ctx); err == nil {
				proc.MemBytes = mem.RSS
			}
		}
		created, createErr := p.CreateTimeWithContext(ctx)
		times, timesErr := p.TimesWithContext(ctx)
		if nameErr == nil && createErr == nil && timesErr == nil {
			proc.created = created
			proc.cpuTime = time.Duration((times.User + times.System) * float64(time.Second))
			if threads, err := p.NumThreadsWithContext(ctx); err == nil {
				proc.Threads = int(threads)
			}
		}
		out = append(out, proc)
	}
	return out, ctx.Err()
}
