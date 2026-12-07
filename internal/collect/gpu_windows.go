package collect

import (
	"errors"
	"fmt"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type windowsNVML struct {
	dll                       *windows.DLL
	stop, count, handle, name *windows.Proc
	util, temp, clock         *windows.Proc
	memoryV1, memoryV2        *windows.Proc
	power, enforcedPower, fan *windows.Proc
}

func openNVML() (nvmlAPI, error) {
	dll, err := loadNVML(windows.LoadLibraryEx, windows.KnownFolderPath)
	if err != nil {
		return nil, err
	}
	n := &windowsNVML{dll: dll}
	var init *windows.Proc
	for _, entry := range [...]struct {
		name string
		dst  **windows.Proc
	}{
		{"nvmlInit_v2", &init},
		{"nvmlShutdown", &n.stop},
		{"nvmlDeviceGetCount_v2", &n.count},
		{"nvmlDeviceGetHandleByIndex_v2", &n.handle},
		{"nvmlDeviceGetName", &n.name},
		{"nvmlDeviceGetUtilizationRates", &n.util},
	} {
		proc, err := dll.FindProc(entry.name)
		if err != nil {
			return nil, errors.Join(err, dll.Release())
		}
		*entry.dst = proc
	}
	n.memoryV2, _ = dll.FindProc("nvmlDeviceGetMemoryInfo_v2")
	n.memoryV1, _ = dll.FindProc("nvmlDeviceGetMemoryInfo")
	n.temp, _ = dll.FindProc("nvmlDeviceGetTemperature")
	n.power, _ = dll.FindProc("nvmlDeviceGetPowerUsage")
	n.enforcedPower, _ = dll.FindProc("nvmlDeviceGetEnforcedPowerLimit")
	n.clock, _ = dll.FindProc("nvmlDeviceGetClockInfo")
	n.fan, _ = dll.FindProc("nvmlDeviceGetFanSpeed")

	status, _, _ := syscall.SyscallN(init.Addr())
	if err := nvmlError(init, status); err != nil {
		return nil, errors.Join(err, dll.Release())
	}
	return n, nil
}

func loadNVML(
	loadLibrary func(string, windows.Handle, uintptr) (windows.Handle, error),
	knownFolder func(*windows.KNOWNFOLDERID, uint32) (string, error),
) (*windows.DLL, error) {
	const name = "nvml.dll"
	handle, sysErr := loadLibrary(name, 0, windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	if sysErr == nil {
		return &windows.DLL{Name: name, Handle: handle}, nil
	}
	sysErr = fmt.Errorf("load System32 %s: %w", name, sysErr)
	programFiles, err := knownFolder(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return nil, errors.Join(sysErr, fmt.Errorf("locate Program Files: %w", err))
	}
	if !filepath.IsAbs(programFiles) {
		return nil, errors.Join(sysErr, fmt.Errorf("Program Files path is not absolute: %q", programFiles))
	}
	path := filepath.Join(programFiles, "NVIDIA Corporation", "NVSMI", name)
	handle, err = loadLibrary(path, 0, windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	if err != nil {
		return nil, errors.Join(sysErr, fmt.Errorf("load %s: %w", path, err))
	}
	return &windows.DLL{Name: path, Handle: handle}, nil
}

func nvmlError(proc *windows.Proc, status uintptr) error {
	// NVML returns a C enum. Only the low 32 bits of the return register are defined.
	switch code := nvmlStatus(status); code {
	case 0: // NVML_SUCCESS
		return nil
	case 3: // NVML_ERROR_NOT_SUPPORTED
		return errNVMLNotSupported
	default:
		return fmt.Errorf("%s: %w", proc.Name, code)
	}
}

func (n *windowsNVML) shutdown() error {
	status, _, _ := syscall.SyscallN(n.stop.Addr())
	return errors.Join(nvmlError(n.stop, status), n.dll.Release())
}

func (n *windowsNVML) deviceCount() (uint32, error) {
	var count uint32
	status, _, _ := syscall.SyscallN(n.count.Addr(), uintptr(unsafe.Pointer(&count)))
	return count, nvmlError(n.count, status)
}

func (n *windowsNVML) deviceHandle(index uint32) (nvmlDevice, error) {
	var device nvmlDevice
	status, _, _ := syscall.SyscallN(n.handle.Addr(), uintptr(index), uintptr(unsafe.Pointer(&device)))
	return device, nvmlError(n.handle, status)
}

func (n *windowsNVML) deviceName(device nvmlDevice) (string, error) {
	var name [96]byte
	status, _, _ := syscall.SyscallN(n.name.Addr(), uintptr(device), uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	if err := nvmlError(n.name, status); err != nil {
		return "", err
	}
	return windows.ByteSliceToString(name[:]), nil
}

func (n *windowsNVML) utilization(device nvmlDevice) (nvmlUtilization, error) {
	var util nvmlUtilization
	status, _, _ := syscall.SyscallN(n.util.Addr(), uintptr(device), uintptr(unsafe.Pointer(&util)))
	return util, nvmlError(n.util, status)
}

func (n *windowsNVML) memoryInfoV2(device nvmlDevice) (nvmlMemoryV2, error) {
	if n.memoryV2 == nil {
		return nvmlMemoryV2{}, errNVMLNotSupported
	}
	const version = uint32(unsafe.Sizeof(nvmlMemoryV2{})) | (2 << 24)
	mem := nvmlMemoryV2{version: version}
	status, _, _ := syscall.SyscallN(n.memoryV2.Addr(), uintptr(device), uintptr(unsafe.Pointer(&mem)))
	return mem, nvmlError(n.memoryV2, status)
}

func (n *windowsNVML) memoryInfoV1(device nvmlDevice) (nvmlMemory, error) {
	if n.memoryV1 == nil {
		return nvmlMemory{}, errNVMLNotSupported
	}
	var mem nvmlMemory
	status, _, _ := syscall.SyscallN(n.memoryV1.Addr(), uintptr(device), uintptr(unsafe.Pointer(&mem)))
	return mem, nvmlError(n.memoryV1, status)
}

func (n *windowsNVML) temperature(device nvmlDevice) (uint32, error) {
	const temperatureGPU = 0
	return nvmlQuerySelector(n.temp, device, temperatureGPU)
}

func (n *windowsNVML) clockInfo(device nvmlDevice, kind nvmlClock) (uint32, error) {
	return nvmlQuerySelector(n.clock, device, uint32(kind))
}

func (n *windowsNVML) powerUsage(device nvmlDevice) (uint32, error) {
	return nvmlQueryUint(n.power, device)
}

func (n *windowsNVML) powerLimit(device nvmlDevice) (uint32, error) {
	return nvmlQueryUint(n.enforcedPower, device)
}

func (n *windowsNVML) fanSpeed(device nvmlDevice) (uint32, error) {
	return nvmlQueryUint(n.fan, device)
}

func nvmlQueryUint(proc *windows.Proc, device nvmlDevice) (uint32, error) {
	if proc == nil {
		return 0, errNVMLNotSupported
	}
	var value uint32
	status, _, _ := syscall.SyscallN(proc.Addr(), uintptr(device), uintptr(unsafe.Pointer(&value)))
	return value, nvmlError(proc, status)
}

func nvmlQuerySelector(proc *windows.Proc, device nvmlDevice, selector uint32) (uint32, error) {
	if proc == nil {
		return 0, errNVMLNotSupported
	}
	var value uint32
	status, _, _ := syscall.SyscallN(proc.Addr(), uintptr(device), uintptr(selector), uintptr(unsafe.Pointer(&value)))
	return value, nvmlError(proc, status)
}
