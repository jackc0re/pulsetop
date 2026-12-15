package collect

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

var (
	_ Collector = (*processCollector)(nil)
	_ Closer    = (*processCollector)(nil)
)

func TestGPUProcessInstance(t *testing.T) {
	for _, tt := range []struct {
		instance string
		pid      uint32
		engine   string
	}{
		{"pid_1234_luid_0x0000_0x0001_phys_0_eng_0_engtype_3D", 1234, "3D"},
		{"pid_982_luid_0x0000_0x0001_phys_0_eng_4_engtype_Compute_0#2", 982, "Compute_0"},
		{"pid_82_luid_0x0_0x1_phys_0", 82, ""},
		{"pid_4294967296_luid_0x0_engtype_3D", 0, ""},
		{"pid_-12_luid_0x0_engtype_3D", 0, ""},
		{"pid_0_luid_0x0_engtype_3D", 0, ""},
		{"pid_5_luid_", 0, ""},
		{"other_pid_11_luid_0x0_engtype_3D", 0, ""},
	} {
		t.Run(tt.instance, func(t *testing.T) {
			if pid, ok := gpuInstancePID(tt.instance); ok != (tt.pid != 0) || ok && pid != tt.pid {
				t.Errorf("PID = %d, valid = %t, want %d", pid, ok, tt.pid)
			}
			pid, engine, ok := gpuEngineInstance(tt.instance)
			if ok != (tt.engine != "") || ok && (pid != tt.pid || engine != tt.engine) {
				t.Errorf("engine PID = %d, type = %q, valid = %t, want %d and %q", pid, engine, ok, tt.pid, tt.engine)
			}
		})
	}
}

func TestTopGPUProcesses(t *testing.T) {
	eng := func(pid int, adapter int, kind string, pct float64) gpuEngineSample {
		return gpuEngineSample{fmt.Sprintf("pid_%d_luid_0x0_0x%d_phys_0_eng_0_engtype_%s", pid, adapter, kind), pct}
	}
	engines := []gpuEngineSample{
		eng(1, 0, "3D", 64), eng(1, 1, "3D", 50), eng(1, 0, "Copy", 110),
		eng(2, 0, "VideoEncode", 75), eng(2, 1, "VideoEncode", 10), eng(2, 0, "3D", 85),
		eng(3, 0, "3D", 50), eng(4, 0, "3D", 50), eng(5, 0, "3D", 20), eng(6, 0, "3D", 10),
		eng(7, 0, "3D", 0), eng(7, 0, "Copy", math.NaN()), eng(7, 0, "VideoDecode", -3), eng(99, 0, "3D", 100),
	}
	processes := make(map[uint32]processCPU)
	for pid := uint32(1); pid <= 7; pid++ {
		processes[pid] = fakeProcess(pid, fmt.Sprintf("p%d.exe", pid), 1, time.Second)
	}
	memory := []gpuMemorySample{
		{"pid_1_luid_0x0_0x0_phys_0", 2 << 30},
		{"pid_1_luid_0x0_0x1_phys_0", 3 << 30},
		{"pid_3_luid_0x0_0x1_phys_0", 42},
		{"pid_7_luid_0x0_0x1_phys_0", 6 << 30},
		{"pid_99_luid_0x0_0x1_phys_0", 8 << 30},
	}
	want := []metrics.ProcGPU{
		{PID: 1, Name: "p1.exe", UtilPct: 100, Engine: "Copy", VRAMBytes: 5 << 30},
		{PID: 2, Name: "p2.exe", UtilPct: 85, Engine: "3D"},
		{PID: 3, Name: "p3.exe", UtilPct: 50, Engine: "3D", VRAMBytes: 42},
		{PID: 4, Name: "p4.exe", UtilPct: 50, Engine: "3D"},
		{PID: 5, Name: "p5.exe", UtilPct: 20, Engine: "3D"},
		{PID: 6, Name: "p6.exe", UtilPct: 10, Engine: "3D"},
	}
	util, vram := topGPUProcesses(processes, engines, memory)
	if !slices.Equal(util, want) {
		t.Fatalf("top GPU processes = %+v, want %+v", util, want)
	}
	wantVRAM := []metrics.ProcGPU{{PID: 7, Name: "p7.exe", VRAMBytes: 6 << 30}, want[0], want[2]}
	if !slices.Equal(vram, wantVRAM) {
		t.Fatalf("top VRAM processes = %+v, want %+v", vram, wantVRAM)
	}
	if util, vram := topGPUProcesses(processes, nil, memory); len(util) != 0 || len(vram) != len(wantVRAM) {
		t.Fatalf("with only dedicated memory samples, got utilization %+v and VRAM %+v", util, vram)
	}
}

