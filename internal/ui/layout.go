package ui

import (
	"math"
	"slices"
)

// Panel identifies one dashboard panel.
type Panel uint8

const (
	PanelCPU Panel = iota
	PanelGPU
	PanelMem
	PanelNet
	PanelDisks
	panelCount
)

// Title is the lower-case name a panel shows in its frame, e.g. "cpu".
func (p Panel) Title() string {
	switch p {
	case PanelCPU:
		return "cpu"
	case PanelGPU:
		return "gpu"
	case PanelMem:
		return "mem"
	case PanelNet:
		return "net"
	case PanelDisks:
		return "disks"
	}
	return ""
}

// Key is the key that toggles the panel, "1".."5".
func (p Panel) Key() string {
	if p >= panelCount {
		return ""
	}
	return string(rune('1' + p))
}

// Panels is a set of panels.
type Panels uint8

// AllPanels is the set of every panel.
func AllPanels() Panels { return Panels(1)<<panelCount - 1 }

func panelBit(p Panel) Panels { return Panels(1) << p }

// Has reports whether p is in the set.
func (s Panels) Has(p Panel) bool { return s&panelBit(p) != 0 }

// Toggle adds p to the set or removes it.
func (s *Panels) Toggle(p Panel) { *s ^= panelBit(p) }

// Rect is a rectangle of terminal cells.
type Rect struct{ X, Y, W, H int }

// Inner is the area inside the frame of a box drawn at r.
func (r Rect) Inner() Rect { return Rect{r.X + 1, r.Y + 1, r.W - 2, r.H - 2} }

// Empty reports whether the rectangle has no cells.
func (r Rect) Empty() bool { return r.W <= 0 || r.H <= 0 }

// Layout is where the visible panels go in a width x height terminal.
//
// The bottom row is reserved for the footer, so panels never cover it, never
// cover each other and never leave the terminal. Panels of a hidden panel's
// group share its space, and a panel that would be too small to read is left
// out instead of being drawn as a sliver.
type Layout struct {
	Width, Height int
	Panels        map[Panel]Rect
	// TooSmall is set when the terminal is below MinWidth x MinHeight; Panels
	// is empty then.
	TooSmall bool
}

// Panel returns the rectangle of p.
func (l Layout) Panel(p Panel) (Rect, bool) {
	r, ok := l.Panels[p]
	return r, ok
}

const (
	// MinWidth and MinHeight are the smallest terminal the dashboard draws in.
	MinWidth  = 40
	MinHeight = 12

	// footerRows is the row band at the bottom holding the key hints.
	footerRows = 1

	// wideWidth is where the dashboard switches to the two-column btop layout
	// and mediumWidth where it stacks into three bands.
	wideWidth   = 120
	mediumWidth = 80

	// minPanelW and minPanelH are the smallest useful panel: a frame plus a
	// couple of readable cells. Smaller panels are left out and their space
	// goes to their siblings.
	minPanelW = 16
	// minPanelH keeps a frame plus at least one content line; panels below that
	// are hidden rather than drawn as a blank sliver.
	minPanelH = 3

	// maxLayoutPasses bounds the "drop panels that ended up too small" loop.
	maxLayoutPasses = 4
)

// layout places the visible panels of a width x height terminal. It is a pure
// function of its arguments, so tests can check every size and panel set.
func layout(width, height int, visible Panels) Layout {
	l := Layout{Width: width, Height: height, Panels: map[Panel]Rect{}}
	if width < MinWidth || height < MinHeight {
		l.TooSmall = true
		return l
	}
	body := Rect{X: 0, Y: 0, W: width, H: height - footerRows}
	tree := layoutTree(width)

	// Panels that end up too small to read are dropped, so their siblings grow.
	// When nothing survives, the terminal is simply too cramped: take whatever
	// the tree gives instead of showing an empty screen.
	cur := visible & AllPanels()
	for pass := 0; pass < maxLayoutPasses; pass++ {
		rects := map[Panel]Rect{}
		place(tree, body, cur, rects)
		if len(rects) == 0 {
			break
		}
		next := cur
		for p, r := range rects {
			if r.W < minPanelW || r.H < minPanelH {
				next &^= panelBit(p)
			}
		}
		if next == cur {
			l.Panels = rects
			return l
		}
		cur = next
	}
	place(tree, body, visible&AllPanels(), l.Panels)
	return l
}

