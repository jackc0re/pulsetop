package widgets

import (
	"image/color"
	"math"
	"strings"
)

// Braille cells hold two samples side by side and four dots on top of each
// other, so a graph of width w and height h shows the last 2*w samples with h*4
// dots of vertical resolution.
//
// The tables hold the dot mask of a cell filled with its first k dots, indexed
// by k and by the sample column inside the cell (left, right). Braille bit 0 is
// the top-left dot, bit 6 the bottom-left, bit 3 the top-right and bit 7 the
// bottom-right one, so a cell filled from the bottom uses the bits in a
// different order than one filled from the top.
var (
	dotsFromBottom = [2][5]byte{
		{0x00, 0x40, 0x44, 0x46, 0x47}, // left column, bottom up
		{0x00, 0x80, 0xA0, 0xB0, 0xB8}, // right column, bottom up
	}
	dotsFromTop = [2][5]byte{
		{0x00, 0x01, 0x03, 0x07, 0x47}, // left column, top down
		{0x00, 0x08, 0x18, 0x38, 0xB8}, // right column, top down
	}
)

// Graph renders a braille area graph of values that grows upwards from the
// bottom of the widget: it shows the last 2*width values, newest on the right,
// padded with zeros on the left, and returns height lines of exactly width
// cells joined with "\n".
//
// Every cell is 2 samples wide and 4 dots tall, so h rows give 4*h levels of
// vertical resolution. Values are scaled to 0..max; max <= 0 (or NaN/Inf) takes
// the largest finite value in values instead, at least 1. A value > 0 always
// shows at least one dot; a value above max (including +Inf and MaxFloat64) is
// clamped to a full column, and NaN or a negative value draws nothing. Rows are
// colored by height along grad: the bottom row gets the first stop, the top row
// the last one (a one-row graph uses the start color). An empty or nil grad
// draws the graph without color, and empty cells are U+2800 with no color.
func Graph(values []float64, width, height int, maxValue float64, grad []color.Color) string {
	return graph(values, width, height, maxValue, grad, GraphStyle{})
}

// GraphStyle holds the optional parts of an area graph.
type GraphStyle struct {
	// Inverted grows the graph downwards from the top, as GraphInverted does.
	Inverted bool
	// Guides are levels, as fractions of the full scale (0..1], at which a
	// dotted reference line is drawn behind the graph: one dot every other
	// cell, only where the graph does not cover that row.
	Guides []float64
	// GuideColor colors the guide dots; nil draws them without color.
	GuideColor color.Color
}

// AreaGraph is Graph with the options of style.
func AreaGraph(values []float64, width, height int, maxValue float64, grad []color.Color, style GraphStyle) string {
	return graph(values, width, height, maxValue, grad, style)
}

// GraphInverted is Graph growing downwards from the top instead, for a second
// series stacked under the first (download above, upload below in btop style).
// The gradient follows the fill direction, so the top row gets the first stop.
func GraphInverted(values []float64, width, height int, maxValue float64, grad []color.Color) string {
	return graph(values, width, height, maxValue, grad, GraphStyle{Inverted: true})
}

