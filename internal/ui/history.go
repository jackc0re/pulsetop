package ui

import "github.com/jackc0re/pulsetop/internal/metrics"

// minHistory is the smallest history ring. A ring holds two samples per graph
// cell (braille cells are two samples wide), so the minimum covers a graph of
// 60 cells even before the first WindowSizeMsg tells us the real width.
const minHistory = 120

// history holds one ring per graphed series. Rings are created on demand for
// adapters and GPUs and share one capacity, which follows the width of the
// widest graph on screen.
type history struct {
	capacity int
	cpu      *metrics.Ring[float64]
	mem      *metrics.Ring[float64]
	gpus     map[int]*metrics.Ring[float64]
	down     map[string]*metrics.Ring[float64]
	up       map[string]*metrics.Ring[float64]
}

func (h *history) init(capacity int) {
	h.capacity = max(capacity, minHistory)
	h.cpu = metrics.NewRing[float64](h.capacity)
	h.mem = metrics.NewRing[float64](h.capacity)
	h.gpus = map[int]*metrics.Ring[float64]{}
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
	h.cpu.Resize(capacity)
	h.mem.Resize(capacity)
	for _, r := range h.gpus {
		r.Resize(capacity)
	}
	for _, r := range h.down {
		r.Resize(capacity)
	}
	for _, r := range h.up {
		r.Resize(capacity)
	}
}

func ringFor(m map[string]*metrics.Ring[float64], key string, capacity int) *metrics.Ring[float64] {
	r, ok := m[key]
	if !ok {
		r = metrics.NewRing[float64](capacity)
		m[key] = r
	}
	return r
}

func (h *history) gpuRing(index int) *metrics.Ring[float64] {
	r, ok := h.gpus[index]
	if !ok {
		r = metrics.NewRing[float64](h.capacity)
		h.gpus[index] = r
	}
	return r
}

func (h *history) downRing(name string) *metrics.Ring[float64] {
	return ringFor(h.down, name, h.capacity)
}

func (h *history) upRing(name string) *metrics.Ring[float64] {
	return ringFor(h.up, name, h.capacity)
}

// ringValues returns the samples of r, oldest first; a missing ring gives nil.
func ringValues(r *metrics.Ring[float64]) []float64 {
	if r == nil {
		return nil
	}
	return r.Values()
}

// historyCap is the ring capacity for a layout: two samples per cell of the
// widest graph, never below minHistory.
func historyCap(l Layout) int {
	widest := 0
	for _, r := range l.Panels {
		widest = max(widest, r.W-2)
	}
	return max(minHistory, 2*widest)
}
