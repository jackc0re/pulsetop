package collect

import (
	"context"
	"fmt"
	"math"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	pdhValidData   = 0
	pdhNewData     = 1
	pdhMoreData    = 0x800007d2
	pdhFmtDouble   = 0x00000200
	pdhFmtLarge    = 0x00000400
	pdhFmtNoScale  = 0x00001000
	pdhFmtNoCap100 = 0x00008000

	gpuEnginePath = `\GPU Engine(*)\Utilization Percentage`
	gpuMemoryPath = `\GPU Process Memory(*)\Dedicated Usage`
	gpuQueryRetry = 30 * time.Second
)

var (
	pdhDLL               = windows.NewLazySystemDLL("pdh.dll")
	pdhOpenQuery         = pdhDLL.NewProc("PdhOpenQueryW")
	pdhAddEnglishCounter = pdhDLL.NewProc("PdhAddEnglishCounterW")
	pdhCollectQueryData  = pdhDLL.NewProc("PdhCollectQueryData")
	pdhGetFormattedArray = pdhDLL.NewProc("PdhGetFormattedCounterArrayW")
	pdhCloseQuery        = pdhDLL.NewProc("PdhCloseQuery")
)

type gpuProcessQuery struct {
	query, engine, memory uintptr
	warmed                bool
	retryAt               time.Time
	buffer                []uint64 // aligned storage for PDH records and instance names
}

// pdhItem matches PDH_FMT_COUNTERVALUE_ITEM_W. The embedded formatted value
// starts on an eight-byte boundary on both 32-bit and 64-bit Windows.
type pdhItem struct {
	name   *uint16
	_      [8 - unsafe.Sizeof(uintptr(0))]byte
	status uint32
	_      uint32
	value  uint64 // double bits or signed LARGE, depending on the requested format
}

func (q *gpuProcessQuery) open() bool {
	for _, proc := range [...]*windows.LazyProc{
		pdhOpenQuery, pdhAddEnglishCounter, pdhCollectQueryData, pdhGetFormattedArray, pdhCloseQuery,
	} {
		if proc.Find() != nil {
			return false
		}
	}
	var query uintptr
	status, _, _ := pdhOpenQuery.Call(0, 0, uintptr(unsafe.Pointer(&query)))
	if uint32(status) != 0 {
		return false
	}
	q.query = query
	q.engine = addGPUCounter(query, gpuEnginePath)
	q.memory = addGPUCounter(query, gpuMemoryPath)
	if q.engine == 0 && q.memory == 0 {
		_ = q.close()
		return false
	}
	return true
}

func addGPUCounter(query uintptr, path string) uintptr {
	var counter uintptr
	status, _, _ := pdhAddEnglishCounter.Call(query,
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(path))), 0, uintptr(unsafe.Pointer(&counter)))
	if uint32(status) != 0 {
		return 0
	}
	return counter
}

func (q *gpuProcessQuery) sample(ctx context.Context) ([]gpuEngineSample, []gpuMemorySample) {
	if q.query == 0 {
		now := time.Now()
		if now.Before(q.retryAt) {
			return nil, nil
		}
		if !q.open() {
			q.retryAt = now.Add(gpuQueryRetry)
			return nil, nil
		}
	}
	if ctx.Err() != nil {
		return nil, nil
	}
	status, _, _ := pdhCollectQueryData.Call(q.query)
	if uint32(status) != 0 {
		q.warmed = false
		return nil, nil
	}

	var engines []gpuEngineSample
	// Utilization needs two successful collections. Dedicated usage is a gauge.
	if q.warmed && q.engine != 0 {
		for _, item := range q.formatted(ctx, q.engine, pdhFmtDouble|pdhFmtNoCap100) {
			if item.status == pdhValidData || item.status == pdhNewData {
				engines = append(engines, gpuEngineSample{windows.UTF16PtrToString(item.name), math.Float64frombits(item.value)})
			}
		}
	}
	q.warmed = true
	var memory []gpuMemorySample
	if q.memory != 0 {
		for _, item := range q.formatted(ctx, q.memory, pdhFmtLarge|pdhFmtNoScale) {
			if (item.status == pdhValidData || item.status == pdhNewData) && int64(item.value) >= 0 {
				memory = append(memory, gpuMemorySample{windows.UTF16PtrToString(item.name), item.value})
			}
		}
	}
	return engines, memory
}

// formatted returns a view into q.buffer, valid until the next call.
func (q *gpuProcessQuery) formatted(ctx context.Context, counter uintptr, format uint32) []pdhItem {
	const itemSize = unsafe.Sizeof(pdhItem{})
	for range 3 {
		if ctx.Err() != nil {
			break
		}
		// Ask for the required size first: PDH only guarantees to report it
		// when the size passed in is zero, and an undersized nonzero buffer
		// may fail with PDH_INVALID_ARGUMENT instead of PDH_MORE_DATA.
		var count, size uint32
		status, _, _ := pdhGetFormattedArray.Call(counter, uintptr(format), uintptr(unsafe.Pointer(&size)),
			uintptr(unsafe.Pointer(&count)), 0)
		if (uint32(status) != pdhMoreData && uint32(status) != 0) || size == 0 {
			return nil
		}
		if needed := int((uint64(size) + 7) / 8); needed > len(q.buffer) {
			q.buffer = make([]uint64, needed)
		}
		size = uint32(len(q.buffer) * 8)
		ptr := unsafe.Pointer(unsafe.SliceData(q.buffer))
		status, _, _ = pdhGetFormattedArray.Call(counter, uintptr(format), uintptr(unsafe.Pointer(&size)),
			uintptr(unsafe.Pointer(&count)), uintptr(ptr))
		switch uint32(status) {
		case 0:
			if uint64(count)*uint64(itemSize) <= uint64(len(q.buffer))*8 {
				return unsafe.Slice((*pdhItem)(ptr), int(count))
			}
			return nil
		case pdhMoreData:
			// Instances appeared between the two calls; size the buffer again.
		default:
			return nil
		}
	}
	return nil
}

func (q *gpuProcessQuery) close() error {
	if q.query == 0 {
		return nil
	}
	status, _, _ := pdhCloseQuery.Call(q.query)
	q.query, q.engine, q.memory = 0, 0, 0
	q.warmed = false
	if uint32(status) != 0 {
		return fmt.Errorf("close GPU process query: PDH status %#x", uint32(status))
	}
	return nil
}
