package ui

import "testing"

// sinkFrame keeps the rendered frames alive, so the compiler cannot drop them.
var sinkFrame string

// BenchmarkFrame measures a full 120x40 frame: the cost the refresh loop pays
// once per interval.
func BenchmarkFrame(b *testing.B) {
	m := newTestModel(testSnapshot(), 120, 40)
	b.ReportAllocs()
	for b.Loop() {
		sinkFrame = m.View().Content
	}
}

// BenchmarkFrameLarge is the same at 200x60, where the graphs are widest.
func BenchmarkFrameLarge(b *testing.B) {
	m := newTestModel(testSnapshot(), 200, 60)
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