func fakeProcess(pid uint32, name string, created int64, cpuTime time.Duration) processCPU {
	return processCPU{
		ProcCPU: metrics.ProcCPU{PID: pid, Name: name, MemBytes: 1234, Threads: 3},
		created: created,
		cpuTime: cpuTime,
	}
}

func TestProcessMemoryRankingsIncludeProcessesOutsideUtilizationTopList(t *testing.T) {
	const memoryPID = topProcessCount + 1
	var processes []processCPU
	var engines []gpuEngineSample
	var memory []gpuMemorySample
	for pid := uint32(1); pid <= memoryPID; pid++ {
		proc := fakeProcess(pid, fmt.Sprintf("p%d.exe", pid), 1, time.Second)
		util := 10.0
		if pid == memoryPID {
			proc.MemBytes = 4 << 30
			util = 1
		}
		processes = append(processes, proc)
		device := fmt.Sprintf("pid_%d_luid_0x0_0x1_phys_0", pid)
		engines = append(engines, gpuEngineSample{device + "_eng_0_engtype_3D", util})
		memory = append(memory, gpuMemorySample{device, proc.MemBytes})
	}
	sampler := processSampler{
		now: time.Now, cores: func() int { return 4 },
		cpu: func(context.Context) ([]processCPU, error) { return processes, nil },
		gpu: func(context.Context) ([]gpuEngineSample, []gpuMemorySample) { return engines, memory },
	}
	got, err := sampler.sample(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.CPU) != topProcessCount || len(got.GPU) != topProcessCount ||
		got.CPU[topProcessCount-1].PID != topProcessCount || got.GPU[topProcessCount-1].PID != topProcessCount {
		t.Fatalf("unexpected utilization rankings: CPU %+v, GPU %+v", got.CPU, got.GPU)
	}
	if len(got.RAM) != topProcessCount || len(got.VRAM) != topProcessCount ||
		got.RAM[0].PID != memoryPID || got.VRAM[0].PID != memoryPID {
		t.Fatalf("expected PID %d to lead the memory rankings: RAM %+v, VRAM %+v", memoryPID, got.RAM, got.VRAM)
	}
}

