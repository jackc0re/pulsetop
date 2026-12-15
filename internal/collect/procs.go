package collect

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

const (
	processSampleInterval = time.Second
	// processSampleSlack lets a sample start slightly before a full interval
	// has passed since the last one finished. The hub calls Collect once per
	// interval, so without it the gate would just miss every other tick and
	// the lists would refresh every two seconds.
	processSampleSlack = processSampleInterval / 4
	// topProcessCount is how many of the busiest processes the collector keeps:
	// enough to fill a tall focus panel, which is the deepest process table.
	topProcessCount = 32
)

type processCPU struct {
	metrics.ProcCPU
	created int64
	cpuTime time.Duration // cumulative kernel + user time; negative when unavailable
}

type gpuEngineSample struct {
	instance string
	utilPct  float64
}

type gpuMemorySample struct {
	instance string
	bytes    uint64
}

type processSampler struct {
	cpu      func(context.Context) ([]processCPU, error)
	gpu      func(context.Context) ([]gpuEngineSample, []gpuMemorySample)
	closeGPU func() error
	cores    func() int
	now      func() time.Time

	previous   map[uint32]processCPU
	previousAt time.Time
}

type processResult struct {
	procs metrics.Procs
	err   error
}

// processCollector runs at most one background sample at a time. Windows PDH
// calls can block, so Collect only schedules work and publishes cached results.
type processCollector struct {
	sampler processSampler
	ctx     context.Context
	cancel  context.CancelFunc

	nextSample time.Time
	pending    <-chan processResult
	cached     processResult
}

// NewProcs returns a collector of the busiest CPU and GPU processes.
func NewProcs() *processCollector { return newProcessCollector(newProcessSampler()) }

func newProcessCollector(sampler processSampler) *processCollector {
	ctx, cancel := context.WithCancel(context.Background())
	return &processCollector{sampler: sampler, ctx: ctx, cancel: cancel}
}

func (*processCollector) Name() string { return "procs" }

// MinInterval matches the background sampler, which never runs more often.
func (*processCollector) MinInterval() time.Duration { return processSampleInterval }
func (*processCollector) Fields() metrics.Field      { return metrics.FieldProcs }

func (c *processCollector) Collect(ctx context.Context, s *metrics.Snapshot) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := c.ctx.Err(); err != nil {
		return err
	}
	select {
	case c.cached = <-c.pending:
		c.pending = nil
		c.nextSample = c.cached.procs.Sampled.Add(processSampleInterval - processSampleSlack)
	default:
	}
	if c.pending == nil && !c.sampler.now().Before(c.nextSample) {
		result := make(chan processResult, 1)
		c.pending = result
		go func() {
			// The hub cancels the caller's context after Collect returns. The
			// worker uses a context owned by the collector and canceled by Close.
			procs, err := c.sampler.sample(c.ctx)
			procs.Sampled = c.sampler.now()
			result <- processResult{procs: procs, err: err}
		}()
	}
	if c.cached.err != nil {
		return c.cached.err
	}
	s.Procs = c.cached.procs
	s.Procs.CPU = slices.Clone(s.Procs.CPU)
	s.Procs.RAM = slices.Clone(s.Procs.RAM)
	s.Procs.GPU = slices.Clone(s.Procs.GPU)
	s.Procs.VRAM = slices.Clone(s.Procs.VRAM)
	return nil
}

func (c *processCollector) Close() error {
	if c.ctx.Err() != nil {
		return nil
	}
	c.cancel()
	if c.pending != nil {
		<-c.pending
		c.pending = nil
	}
	if c.sampler.closeGPU != nil {
		return c.sampler.closeGPU()
	}
	return nil
}

