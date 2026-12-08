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
// least one cell. An empty grad falls back to th.Text, and nil colors (an empty
// gradient in a zero Theme) draw without any color at all.
func Meter(width int, pct float64, grad []color.Color, th Theme) string {
	return meter(width, pct, grad, th, cellGlyph, cellGlyph)
}

// BlockMeter is Meter with distinct glyphs for filled and empty cells.
func BlockMeter(width int, pct float64, grad []color.Color, th Theme) string {
	return meter(width, pct, grad, th, "█", "░")
}

func meter(width int, pct float64, grad []color.Color, th Theme, full, empty string) string {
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

	var sb strings.Builder
	sb.Grow(width*20 + 8)
	st := sgr{sb: &sb}
	colored := pal.hasColor()
	for i := 0; i < filled; i++ {
		if colored {
			// Sample at the cell center so the gradient spans the bar symmetrically.
			c, _ := pal.atRGB((float64(i) + 0.5) / float64(width))
			st.setRGB(c)
		}
		sb.WriteString(full)
	}
	st.set(th.Muted)
	for i := filled; i < width; i++ {
		sb.WriteString(empty)
	}
	st.reset()
	return sb.String()
}

// LineMeter is Meter drawn as a thin line: filled cells "━" along grad, empty
// cells "━" in th.Muted.
func LineMeter(width int, pct float64, grad []color.Color, th Theme) string {
	return meter(width, pct, grad, th, "━", "━")
}