func TestProcessCPUDeltas(t *testing.T) {
	clock := newStepClock()
	processes := []processCPU{
		fakeProcess(0, "idle", 1, time.Second),
		fakeProcess(1, "slow.exe", 1, time.Second),
		fakeProcess(2, "busy.exe", 1, time.Second),
		fakeProcess(3, "exited.exe", 1, time.Second),
		fakeProcess(4, "old.exe", 1, time.Second),
		fakeProcess(5, "same.exe", 1, time.Second),
		fakeProcess(6, "old-name.exe", 1, time.Second),
	}
	sampler := processSampler{
		now: clock.now, cores: func() int { return 4 },
		cpu: func(context.Context) ([]processCPU, error) { return processes, nil },
	}
	first, err := sampler.sample(t.Context())
	if err != nil || first.Total != 6 || len(first.CPU) != 6 {
		t.Fatalf("first sample = %+v, err = %v", first, err)
	}
	for _, proc := range first.CPU {
		if proc.PID == 0 || proc.CPUPct != 0 {
			t.Fatalf("first sample should report zero rates and omit PID 0, got %+v", proc)
		}
	}
	clock.advance(2 * time.Second)
	processes = []processCPU{
		fakeProcess(0, "idle", 1, 100*time.Second),
		fakeProcess(1, "slow.exe", 1, 1500*time.Millisecond),
		fakeProcess(2, "busy.exe", 1, 3*time.Second),
		fakeProcess(4, "new.exe", 2, 10*time.Second),
		fakeProcess(5, "same.exe", 2, 10*time.Second),
		fakeProcess(6, "new-name.exe", 1, 10*time.Second),
		fakeProcess(7, "just-started.exe", 2, 10*time.Second),
	}
	next, err := sampler.sample(t.Context())
	if err != nil || next.Total != 6 || len(next.CPU) != 6 {
		t.Fatalf("second sample = %+v, err = %v", next, err)
	}
	wantPID := []uint32{2, 1, 4, 5, 6, 7}
	wantPct := []float64{25, 6.25, 0, 0, 0, 0}
	for i, p := range next.CPU {
		if p.PID != wantPID[i] || p.CPUPct != wantPct[i] || p.MemBytes != 1234 || p.Threads != 3 {
			t.Errorf("entry %d = %+v, want PID %d at %g%% with working set and thread count", i, p, wantPID[i], wantPct[i])
		}
	}
}

func TestProcessCollectorCachesAndNeverWaitsForSample(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		unblock := make(chan struct{})
		calls := 0
		c := newProcessCollector(processSampler{
			now: time.Now, cores: func() int { return 4 },
			cpu: func(ctx context.Context) ([]processCPU, error) {
				calls++
				select {
				case <-unblock:
					return []processCPU{fakeProcess(1, "p.exe", 1, time.Duration(calls)*time.Second)}, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			},
		})
		defer c.Close()
		collect := func() metrics.Procs {
			ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
			defer cancel()
			var s metrics.Snapshot
			if err := c.Collect(ctx, &s); err != nil {
				t.Fatal(err)
			}
			return s.Procs
		}

		start := time.Now()
		if got := collect(); !got.Sampled.IsZero() {
			t.Fatalf("published before the first sample: %+v", got)
		}
		synctest.Wait()
		time.Sleep(250 * time.Millisecond)
		if got := collect(); !got.Sampled.IsZero() || calls != 1 {
			t.Fatalf("pending sample = %+v, source calls = %d", got, calls)
		}
		close(unblock)
		synctest.Wait()
		first := collect()
		if first.Sampled != start.Add(250*time.Millisecond) || len(first.CPU) != 1 || calls != 1 {
			t.Fatalf("first sample = %+v, source calls = %d", first, calls)
		}
		time.Sleep(500 * time.Millisecond)
		if got := collect(); got.Sampled != first.Sampled || calls != 1 || !slices.Equal(first.CPU, got.CPU) {
			t.Fatalf("cache miss inside the sample interval: %+v, source calls = %d", got, calls)
		}
		// One hub period (1s) after the first sample started, the next one
		// starts although slightly less than a second passed since it ended.
		time.Sleep(250 * time.Millisecond)
		if got := collect(); got.Sampled != first.Sampled {
			t.Fatalf("refresh dropped cached result: %+v", got)
		}
		synctest.Wait()
		got := collect()
		if got.Sampled != start.Add(1000*time.Millisecond) || calls != 2 || len(got.CPU) != 1 {
			t.Fatalf("refreshed sample = %+v, source calls = %d", got, calls)
		}
		approx(t, "CPU percent", got.CPU[0].CPUPct, 100.0/3, 1e-9) // 1s of CPU over 0.75s on 4 cores
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := c.Collect(ctx, &metrics.Snapshot{}); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled Collect = %v", err)
		}
	})
}
