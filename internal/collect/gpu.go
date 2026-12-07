package collect

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

const nvmlInitRetryDelay = 30 * time.Second

var errNVMLNotSupported = errors.New("NVML query not supported")

type nvmlStatus int32

const (
	nvmlUninitialized   nvmlStatus = 1
	nvmlInvalidArgument nvmlStatus = 2
	nvmlNoPermission    nvmlStatus = 4
	nvmlDriverNotLoaded nvmlStatus = 9
	nvmlGPUIsLost       nvmlStatus = 15
	nvmlResetRequired   nvmlStatus = 16
)

func (s nvmlStatus) Error() string { return fmt.Sprintf("NVML status %d", int32(s)) }

func needsNVMLReinit(err error) bool {
	status, ok := errors.AsType[nvmlStatus](err)
	if !ok {
		return false
	}
	switch status {
	case nvmlUninitialized, nvmlNoPermission, nvmlDriverNotLoaded, nvmlGPUIsLost, nvmlResetRequired:
		return true
	default:
		return false
	}
}

// Only these statuses from handle and name lookups indicate that enumeration
// cannot continue with the other devices in the same NVML session.
func nvmlUnavailable(err error) bool {
	return errors.Is(err, nvmlUninitialized) || errors.Is(err, nvmlDriverNotLoaded)
}

func invalidatesNVMLDevices(err error) bool {
	return errors.Is(err, nvmlInvalidArgument) || needsNVMLReinit(err)
}

type nvmlDevice uintptr

type nvmlClock uint32

const (
	nvmlClockGraphics nvmlClock = 0
	nvmlClockMemory   nvmlClock = 2
)

// These structures match NVML's nvmlUtilization_t and nvmlMemory_t (v1).
type nvmlUtilization struct {
	gpu    uint32
	memory uint32
}

type nvmlMemory struct {
	total uint64
	free  uint64
	used  uint64
}

// nvmlMemoryV2 matches nvmlMemory_v2_t. Keep the four bytes of C padding
// explicit so the uint64 fields start at offset 8 on 32-bit Go too.
type nvmlMemoryV2 struct {
	version  uint32
	_        uint32
	total    uint64
	reserved uint64
	free     uint64
	used     uint64
}

// nvmlAPI represents an initialized NVML session.
type nvmlAPI interface {
	shutdown() error
	deviceCount() (uint32, error)
	deviceHandle(index uint32) (nvmlDevice, error)
	deviceName(nvmlDevice) (string, error)
	utilization(nvmlDevice) (nvmlUtilization, error)
	temperature(nvmlDevice) (uint32, error)
	memoryInfoV2(nvmlDevice) (nvmlMemoryV2, error)
	memoryInfoV1(nvmlDevice) (nvmlMemory, error)
	powerUsage(nvmlDevice) (uint32, error)
	powerLimit(nvmlDevice) (uint32, error)
	clockInfo(nvmlDevice, nvmlClock) (uint32, error)
	fanSpeed(nvmlDevice) (uint32, error)
}

type gpuDevice struct {
	index  int
	handle nvmlDevice
	name   string
}

type nvmlMemoryVersion uint8

const (
	nvmlMemoryUnselected nvmlMemoryVersion = iota
	nvmlMemoryVersion1
	nvmlMemoryVersion2
)

type gpuCollector struct {
	open          func() (nvmlAPI, error)
	api           nvmlAPI
	retryAt       time.Time
	devices       []gpuDevice
	memoryVersion nvmlMemoryVersion
	closed        bool
}

// NewGPU returns a collector that loads NVML on its first sample.
func NewGPU() *gpuCollector { return &gpuCollector{open: openNVML} }

func (*gpuCollector) Name() string          { return "gpu" }
func (*gpuCollector) Fields() metrics.Field { return metrics.FieldGPUs }

func (g *gpuCollector) Collect(ctx context.Context, s *metrics.Snapshot) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.GPUs = nil
	if g.closed {
		return nil
	}
	if g.api == nil {
		if time.Now().Before(g.retryAt) {
			return nil
		}
		api, err := g.open()
		if err != nil {
			g.retryAt = time.Now().Add(nvmlInitRetryDelay)
			return ctx.Err()
		}
		g.api = api
	}
	if g.devices == nil {
		if err := g.cacheDevices(ctx); err != nil {
			return g.handleQueryError(err)
		}
	}

	gpus := make([]metrics.GPU, len(g.devices))
	for i, device := range g.devices {
		gpu, err := g.sampleDevice(ctx, device)
		if err != nil {
			return g.handleQueryError(fmt.Errorf("GPU %d: %w", device.index, err))
		}
		gpus[i] = gpu
	}
	s.GPUs = gpus
	return nil
}

