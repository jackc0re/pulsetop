package ui

import "testing"

// testSizes are the terminal sizes the layout and the view are checked at: the
// minimum supported size, the three layout breakpoints and two big screens.
var testSizes = [][2]int{{40, 12}, {80, 24}, {100, 30}, {120, 40}, {200, 60}, {300, 80}}

func TestLayoutStaysInsideAndNeverOverlaps(t *testing.T) {
	for _, size := range testSizes {
		w, h := size[0], size[1]
		for set := Panels(0); set <= AllPanels(); set++ {
			l := layout(w, h, set)
			if l.TooSmall {
				t.Fatalf("%dx%d %v: layout reports too small", w, h, set)
			}
			for p, r := range l.Panels {
				checkInside(t, w, h, set, p, r)
			}
			checkGaps(t, w, h, set, l)
		}
	}
}

func checkInside(t *testing.T, w, h int, set Panels, p Panel, r Rect) {
	t.Helper()
	if r.W <= 0 || r.H <= 0 {
		t.Errorf("%dx%d %v: panel %v has empty rect %+v", w, h, set, p, r)
		return
	}
	if r.X < 0 || r.Y < 0 || r.X+r.W > w || r.Y+r.H > h-footerRows {
		t.Errorf("%dx%d %v: panel %v at %+v leaves the window", w, h, set, p, r)
	}
}

// checkGaps asserts that no two panels share a cell.
func checkGaps(t *testing.T, w, h int, set Panels, l Layout) {
	t.Helper()
	for pa, a := range l.Panels {
		for pb, b := range l.Panels {
			if pa >= pb {
				continue
			}
			if a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H {
				t.Errorf("%dx%d %v: %v %+v overlaps %v %+v", w, h, set, pa, a, pb, b)
			}
		}
	}
}

func TestLayoutTooSmall(t *testing.T) {
	for _, size := range [][2]int{{0, 0}, {39, 12}, {40, 11}, {20, 10}} {
		l := layout(size[0], size[1], AllPanels())
		if !l.TooSmall {
			t.Errorf("%dx%d: not reported as too small", size[0], size[1])
		}
		if len(l.Panels) != 0 {
			t.Errorf("%dx%d: %d panels placed", size[0], size[1], len(l.Panels))
		}
	}
}

// TestLayoutHidesEmptySet makes sure an empty panel set still yields a valid
// (panel-free) layout instead of panicking.
func TestLayoutEmptySet(t *testing.T) {
	for _, size := range testSizes {
		l := layout(size[0], size[1], 0)
		if len(l.Panels) != 0 {
			t.Errorf("%dx%d: %d panels placed for an empty set", size[0], size[1], len(l.Panels))
		}
	}
}

// TestLayoutHiddenPanelGivesSpace checks that hiding a panel grows its
// neighbours instead of leaving a hole.
func TestLayoutHiddenPanelGivesSpace(t *testing.T) {
	const w, h = 120, 40
	full := layout(w, h, AllPanels())
	cases := []struct{ hide, grow Panel }{
		{PanelCPU, PanelMem},
		{PanelGPU, PanelNet},
		{PanelMem, PanelDisks},
		{PanelNet, PanelGPU},
		{PanelDisks, PanelMem},
	}
	for _, c := range cases {
		hidden := layout(w, h, AllPanels()&^panelBit(c.hide))
		if _, ok := hidden.Panels[c.hide]; ok {
			t.Errorf("hidden %v still placed", c.hide)
		}
		// The window body stays completely covered: no panel leaves a hole.
		if got, want := area(hidden.Panels), bodyArea(w, h); got != want {
			t.Errorf("hiding %v: covered %d cells, want the whole body %d", c.hide, got, want)
		}
		before := full.Panels[c.grow]
		after := hidden.Panels[c.grow]
		if after.W*after.H <= before.W*before.H {
			t.Errorf("hiding %v: %v kept %+v, want it to grow from %+v", c.hide, c.grow, after, before)
		}
	}
}

func area(rects map[Panel]Rect) int {
	total := 0
	for _, r := range rects {
		total += r.W * r.H
	}
	return total
}

func bodyArea(w, h int) int { return w * (h - footerRows) }

// TestLayoutBreakpoints pins the three arrangements: two columns from 120 cells
// up, three bands from 80, and a single stack below.
func TestLayoutBreakpoints(t *testing.T) {
	wide := layout(120, 40, AllPanels())
	cpu, _ := wide.Panel(PanelCPU)
	gpu, _ := wide.Panel(PanelGPU)
	if cpu.X >= gpu.X {
		t.Errorf("wide: cpu does not sit left of gpu (%+v, %+v)", cpu, gpu)
	}
	if mem, ok := wide.Panel(PanelMem); !ok || mem.Y <= cpu.Y {
		t.Errorf("wide: mem is not under cpu (%+v)", mem)
	}
	if net, ok := wide.Panel(PanelNet); !ok || net.Y <= gpu.Y {
		t.Errorf("wide: net is not under gpu (%+v)", net)
	}

	medium := layout(100, 30, AllPanels())
	if cpu, gpu := mustRect(t, medium, PanelCPU), mustRect(t, medium, PanelGPU); cpu.W != medium.Width || gpu.W >= cpu.W {
		t.Errorf("medium: want a full-width cpu and half-width gpu, got %+v and %+v", cpu, gpu)
	}

	narrow := layout(40, 12, AllPanels())
	for _, p := range []Panel{PanelCPU, PanelGPU, PanelMem, PanelNet, PanelDisks} {
		if r, ok := narrow.Panel(p); ok && r.W != narrow.Width {
			t.Errorf("narrow: %v is %d cells wide, want the full %d", p, r.W, narrow.Width)
		}
	}
}

func mustRect(t *testing.T, l Layout, p Panel) Rect {
	t.Helper()
	r, ok := l.Panel(p)
	if !ok {
		t.Fatalf("%v not placed in %dx%d", p, l.Width, l.Height)
	}
	return r
}

func TestDistribute(t *testing.T) {
	cases := []struct {
		total   int
		weights []float64
		want    []int
	}{
		{10, []float64{1, 1}, []int{5, 5}},
		{11, []float64{1, 1}, []int{6, 5}},
		{39, []float64{55, 45}, []int{21, 18}},
		{5, []float64{4, 3, 2, 3, 2}, []int{1, 1, 1, 1, 1}},
		{0, []float64{1, 2}, []int{0, 0}},
		{7, []float64{0, 0}, []int{4, 3}},
		{7, []float64{-3, 1}, []int{0, 7}},
	}
	for _, c := range cases {
		got := distribute(c.total, append([]float64(nil), c.weights...))
		sum := 0
		for i, n := range got {
			if n < 0 {
				t.Fatalf("%d/%v: negative band %v", c.total, c.weights, got)
			}
			sum += n
			if n != c.want[i] {
				t.Fatalf("%d/%v: got %v, want %v", c.total, c.weights, got, c.want)
			}
		}
		if sum != c.total {
			t.Errorf("%d/%v: bands add up to %d", c.total, c.weights, sum)
		}
	}
}