func graph(values []float64, width, height int, maxValue float64, grad []color.Color, style GraphStyle) string {
	inverted := style.Inverted
	if width <= 0 || height <= 0 {
		return ""
	}
	limit := scaleMax(values, maxValue)
	totalDots := height * 4

	// heights[i] is the number of dots the i-th dot column is filled, counting
	// from the edge the graph grows from. Column 0 is the oldest of the
	// 2*width samples on screen.
	samples := 2 * width
	heights := make([]int, samples)
	start := len(values) - samples
	for i := range heights {
		idx := start + i
		if idx < 0 {
			continue // fewer values than cells: pad on the left
		}
		v := values[idx]
		if math.IsNaN(v) || v <= 0 {
			continue // NaN and non-positive samples leave the column empty
		}
		// Clamp in float space first: v/limit can overflow for a huge sample
		// (math.MaxFloat64, +Inf), and converting that to int is undefined.
		f := v / limit * float64(totalDots)
		if f > float64(totalDots) {
			f = float64(totalDots)
		}
		heights[i] = min(max(int(math.Round(f)), 1), totalDots)
	}

	// One color per row. r counts rows from the top.
	pal := paletteOf(grad)
	colored := pal.hasColor()
	rowColor := make([]rgb, height)
	for r := range rowColor {
		t := 0.0
		if height > 1 {
			t = float64(r) / float64(height-1)
			if !inverted {
				t = 1 - t
			}
		}
		rowColor[r], _ = pal.atRGB(t) // zero when there is no color
	}

	bits := &dotsFromBottom
	if inverted {
		bits = &dotsFromTop
	}

	// guideBits[r] is the dot a guide puts in the left column of a cell on
	// row r (counted from the top), zero when no guide crosses that row.
	var guideBits []byte
	for _, g := range style.Guides {
		if math.IsNaN(g) || g <= 0 {
			continue
		}
		level := min(max(int(math.Round(min(g, 1)*float64(totalDots))), 1), totalDots)
		cellRow, k := (level-1)/4, (level-1)%4
		r := cellRow
		if !inverted {
			r = height - 1 - cellRow
		}
		if guideBits == nil {
			guideBits = make([]byte, height)
		}
		guideBits[r] = bits[0][k+1] ^ bits[0][k]
	}
	var guideColor rgb
	guideColored := style.GuideColor != nil
	if guideColored {
		guideColor = rgbOf(style.GuideColor)
	}
	var sb strings.Builder
	sb.Grow((width*3 + 12) * height)
	// Braille glyphs are three UTF-8 bytes: E2 A0 80 for U+2800 plus the dot
	// mask in the low six bits of the last two bytes. Writing them directly is
	// several times cheaper than WriteRune per cell.
	row := make([]byte, width*3)
	st := sgr{sb: &sb}
	for r := 0; r < height; r++ {
		if r > 0 {
			sb.WriteByte('\n')
		}
		// Offset in dots of this row from the edge the graph grows from.
		cellRow := r
		if !inverted {
			cellRow = height - 1 - r
		}
		off := cellRow * 4
		if guideBits != nil && guideBits[r] != 0 {
			writeGuidedRow(&st, heights, bits, off, width, guideBits[r], colored, rowColor[r], guideColored, guideColor)
			continue
		}
		blank := true
		for c := 0; c < width; c++ {
			d0 := min(max(heights[2*c]-off, 0), 4)
			d1 := min(max(heights[2*c+1]-off, 0), 4)
			m := bits[0][d0] | bits[1][d1]
			if m != 0 {
				blank = false
			}
			row[3*c] = 0xE2
			row[3*c+1] = 0xA0 | m>>6
			row[3*c+2] = 0x80 | m&0x3F
		}
		if !blank && colored {
			st.setRGB(rowColor[r])
		}
		sb.Write(row)
		if !blank {
			st.reset()
		}
	}
	return sb.String()
}

// writeGuidedRow writes one row of a graph that a guide crosses, cell by cell:
// graph cells in the row color, empty cells on every other column carry the
// guide dot in the guide color.
func writeGuidedRow(st *sgr, heights []int, bits *[2][5]byte, off, width int, guide byte, colored bool, rowColor rgb, guideColored bool, guideColor rgb) {
	var cell [3]byte
	for c := 0; c < width; c++ {
		d0 := min(max(heights[2*c]-off, 0), 4)
		d1 := min(max(heights[2*c+1]-off, 0), 4)
		m := bits[0][d0] | bits[1][d1]
		switch {
		case m != 0:
			if colored {
				st.setRGB(rowColor)
			} else {
				st.reset()
			}
		case c%2 == 0:
			m = guide
			if guideColored {
				st.setRGB(guideColor)
			} else {
				st.reset()
			}
		}
		cell[0], cell[1], cell[2] = 0xE2, 0xA0|m>>6, 0x80|m&0x3F
		st.sb.Write(cell[:])
	}
	st.reset()
}

// scaleMax resolves the value a full column represents. An explicit positive
// maxValue wins; NaN, Inf and non-positive values fall back to the largest value
// in the data, and finally to 1 so an all-zero series is not divided by zero.
func scaleMax(values []float64, maxValue float64) float64 {
	if maxValue > 0 && !math.IsInf(maxValue, 0) {
		return maxValue
	}
	top := 0.0
	for _, v := range values {
		// NaN and infinities do not scale the graph: NaN samples draw nothing
		// and an infinite sample saturates its column instead of flattening
		// every other one.
		if v > top && !math.IsInf(v, 0) {
			top = v
		}
	}
	if top < 1 {
		return 1 // documented minimum auto-scale
	}
	return top
}
