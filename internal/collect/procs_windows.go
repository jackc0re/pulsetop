package collect

import (
	"context"
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

func newProcessSampler() processSampler {
	cpu := &windowsProcesses{buffer: make([]byte, 256<<10)}
	gpu := &gpuProcessQuery{}
	return processSampler{
		cpu:      cpu.sample,
		gpu:      gpu.sample,
		closeGPU: gpu.close,
		cores: func() int {
			if n := windows.GetActiveProcessorCount(windows.ALL_PROCESSOR_GROUPS); n != 0 {
				return int(n)
			}
			return runtime.NumCPU()
		},
		now: time.Now,
	}
}

type windowsProcesses struct {
	buffer []byte
}

func (p *windowsProcesses) sample(ctx context.Context) ([]processCPU, error) {
	var used uint32
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		err := windows.NtQuerySystemInformation(windows.SystemProcessInformation,
			unsafe.Pointer(&p.buffer[0]), uint32(len(p.buffer)), &used)
		switch err {
		case nil:
			if used > uint32(len(p.buffer)) {
				return nil, fmt.Errorf("query system processes: invalid buffer size %d", used)
			}
			return readWindowsProcesses(p.buffer[:used])
		case windows.STATUS_INFO_LENGTH_MISMATCH:
			p.buffer = make([]byte, max(len(p.buffer)*2, int(used)))
		default:
			return nil, fmt.Errorf("query system processes: %w", err)
		}
	}
}

func readWindowsProcesses(buffer []byte) ([]processCPU, error) {
	var processes []processCPU
	const headerSize = int(unsafe.Sizeof(windows.SYSTEM_PROCESS_INFORMATION{}))
	for len(buffer) >= headerSize {
		proc := (*windows.SYSTEM_PROCESS_INFORMATION)(unsafe.Pointer(&buffer[0]))
		if pid := uint32(proc.UniqueProcessID); pid != 0 {
			processes = append(processes, processCPU{
				ProcCPU: metrics.ProcCPU{
					PID:      pid,
					Name:     proc.ImageName.String(),
					MemBytes: uint64(proc.WorkingSetSize),
					Threads:  int(proc.NumberOfThreads),
				},
				created: proc.CreateTime,
				cpuTime: time.Duration(proc.UserTime+proc.KernelTime) * (100 * time.Nanosecond),
			})
		}
		next := int(proc.NextEntryOffset)
		if next == 0 {
			return processes, nil
		}
		if next < headerSize || next > len(buffer) {
			break
		}
		buffer = buffer[next:]
	}
	return nil, fmt.Errorf("query system processes: invalid record layout")
}
