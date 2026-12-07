package widgets

import (
	"image/color"
	"math"
	"strings"
)

var sparkLevels = [...]rune{'▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

// Sparkline renders the last width samples in a single row, newest on the
// right. Gaps and NaNs draw as spaces. Samples clamp to the eight block levels
// and each level takes its own gradient color. A nonpositive or nonfinite
// maxValue lets the visible samples set the scale.
func Sparkline(values []float64, width int, maxValue float64, grad []color.Color) string {
	if width <= 0 {
		return ""
	}
	values = values[max(0, len(values)-width):]
	limit := scaleMax(values, maxValue)
	lastLevel := len(sparkLevels) - 1
	pal := paletteOf(grad)
	var colors [len(sparkLevels)]rgb
	if pal.hasColor() {
		for i := range colors {
			colors[i], _ = pal.atRGB(float64(i) / float64(lastLevel))
		}
	}

	var sb strings.Builder
	sb.Grow(width * 3)
	sb.WriteString(strings.Repeat(" ", width-len(values)))
	st := sgr{sb: &sb}
	for _, v := range values {
		if math.IsNaN(v) {
			st.reset()
			sb.WriteByte(' ')
			continue
		}
		fraction := min(max(v/limit, 0), 1)
		level := int(math.Round(fraction * float64(lastLevel)))
		if pal.hasColor() {
			st.setRGB(colors[level])
		}
		sb.WriteRune(sparkLevels[level])
	}
	st.reset()
	return sb.String()
}
