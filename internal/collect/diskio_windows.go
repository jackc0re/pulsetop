package collect

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unsafe"

	"github.com/shirou/gopsutil/v4/disk"
	"golang.org/x/sys/windows"
)

// gopsutil's Windows IOCounters opens fixed drive letters. The same IOCTL
// issued to PhysicalDrive devices includes disks without mounted volumes and
// counts each disk once regardless of how many volumes it contains.
func physicalDiskCounters(ctx context.Context) (map[string]disk.IOCountersStat, error) {
	devices, err := physicalDiskNames(ctx)
	if err != nil {
		return nil, err
	}
	counters := make(map[string]disk.IOCountersStat, len(devices))
	var firstErr error
	for _, device := range devices {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		stat, err := readPhysicalDisk(device)
		switch {
		case err == nil:
			counters[device] = stat
		case errors.Is(err, windows.ERROR_FILE_NOT_FOUND), errors.Is(err, windows.ERROR_NOT_READY),
			errors.Is(err, windows.ERROR_INVALID_FUNCTION), errors.Is(err, windows.ERROR_NOT_SUPPORTED):
			// The disk was removed, is not ready, or has no performance counters.
		default:
			// One unreadable disk (e.g. access denied) must not hide the
			// others' traffic; fail only when no disk could be read.
			if firstErr == nil {
				firstErr = fmt.Errorf("sample %s: %w", device, err)
			}
		}
	}
	if len(counters) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return counters, nil
}

func physicalDiskNames(ctx context.Context) ([]string, error) {
	for size := 4096; ; size *= 2 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		buffer := make([]uint16, size)
		n, err := windows.QueryDosDevice(nil, &buffer[0], uint32(size))
		if errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("enumerate physical disks: %w", err)
		}
		var devices []string
		start := 0
		for end, ch := range buffer[:n] {
			if ch != 0 {
				continue
			}
			name := windows.UTF16ToString(buffer[start:end])
			start = end + 1
			if suffix, ok := strings.CutPrefix(name, "PhysicalDrive"); ok && suffix != "" &&
				strings.Trim(suffix, "0123456789") == "" {
				devices = append(devices, name)
			}
		}
		return devices, nil
	}
}

func readPhysicalDisk(name string) (disk.IOCountersStat, error) {
	path := windows.StringToUTF16Ptr(`\\.\` + name)
	h, err := windows.CreateFile(path, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return disk.IOCountersStat{}, err
	}
	defer windows.CloseHandle(h)
	const ioctlDiskPerformance = 0x70020
	// DISK_PERFORMANCE begins with two signed LARGE_INTEGER byte counters.
	// Reserve space for the full 88-byte reply, including C alignment padding.
	var data [11]int64
	var returned uint32
	err = windows.DeviceIoControl(h, ioctlDiskPerformance, nil, 0, (*byte)(unsafe.Pointer(&data[0])),
		uint32(unsafe.Sizeof(data)), &returned, nil)
	if err != nil {
		return disk.IOCountersStat{}, err
	}
	if returned < 16 || data[0] < 0 || data[1] < 0 {
		return disk.IOCountersStat{}, fmt.Errorf("invalid disk performance counters")
	}
	return disk.IOCountersStat{ReadBytes: uint64(data[0]), WriteBytes: uint64(data[1])}, nil
}
