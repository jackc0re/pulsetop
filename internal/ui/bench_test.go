package ui

import "testing"

// sinkFrame keeps the rendered frames alive, so the compiler cannot drop them.
var sinkFrame string

// BenchmarkFrameRebuild measures rendering a 120x40 frame from scratch: the
// cost the refresh loop pays on a tick that changed data.
func BenchmarkFrameRebuild(b *testing.B) {
	m := newTestModel(testSnapshot(), 120, 40)
	b.ReportAllocs()
	for b.Loop() {
		m.invalidate()
		sinkFrame = m.View().Content
	}
}

// BenchmarkFrameLargeRebuild is the same at 200x60, where the graphs are widest.
func BenchmarkFrameLargeRebuild(b *testing.B) {
	m := newTestModel(testSnapshot(), 200, 60)
	b.ReportAllocs()
	for b.Loop() {
		m.invalidate()
		sinkFrame = m.View().Content
	}
}

// BenchmarkFrameCached is what View costs when nothing changed: the cached
// frame, no rendering at all.
func BenchmarkFrameCached(b *testing.B) {
	m := newTestModel(testSnapshot(), 120, 40)
	sinkFrame = m.View().Content
	b.ReportAllocs()
	for b.Loop() {
		sinkFrame = m.View().Content
	}
}

// BenchmarkRefresh measures the bookkeeping a tick costs on top of the frame:
// read the snapshot and push one history sample per series.
func BenchmarkRefresh(b *testing.B) {
	src := &fakeSource{snap: testSnapshot(), interval: 1e9}
	m := newTestModel(src.snap, 120, 40)
	b.ReportAllocs()
	for b.Loop() {
		src.snap.Time = src.snap.Time.Add(1e9)
		m.Refresh()
	}
}
