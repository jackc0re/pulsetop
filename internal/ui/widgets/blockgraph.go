package widgets

import (
	"image/color"
	"math"
	"strings"
)

// BlockGraph renders the last width samples as solid columns height rows tall,
// newest on the right, one sample per cell. Each row resolves eight levels
// with the lower block characters, so a column reads like a bar chart rather
// than a dot pattern. A row is colored by its height along grad (bottom to
// top). Gaps and NaNs draw as empty columns. A nonpositive or nonfinite
// maxValue lets the visible samples set the scale. The result has height rows
// joined by newlines, each exactly width cells wide.
func BlockGraph(values []float64, width, height int, maxValue float64, grad []color.Color) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	values = values[max(0, len(values)-width):]
	pad := width - len(values)
	limit := scaleMax(values, maxValue)
	levels := make([]int, len(values)) // eighths of a row, 0..8*height
	for i, v := range values {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			levels[i] = -1
			continue
		}
		fraction := min(max(v/limit, 0), 1)
		levels[i] = int(math.Round(fraction * float64(8*height)))
		if levels[i] == 0 && v > 0 {
			levels[i] = 1 // a nonzero sample always shows
		}
	}
	pal := paletteOf(grad)
	var sb strings.Builder
	sb.Grow(height * (width*3 + 24))
	st := sgr{sb: &sb}
	for row := range height {
		if row > 0 {
			sb.WriteByte('\n')
		}
		base := 8 * (height - 1 - row) // eighths below this row
		if pal.hasColor() {
			c, _ := pal.atRGB((float64(height-1-row) + 0.5) / float64(height))
			st.setRGB(c)
		}
		sb.WriteString(strings.Repeat(" ", pad))
		for _, l := range levels {
			switch fill := l - base; {
			case l < 0 || fill <= 0:
				sb.WriteByte(' ')
			case fill >= 8:
				sb.WriteRune('█')
			default:
				sb.WriteRune(sparkLevels[fill-1])
			}
		}
		st.reset()
	}
	return sb.String()
}
