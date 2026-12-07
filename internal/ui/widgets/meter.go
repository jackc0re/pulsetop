package widgets

import (
	"image/color"
	"math"
	"strings"
)

// cellGlyph is the full block a meter is drawn with.
const cellGlyph = "■"

// Meter renders a width-cell bar filled to pct percent.
//
// Filled cells are "■" colored by their position along grad (btop style: the
// gradient spans the whole bar, not just the filled part, so the color of a
// cell tells how far along the bar it is). Empty cells are "■" in th.Muted.
// pct is clamped to 0..100 and NaN counts as 0; a nonzero pct always fills at
// least one cell. An empty grad draws the filled cells in th.Text.
func Meter(width int, pct float64, grad []color.Color, th Theme) string {
	if width <= 0 {
		return ""
	}
	if math.IsNaN(pct) || pct <= 0 {
		pct = 0
	} else if pct > 100 {
		pct = 100
	}
	filled := int(math.Round(pct * float64(width) / 100))
	if filled == 0 && pct > 0 {
		filled = 1
	}
	if filled > width {
		filled = width
	}

	if len(grad) == 0 {
		grad = []color.Color{th.Text}
	}
	pal := paletteOf(grad)
	// Precompute one color per cell: the gradient is sampled at cell centers so
	// a bar is symmetric and never shows the start color twice per stop.
	colors := make([]rgb, filled)
	for i := range colors {
		colors[i] = pal.atRGB((float64(i) + 0.5) / float64(width))
	}

	var sb strings.Builder
	sb.Grow(width*20 + 8)
	st := sgr{sb: &sb}
	for i := 0; i < filled; i++ {
		st.setRGB(colors[i])
		sb.WriteString(cellGlyph)
	}
	st.set(th.Muted)
	for i := filled; i < width; i++ {
		sb.WriteString(cellGlyph)
	}
	st.reset()
	return sb.String()
}