func (g *gpuCollector) cacheDevices(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	count, err := g.api.deviceCount()
	if err != nil {
		return fmt.Errorf("get GPU count: %w", err)
	}
	devices := make([]gpuDevice, 0, count)
	for index := range count {
		if err := ctx.Err(); err != nil {
			return err
		}
		handle, err := g.api.deviceHandle(index)
		if err != nil {
			if nvmlUnavailable(err) {
				return fmt.Errorf("get GPU %d handle: %w", index, err)
			}
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		name, err := g.api.deviceName(handle)
		if err != nil {
			if nvmlUnavailable(err) {
				return fmt.Errorf("get GPU %d name: %w", index, err)
			}
			continue
		}
		devices = append(devices, gpuDevice{index: int(index), handle: handle, name: name})
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	g.devices = devices
	return nil
}

func (g *gpuCollector) sampleDevice(ctx context.Context, device gpuDevice) (metrics.GPU, error) {
	gpu := metrics.GPU{Index: device.index, Name: device.name}
	if err := ctx.Err(); err != nil {
		return gpu, err
	}
	if util, err := g.api.utilization(device.handle); err == nil {
		gpu.UtilPct, gpu.MemUtilPct = float64(util.gpu), float64(util.memory)
	} else if !errors.Is(err, errNVMLNotSupported) {
		return gpu, fmt.Errorf("get utilization: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return gpu, err
	}
	if total, used, err := g.sampleMemory(ctx, device.handle); err == nil {
		gpu.MemTotal, gpu.MemUsed = total, used
	} else if !errors.Is(err, errNVMLNotSupported) {
		return gpu, fmt.Errorf("get memory info: %w", err)
	}
	for _, clock := range [...]struct {
		kind nvmlClock
		mhz  *float64
	}{
		{nvmlClockGraphics, &gpu.ClockCoreMHz},
		{nvmlClockMemory, &gpu.ClockMemMHz},
	} {
		if err := ctx.Err(); err != nil {
			return gpu, err
		}
		if mhz, err := g.api.clockInfo(device.handle, clock.kind); err == nil {
			*clock.mhz = float64(mhz)
		} else if !errors.Is(err, errNVMLNotSupported) {
			return gpu, fmt.Errorf("get clock %d: %w", clock.kind, err)
		}
	}

	if err := ctx.Err(); err != nil {
		return gpu, err
	}
	if temp, err := g.api.temperature(device.handle); err == nil {
		gpu.TempC, gpu.HasTemp = float64(temp), true
	} else if invalidatesNVMLDevices(err) {
		return gpu, fmt.Errorf("get temperature: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return gpu, err
	}
	if power, err := g.api.powerUsage(device.handle); err == nil {
		gpu.PowerW, gpu.HasPower = watts(power), true
	} else if invalidatesNVMLDevices(err) {
		return gpu, fmt.Errorf("get power usage: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return gpu, err
	}
	if limit, err := g.api.powerLimit(device.handle); err == nil {
		gpu.PowerLimitW = watts(limit)
	} else if invalidatesNVMLDevices(err) {
		return gpu, fmt.Errorf("get power limit: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return gpu, err
	}
	if fan, err := g.api.fanSpeed(device.handle); err == nil {
		gpu.FanPct, gpu.HasFan = float64(fan), true
	} else if invalidatesNVMLDevices(err) {
		return gpu, fmt.Errorf("get fan speed: %w", err)
	}
	return gpu, ctx.Err()
}

func (g *gpuCollector) sampleMemory(ctx context.Context, device nvmlDevice) (total, used uint64, err error) {
	if g.memoryVersion != nvmlMemoryVersion1 {
		mem, err := g.api.memoryInfoV2(device)
		if err == nil {
			g.memoryVersion = nvmlMemoryVersion2
			used := mem.used
			// Older drivers include reserved bytes in used, so used and free alone add up to total.
			if mem.free <= mem.total && used == mem.total-mem.free {
				used -= min(used, mem.reserved)
			}
			return mem.total, used, nil
		}
		if g.memoryVersion == nvmlMemoryVersion2 || invalidatesNVMLDevices(err) {
			return 0, 0, err
		}
		if err := ctx.Err(); err != nil {
			return 0, 0, err
		}
	}
	// V1 includes the reserved bytes and provides no separate count to subtract.
	mem, err := g.api.memoryInfoV1(device)
	if err == nil {
		g.memoryVersion = nvmlMemoryVersion1
	}
	return mem.total, mem.used, err
}

func watts(milliwatts uint32) float64 { return float64(milliwatts) / 1000 }

func (g *gpuCollector) handleQueryError(err error) error {
	if errors.Is(err, nvmlInvalidArgument) {
		g.devices = nil
	}
	if !needsNVMLReinit(err) {
		return err
	}
	shutdownErr := g.releaseNVML()
	g.retryAt = time.Now().Add(nvmlInitRetryDelay)
	if shutdownErr != nil {
		return errors.Join(err, fmt.Errorf("shutdown NVML: %w", shutdownErr))
	}
	return err
}

func (g *gpuCollector) Close() error {
	g.closed = true
	return g.releaseNVML()
}

func (g *gpuCollector) releaseNVML() error {
	api := g.api
	g.api, g.devices = nil, nil
	g.memoryVersion = nvmlMemoryUnselected
	if api == nil {
		return nil
	}
	return api.shutdown()
}