// split is a node of the layout tree: a panel (leaf) or a group of panels laid
// out in a row or a column. weight is the share of the parent's space the node
// asks for.
type split struct {
	panel    Panel
	leaf     bool
	vertical bool // children stacked vertically (shares out height)
	weight   float64
	children []split
}

func leafOf(p Panel, weight float64) split {
	return split{panel: p, leaf: true, weight: weight}
}

func group(vertical bool, weight float64, children ...split) split {
	return split{vertical: vertical, weight: weight, children: children}
}

// layoutTree describes the dashboard arrangement for a terminal width. The
// widths are the btop-like arrangements PLAN.md suggests.
func layoutTree(width int) split {
	switch {
	case width >= wideWidth:
		// cpu over mem|disks on the left, gpu over net on the right.
		left := group(true, 55,
			leafOf(PanelCPU, 55),
			group(false, 45, leafOf(PanelMem, 1), leafOf(PanelDisks, 1)),
		)
		right := group(true, 45,
			leafOf(PanelGPU, 55),
			leafOf(PanelNet, 45),
		)
		return group(false, 1, left, right)
	case width >= mediumWidth:
		return group(true, 1,
			leafOf(PanelCPU, 40),
			group(false, 30, leafOf(PanelGPU, 1), leafOf(PanelMem, 1)),
			group(false, 30, leafOf(PanelNet, 1), leafOf(PanelDisks, 1)),
		)
	default:
		return group(true, 1,
			leafOf(PanelCPU, 4),
			leafOf(PanelGPU, 3),
			leafOf(PanelMem, 2),
			leafOf(PanelNet, 3),
			leafOf(PanelDisks, 2),
		)
	}
}

// place fills out with the rectangles of the visible leaves of n inside r.
func place(n split, r Rect, visible Panels, out map[Panel]Rect) {
	if r.Empty() {
		return
	}
	if n.leaf {
		if visible.Has(n.panel) {
			out[n.panel] = r
		}
		return
	}
	kids := make([]split, 0, len(n.children))
	for _, c := range n.children {
		if subtreeVisible(c, visible) {
			kids = append(kids, c)
		}
	}
	if len(kids) == 0 {
		return
	}
	weights := make([]float64, len(kids))
	for i, k := range kids {
		weights[i] = k.weight
	}
	total := r.H
	if !n.vertical {
		total = r.W
	}
	sizes := distribute(total, weights)
	off := 0
	for i, k := range kids {
		child := r
		if n.vertical {
			child.Y += off
			child.H = sizes[i]
		} else {
			child.X += off
			child.W = sizes[i]
		}
		place(k, child, visible, out)
		off += sizes[i]
	}
}

// subtreeVisible reports whether n holds a visible panel.
func subtreeVisible(n split, visible Panels) bool {
	if n.leaf {
		return visible.Has(n.panel)
	}
	for _, c := range n.children {
		if subtreeVisible(c, visible) {
			return true
		}
	}
	return false
}

// distribute splits total cells among weights proportionally, without gaps or
// overlaps: the returned sizes add up to exactly total. A non-positive weight
// counts as zero; when every weight is zero the cells are shared equally.
func distribute(total int, weights []float64) []int {
	out := make([]int, len(weights))
	if len(weights) == 0 || total <= 0 {
		return out
	}
	sum := 0.0
	for _, w := range weights {
		if w > 0 {
			sum += w
		}
	}
	if sum <= 0 {
		for i := range weights {
			weights[i] = 1
		}
		sum = float64(len(weights))
	}
	// Floor every band, then hand the leftover cells to the largest remainders
	// (ties go to the earlier band). This never leaves a gap or an overlap, and
	// it gives every band a cell as long as total >= len(weights).
	type leftover struct {
		index int
		frac  float64
	}
	rems := make([]leftover, len(weights))
	given := 0
	for i, w := range weights {
		share := 0.0
		if w > 0 {
			share = w / sum * float64(total)
		}
		base := int(math.Floor(share))
		out[i] = base
		given += base
		rems[i] = leftover{index: i, frac: share - float64(base)}
	}
	slices.SortStableFunc(rems, func(a, b leftover) int {
		switch {
		case a.frac > b.frac:
			return -1
		case a.frac < b.frac:
			return 1
		}
		return a.index - b.index
	})
	for k := 0; given < total; k = (k + 1) % len(rems) {
		out[rems[k].index]++
		given++
	}
	return out
}
