package widgets

import "testing"

// sink keeps the benchmark results alive, so the compiler cannot drop them.
var sink string

func BenchmarkGraph(b *testing.B) {
	th := DefaultTheme()
	values := ramp(240, 100)
	b.ReportAllocs()
	for b.Loop() {
		sink = Graph(values, 60, 8, 100, th.CPU)
	}
}

func BenchmarkGraphInverted(b *testing.B) {
	th := DefaultTheme()
	values := ramp(240, 100)
	b.ReportAllocs()
	for b.Loop() {
		sink = GraphInverted(values, 60, 8, 100, th.NetUp)
	}
}

func BenchmarkMeter(b *testing.B) {
	th := DefaultTheme()
	b.ReportAllocs()
	for b.Loop() {
		sink = Meter(40, 63.5, th.CPU, th)
	}
}

func BenchmarkBox(b *testing.B) {
	th := DefaultTheme()
	content := "used  12.3G / 31.9G\nfree   19.6G\n\ncpu  42%  58 °C\ngpu  17%  41 °C"
	b.ReportAllocs()
	for b.Loop() {
		sink = Box("mem", content, 32, 8, th)
	}
}
