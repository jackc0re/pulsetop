package collect

import (
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

type fakeNVML struct {
	count                              uint32
	handleBase, lastUtilHandle         nvmlDevice
	util                               nvmlUtilization
	utilErr, optionalErr               error
	countCalls, handleCalls, nameCalls int
	shutdownCalls                      int
	shutdownErr                        error
	memoryV2Err                        error
	memoryV1Calls                      int
	memoryV2IncludesReserved           bool
}

func (f *fakeNVML) shutdown() error {
	f.shutdownCalls++
	return f.shutdownErr
}

func (f *fakeNVML) deviceCount() (uint32, error) {
	f.countCalls++
	return f.count, nil
}

func (f *fakeNVML) deviceHandle(index uint32) (nvmlDevice, error) {
	f.handleCalls++
	return f.handleBase + nvmlDevice(index) + 1, nil
}

func (f *fakeNVML) deviceName(nvmlDevice) (string, error) {
	f.nameCalls++
	return "NVIDIA test device", nil
}

func (f *fakeNVML) utilization(handle nvmlDevice) (nvmlUtilization, error) {
	f.lastUtilHandle = handle
	return f.util, f.utilErr
}

const fakeReservedBytes = 128 << 20

func (f *fakeNVML) memoryInfoV2(nvmlDevice) (nvmlMemoryV2, error) {
	used := uint64(2 << 30)
	if f.memoryV2IncludesReserved {
		used += fakeReservedBytes
	}
	return nvmlMemoryV2{
		total: 8 << 30, reserved: fakeReservedBytes, free: 6<<30 - fakeReservedBytes, used: used,
	}, f.memoryV2Err
}

func (f *fakeNVML) memoryInfoV1(nvmlDevice) (nvmlMemory, error) {
	f.memoryV1Calls++
	return nvmlMemory{total: 8 << 30, free: 6<<30 - fakeReservedBytes, used: 2<<30 + fakeReservedBytes}, nil
}

func (f *fakeNVML) temperature(nvmlDevice) (uint32, error) { return 61, f.optionalErr }
func (f *fakeNVML) powerUsage(nvmlDevice) (uint32, error)  { return 123456, f.optionalErr }
func (f *fakeNVML) powerLimit(nvmlDevice) (uint32, error)  { return 220500, f.optionalErr }
func (f *fakeNVML) fanSpeed(nvmlDevice) (uint32, error)    { return 42, f.optionalErr }

func (f *fakeNVML) clockInfo(_ nvmlDevice, kind nvmlClock) (uint32, error) {
	switch kind {
	case nvmlClockGraphics:
		return 1800, nil
	case nvmlClockMemory:
		return 7001, nil
	default:
		return 0, errNVMLNotSupported
	}
}

func TestGPUUnavailable(t *testing.T) {
	gpu := NewGPU()
	var opens int
	gpu.open = func() (nvmlAPI, error) {
		opens++
		return nil, errors.New("NVML unavailable")
	}
	s := metrics.Snapshot{GPUs: []metrics.GPU{{Name: "stale"}}}
	start := time.Now()
	for range 2 {
		if err := gpu.Collect(t.Context(), &s); err != nil || len(s.GPUs) != 0 {
			t.Fatalf("unavailable Collect gave GPUs %v, error %v", s.GPUs, err)
		}
	}
	if opens != 1 || gpu.retryAt.Before(start.Add(30*time.Second)) {
		t.Fatalf("open attempts = %d, retry delay = %v", opens, gpu.retryAt.Sub(start))
	}
	gpu.retryAt = time.Time{}
	if err := gpu.Collect(t.Context(), &s); err != nil || opens != 2 {
		t.Fatalf("Collect after retry delay gave error %v and %d open attempts", err, opens)
	}
	if err := gpu.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestGPUZeroDevices(t *testing.T) {
	fake := &fakeNVML{}
	gpu := &gpuCollector{open: func() (nvmlAPI, error) { return fake, nil }}
	s := metrics.Snapshot{GPUs: []metrics.GPU{{Name: "stale"}}}
	if err := gpu.Collect(t.Context(), &s); err != nil || len(s.GPUs) != 0 {
		t.Fatalf("zero-device Collect gave GPUs %v, error %v", s.GPUs, err)
	}
	if err := gpu.Close(); err != nil || fake.shutdownCalls != 1 {
		t.Fatalf("Close gave error %v and %d shutdown calls", err, fake.shutdownCalls)
	}
}

func TestGPUCollect(t *testing.T) {
	fake := &fakeNVML{count: 1, util: nvmlUtilization{gpu: 47, memory: 23}}
	gpu := &gpuCollector{open: func() (nvmlAPI, error) { return fake, nil }}
	if gpu.Name() != "gpu" || gpu.Fields() != metrics.FieldGPUs {
		t.Fatalf("collector name = %q, fields = %v", gpu.Name(), gpu.Fields())
	}
	var first, second metrics.Snapshot
	if err := gpu.Collect(t.Context(), &first); err != nil {
		t.Fatal(err)
	}
	want := metrics.GPU{
		Name: "NVIDIA test device", UtilPct: 47, MemUtilPct: 23,
		MemTotal: 8 << 30, MemUsed: 2 << 30, TempC: 61, HasTemp: true,
		PowerW: 123.456, PowerLimitW: 220.5, HasPower: true,
		ClockCoreMHz: 1800, ClockMemMHz: 7001, FanPct: 42, HasFan: true,
	}
	if len(first.GPUs) != 1 || first.GPUs[0] != want {
		t.Fatalf("GPUs = %+v, want %+v", first.GPUs, want)
	}
	if fake.memoryV1Calls != 0 {
		t.Fatalf("successful v2 query made %d v1 calls", fake.memoryV1Calls)
	}
	fake.util.gpu = 75
	if err := gpu.Collect(t.Context(), &second); err != nil {
		t.Fatal(err)
	}
	if len(second.GPUs) != 1 || second.GPUs[0].UtilPct != 75 || first.GPUs[0] != want {
		t.Fatalf("unexpected first and second samples: %+v, %+v", first.GPUs, second.GPUs)
	}
	if fake.countCalls != 1 || fake.handleCalls != 1 || fake.nameCalls != 1 {
		t.Fatalf("enumeration calls: count=%d, handle=%d, name=%d", fake.countCalls, fake.handleCalls, fake.nameCalls)
	}
	var closer Closer = gpu
	for range 2 {
		if err := closer.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if fake.shutdownCalls != 1 {
		t.Fatalf("shutdown calls = %d", fake.shutdownCalls)
	}
}

func TestGPUMemoryVersions(t *testing.T) {
	for _, test := range []struct {
		name               string
		v2IncludesReserved bool
		v2Err              error
		wantV1Calls        int
		wantUsed           uint64
	}{
		{name: "v2 used includes reserve", v2IncludesReserved: true, wantUsed: 2 << 30},
		{name: "missing v2 symbol", v2Err: errNVMLNotSupported, wantV1Calls: 1, wantUsed: 2<<30 + fakeReservedBytes},
		{name: "v2 query error", v2Err: errors.New("driver query failed"), wantV1Calls: 1, wantUsed: 2<<30 + fakeReservedBytes},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := &fakeNVML{count: 1, memoryV2Err: test.v2Err, memoryV2IncludesReserved: test.v2IncludesReserved}
			gpu := &gpuCollector{open: func() (nvmlAPI, error) { return fake, nil }}
			var s metrics.Snapshot
			if err := gpu.Collect(t.Context(), &s); err != nil {
				t.Fatal(err)
			}
			if fake.memoryV1Calls != test.wantV1Calls {
				t.Fatalf("v1 calls = %d, want %d", fake.memoryV1Calls, test.wantV1Calls)
			}
			if len(s.GPUs) != 1 || s.GPUs[0].MemTotal != 8<<30 || s.GPUs[0].MemUsed != test.wantUsed {
				t.Fatalf("GPUs = %+v, want total 8 GiB and used %d bytes", s.GPUs, test.wantUsed)
			}
		})
	}
}

func TestNVMLMemoryV2Layout(t *testing.T) {
	var mem nvmlMemoryV2
	got := [...]uintptr{
		unsafe.Sizeof(mem), unsafe.Offsetof(mem.version), unsafe.Offsetof(mem.total),
		unsafe.Offsetof(mem.reserved), unsafe.Offsetof(mem.free), unsafe.Offsetof(mem.used),
	}
	want := [...]uintptr{40, 0, 8, 16, 24, 32}
	if got != want {
		t.Fatalf("nvmlMemoryV2 size and field offsets = %v, want %v", got, want)
	}
}

func TestGPUQueryErrors(t *testing.T) {
	queryFailed := errors.New("driver query failed")
	for _, test := range []struct {
		name        string
		optionalErr error
	}{
		{"unsupported", errNVMLNotSupported},
		{"failed", queryFailed},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := &fakeNVML{count: 1, optionalErr: test.optionalErr, utilErr: errNVMLNotSupported}
			gpu := &gpuCollector{open: func() (nvmlAPI, error) { return fake, nil }}
			t.Cleanup(func() {
				if err := gpu.Close(); err != nil {
					t.Error(err)
				}
			})
			var s metrics.Snapshot
			if err := gpu.Collect(t.Context(), &s); err != nil {
				t.Fatal(err)
			}
			want := metrics.GPU{Name: "NVIDIA test device", MemUsed: 2 << 30, MemTotal: 8 << 30, ClockCoreMHz: 1800, ClockMemMHz: 7001}
			if len(s.GPUs) != 1 || s.GPUs[0] != want {
				t.Fatalf("GPUs = %+v, want %+v", s.GPUs, want)
			}
			fake.utilErr = queryFailed
			if err := gpu.Collect(t.Context(), &s); !errors.Is(err, queryFailed) {
				t.Fatalf("Collect error = %v, want %v", err, queryFailed)
			}
		})
	}
}