func (s *processSampler) sample(ctx context.Context) (metrics.Procs, error) {
	if err := ctx.Err(); err != nil {
		return metrics.Procs{}, err
	}
	processes, err := s.cpu(ctx)
	if err != nil {
		return metrics.Procs{}, err
	}
	at := s.now()
	capacity := at.Sub(s.previousAt).Seconds() * float64(s.cores())
	current := make(map[uint32]processCPU, len(processes))
	cpu := make([]metrics.ProcCPU, 0, len(processes))
	ram := make([]metrics.ProcCPU, 0, len(processes))
	for _, proc := range processes {
		if proc.PID == 0 {
			continue
		}
		current[proc.PID] = proc
		if proc.cpuTime >= 0 {
			prev, ok := s.previous[proc.PID]
			if capacity > 0 && ok && prev.created == proc.created && prev.Name == proc.Name &&
				prev.cpuTime >= 0 && proc.cpuTime >= prev.cpuTime {
				proc.CPUPct = clampPct((proc.cpuTime - prev.cpuTime).Seconds() / capacity * 100)
			}
			cpu = append(cpu, proc.ProcCPU)
		}
		if proc.MemBytes > 0 {
			ram = append(ram, proc.ProcCPU)
		}
	}
	s.previous, s.previousAt = current, at
	cpu = rankProcesses(cpu, func(a, b metrics.ProcCPU) int {
		return cmp.Or(cmp.Compare(b.CPUPct, a.CPUPct), cmp.Compare(a.PID, b.PID))
	})
	ram = rankProcesses(ram, func(a, b metrics.ProcCPU) int {
		return cmp.Or(cmp.Compare(b.MemBytes, a.MemBytes), cmp.Compare(a.PID, b.PID))
	})

	var gpu, vram []metrics.ProcGPU
	if s.gpu != nil && ctx.Err() == nil {
		engines, memory := s.gpu(ctx)
		gpu, vram = topGPUProcesses(current, engines, memory)
	}
	return metrics.Procs{Total: len(current), CPU: cpu, RAM: ram, GPU: gpu, VRAM: vram}, ctx.Err()
}

func rankProcesses[P any](procs []P, compare func(a, b P) int) []P {
	slices.SortFunc(procs, compare)
	return slices.Clone(procs[:min(len(procs), topProcessCount)])
}

// gpuInstancePID parses the common pid_<number>_luid_... prefix.
func gpuInstancePID(instance string) (uint32, bool) {
	instance, ok := strings.CutPrefix(instance, "pid_")
	if !ok {
		return 0, false
	}
	pid, luid, ok := strings.Cut(instance, "_luid_")
	if !ok || luid == "" {
		return 0, false
	}
	id, err := strconv.ParseUint(pid, 10, 32)
	return uint32(id), err == nil && id != 0
}

func gpuEngineInstance(instance string) (uint32, string, bool) {
	device, engine, ok := strings.Cut(instance, "_engtype_")
	if !ok {
		return 0, "", false
	}
	pid, ok := gpuInstancePID(device)
	// PDH may add a #index to distinguish duplicate instance names.
	engine, _, _ = strings.Cut(engine, "#")
	return pid, engine, ok && engine != ""
}

func topGPUProcesses(processes map[uint32]processCPU, engines []gpuEngineSample, memory []gpuMemorySample) (util, vram []metrics.ProcGPU) {
	byPID := make(map[uint32]metrics.ProcGPU)
	for _, sample := range engines {
		pid, engine, valid := gpuEngineInstance(sample.instance)
		if _, present := processes[pid]; !present || !valid || sample.utilPct <= 0 ||
			math.IsNaN(sample.utilPct) || math.IsInf(sample.utilPct, 0) {
			continue
		}
		// Like Task Manager, a process's load is its busiest engine instance.
		proc := byPID[pid]
		if sample.utilPct > proc.UtilPct || sample.utilPct == proc.UtilPct && engine < proc.Engine {
			proc.Engine, proc.UtilPct = engine, sample.utilPct
			byPID[pid] = proc
		}
	}
	for _, sample := range memory {
		pid, valid := gpuInstancePID(sample.instance)
		if _, present := processes[pid]; present && valid && sample.bytes > 0 {
			proc := byPID[pid]
			proc.VRAMBytes += sample.bytes
			byPID[pid] = proc
		}
	}
	for pid, proc := range byPID {
		proc.PID, proc.Name = pid, processes[pid].Name
		proc.UtilPct = clampPct(proc.UtilPct)
		if proc.UtilPct > 0 {
			util = append(util, proc)
		}
		if proc.VRAMBytes > 0 {
			vram = append(vram, proc)
		}
	}
	util = rankProcesses(util, func(a, b metrics.ProcGPU) int {
		return cmp.Or(cmp.Compare(b.UtilPct, a.UtilPct), cmp.Compare(a.PID, b.PID))
	})
	vram = rankProcesses(vram, func(a, b metrics.ProcGPU) int {
		return cmp.Or(cmp.Compare(b.VRAMBytes, a.VRAMBytes), cmp.Compare(a.PID, b.PID))
	})
	return util, vram
}
