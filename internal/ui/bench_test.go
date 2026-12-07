package ui

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// sinkFrame keeps the rendered frames alive, so the compiler cannot drop them.
var sinkFrame string

// BenchmarkFrameRebuild measures a refresh with fully populated histories.
func BenchmarkFrameRebuild(b *testing.B) {
	for _, mode := range []layoutMode{focusMode, dashboardMode} {
		for _, size := range [][2]int{{120, 40}, {160, 50}, {220, 60}} {
			b.Run(fmt.Sprintf("%s/%dx%d", mode, size[0], size[1]), func(b *testing.B) {
				src := &fakeSource{snap: testSnapshot(), interval: 250 * time.Millisecond}
				m := NewWithOptions(src, Options{Layout: string(mode)})
				m.SetSize(size[0], size[1])
				for i := range m.hist.capacity {
					src.snap.Time = src.snap.Time.Add(src.interval)
					src.snap.CPU.TotalPct = float64(i * 17 % 100)
					src.snap.GPUs = slices.Clone(src.snap.GPUs)
					src.snap.GPUs[0].UtilPct = float64(i * 11 % 100)
					src.snap.GPUs[0].MemUsed = uint64(1+i/5%8) << 30
					m.Refresh()
				}

				b.ReportAllocs()
				for b.Loop() {
					m.invalidate()
					sinkFrame = m.View().Content
				}
			})
		}
	}
}

// BenchmarkFrameCached measures View when the last frame is still current.
func BenchmarkFrameCached(b *testing.B) {
	m := newTestModel(testSnapshot(), 120, 40)
	sinkFrame = m.View().Content
	b.ReportAllocs()
	for b.Loop() {
		sinkFrame = m.View().Content
	}
}

// BenchmarkRefresh measures the history bookkeeping a tick costs.
func BenchmarkRefresh(b *testing.B) {
	src := &fakeSource{snap: testSnapshot(), interval: time.Second}
	m := New(src)
	m.SetSize(120, 40)
	b.ReportAllocs()
	for b.Loop() {
		advance(src)
		m.Refresh()
	}
}