func TestGPURecoversAfterNVMLReset(t *testing.T) {
	for _, test := range []struct {
		name   string
		status nvmlStatus
		fail   func(*fakeNVML, error)
	}{
		{"GPU lost", nvmlGPUIsLost, func(f *fakeNVML, err error) { f.utilErr = err }},
		{"uninitialized during optional query", nvmlUninitialized, func(f *fakeNVML, err error) { f.optionalErr = err }},
		{"driver unloaded during memory query", nvmlDriverNotLoaded, func(f *fakeNVML, err error) { f.memoryV2Err = err }},
		{"permission denied", nvmlNoPermission, func(f *fakeNVML, err error) { f.utilErr = err }},
		{"reset required", nvmlResetRequired, func(f *fakeNVML, err error) { f.utilErr = err }},
	} {
		t.Run(test.name, func(t *testing.T) {
			lost := &fakeNVML{count: 1, shutdownErr: nvmlUninitialized}
			recovered := &fakeNVML{count: 1, handleBase: 100, util: nvmlUtilization{gpu: 57}}
			var opens int
			gpu := &gpuCollector{open: func() (nvmlAPI, error) {
				opens++
				if opens == 1 {
					return lost, nil
				}
				return recovered, nil
			}}
			var s metrics.Snapshot
			if err := gpu.Collect(t.Context(), &s); err != nil || len(s.GPUs) != 1 {
				t.Fatalf("initial Collect gave GPUs %v, error %v", s.GPUs, err)
			}

			test.fail(lost, test.status)
			start := time.Now()
			err := gpu.Collect(t.Context(), &s)
			if !errors.Is(err, test.status) || !errors.Is(err, lost.shutdownErr) || len(s.GPUs) != 0 {
				t.Fatalf("failed Collect gave GPUs %v, error %v", s.GPUs, err)
			}
			if lost.shutdownCalls != 1 || gpu.api != nil || gpu.devices != nil {
				t.Fatalf("failed session retained state: shutdowns=%d, api=%v, devices=%v", lost.shutdownCalls, gpu.api, gpu.devices)
			}
			if gpu.retryAt.Before(start.Add(nvmlInitRetryDelay)) {
				t.Fatalf("retry delay = %v, want at least %v", gpu.retryAt.Sub(start), nvmlInitRetryDelay)
			}
			for range 2 {
				if err := gpu.Collect(t.Context(), &s); err != nil || len(s.GPUs) != 0 || opens != 1 {
					t.Fatalf("Collect during retry delay gave GPUs %v, error %v and %d open attempts", s.GPUs, err, opens)
				}
			}

			gpu.retryAt = time.Time{}
			if err := gpu.Collect(t.Context(), &s); err != nil || len(s.GPUs) != 1 || s.GPUs[0].UtilPct != 57 {
				t.Fatalf("recovered Collect gave GPUs %v, error %v", s.GPUs, err)
			}
			if opens != 2 || recovered.countCalls != 1 || recovered.nameCalls != 1 || recovered.lastUtilHandle != 101 {
				t.Fatalf("recovery open attempts=%d, count queries=%d, name queries=%d, queried handle=%d", opens, recovered.countCalls, recovered.nameCalls, recovered.lastUtilHandle)
			}
			if err := gpu.Close(); err != nil || lost.shutdownCalls != 1 || recovered.shutdownCalls != 1 {
				t.Fatalf("Close gave error %v and shutdown calls %d, %d", err, lost.shutdownCalls, recovered.shutdownCalls)
			}
		})
	}
}

func TestGPUWindowsNVML(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("requires Windows NVML")
	}
	gpu := NewGPU()
	open := gpu.open
	var openErr error
	gpu.open = func() (nvmlAPI, error) {
		api, err := open()
		openErr = err
		return api, err
	}
	t.Cleanup(func() {
		if err := gpu.Close(); err != nil {
			t.Error(err)
		}
	})
	var s metrics.Snapshot
	if err := gpu.Collect(t.Context(), &s); err != nil {
		t.Fatal(err)
	}
	if openErr != nil {
		t.Skipf("NVML unavailable: %v", openErr)
	}
	if len(s.GPUs) == 0 {
		t.Skip("NVML reported no devices")
	}
	for _, device := range s.GPUs {
		t.Logf("NVML sample: %+v", device)
		if !strings.Contains(device.Name, "NVIDIA") || device.MemTotal == 0 || device.UtilPct < 0 || device.UtilPct > 100 {
			t.Errorf("unexpected GPU sample: %+v", device)
		}
	}
}
