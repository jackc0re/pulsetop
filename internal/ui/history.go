package ui

import (
	"time"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

// minHistory is the smallest history ring. A ring holds two samples per graph
// cell (braille cells are two samples wide), so the minimum covers a graph of
// 60 cells even before the first WindowSizeMsg tells us the real width.
const minHistory = 120

// gpuKey identifies one card's history. The NVML index alone is not enough: if
// a card is swapped out, its replacement would inherit the old graph.
type gpuKey struct {
	Index int
	Name  string
}

func keyOf(g metrics.GPU) gpuKey { return gpuKey{Index: g.Index, Name: g.Name} }

// history holds one ring per graphed series. Rings are created on demand for
// adapters and GPUs, keyed by name, and share one capacity: two samples per cell
// of the widest graph the current layout draws.
type history struct {
	capacity int
	// times holds when each sample was taken, aligned with every series, so
	// the time axis reflects the samples on screen even after the refresh
	// interval changed.
	times  *metrics.Ring[time.Time]
	cpu    *metrics.Ring[float64]
	mem    *metrics.Ring[float64]
	diskIO *metrics.Ring[float64]
	gpus   map[gpuKey]gpuHistory
	down   map[string]*metrics.Ring[float64]
	up     map[string]*metrics.Ring[float64]
}

type gpuHistory struct {
	util, vram, power, temp *metrics.Ring[float64]
}

func (h *history) init(capacity int) {
	h.capacity = max(capacity, minHistory)
	h.times = metrics.NewRing[time.Time](h.capacity)
	h.cpu = metrics.NewRing[float64](h.capacity)
	h.mem = metrics.NewRing[float64](h.capacity)
	h.diskIO = metrics.NewRing[float64](h.capacity)
	h.gpus = map[gpuKey]gpuHistory{}
	h.down = map[string]*metrics.Ring[float64]{}
	h.up = map[string]*metrics.Ring[float64]{}
}

// resize changes the capacity of every existing ring, keeping the newest
// samples so a resize does not blank the graphs.
func (h *history) resize(capacity int) {
	capacity = max(capacity, minHistory)
	if capacity == h.capacity {
		return
	}
	h.capacity = capacity
	if h.cpu == nil {
		h.init(capacity)
		return
	}
	h.times.Resize(capacity)
	h.cpu.Resize(capacity)
	h.mem.Resize(capacity)
	h.diskIO.Resize(capacity)
	for _, gpu := range h.gpus {
		gpu.util.Resize(capacity)
		gpu.vram.Resize(capacity)
		gpu.power.Resize(capacity)
		gpu.temp.Resize(capacity)
	}
	for _, r := range h.down {
		r.Resize(capacity)
	}
	for _, r := range h.up {
		r.Resize(capacity)
	}
}

func ringFor(m map[string]*metrics.Ring[float64], name string, capacity int) *metrics.Ring[float64] {
	r, ok := m[name]
	if !ok {
		r = metrics.NewRing[float64](capacity)
		m[name] = r
	}
	return r
}

func (h *history) gpuSeries(key gpuKey) gpuHistory {
	series, ok := h.gpus[key]
	if !ok {
		series = gpuHistory{
			util:  metrics.NewRing[float64](h.capacity),
			vram:  metrics.NewRing[float64](h.capacity),
			power: metrics.NewRing[float64](h.capacity),
			temp:  metrics.NewRing[float64](h.capacity),
		}
		h.gpus[key] = series
	}
	return series
}

func (h *history) downRing(name string) *metrics.Ring[float64] {
	return ringFor(h.down, name, h.capacity)
}

func (h *history) upRing(name string) *metrics.Ring[float64] {
	return ringFor(h.up, name, h.capacity)
}

// prune drops the rings of cards and adapters that are no longer in the
// snapshot, so a removed GPU or unplugged adapter leaves nothing behind (and
// nothing is pushed for it while it stays gone).
func (h *history) prune(gpus []metrics.GPU, ifaces []metrics.NetIface) {
	if len(h.gpus) > 0 {
		live := make(map[gpuKey]bool, len(gpus))
		for _, g := range gpus {
			live[keyOf(g)] = true
		}
		for key := range h.gpus {
			if !live[key] {
				delete(h.gpus, key)
			}
		}
	}
	if len(h.down) > 0 || len(h.up) > 0 {
		live := make(map[string]bool, len(ifaces))
		for _, n := range ifaces {
			live[n.Name] = true
		}
		for name := range h.down {
			if !live[name] {
				delete(h.down, name)
			}
		}
		for name := range h.up {
			if !live[name] {
				delete(h.up, name)
			}
		}
	}
}

// ringValues returns the samples of r, oldest first; a missing ring gives nil.
func ringValues(r *metrics.Ring[float64]) []float64 {
	if r == nil {
		return nil
	}
	return r.Values()
}

// drawsGraph reports whether a panel's content includes a history graph; the
// width of the others does not matter to the ring size.
func drawsGraph(p Panel) bool {
	switch p {
	case PanelCPU, PanelGPU, PanelMem, PanelNet:
		return true
	}
	return false
}

// historyCap is the ring capacity for a computed layout: two samples per cell of
// the widest graph that layout actually draws, never below minHistory.
func historyCap(l Layout) int {
	widest := 0
	for p, r := range l.Panels {
		if drawsGraph(p) {
			widest = max(widest, r.W-2)
		}
	}
	return max(minHistory, 2*widest)
}

// span is how much time the newest samples of a graph cover. Recorded
// timestamps are used where there are any; the part of the graph not filled
// yet counts at the current interval. Each sample stands for one interval, so
// samples taken at a steady interval i span samples*i.
func (h *history) span(samples int, interval time.Duration) time.Duration {
	if samples <= 0 {
		return 0
	}
	n := 0
	if h.times != nil {
		n = h.times.Len()
	}
	visible := min(n, samples)
	span := time.Duration(samples-visible) * interval
	if visible > 0 {
		newest, oldest := h.times.At(n-1), h.times.At(n-visible)
		if d := newest.Sub(oldest); d > 0 {
			span += d
		}
		span += interval
	}
	return span
}
