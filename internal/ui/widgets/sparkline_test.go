package widgets

import (
	"image/color"
	"math"
	"strings"
	"testing"
)

func TestSparklineLevels(t *testing.T) {
	nan := math.NaN()
	for _, tc := range []struct {
		name   string
		values []float64
		width  int
		limit  float64
		want   string
	}{
		{"all levels", []float64{0, 1, 2, 3, 4, 5, 6, 7}, 8, 7, "▁▂▃▄▅▆▇█"},
		{"left padding and NaN", []float64{nan, 0, 2}, 5, 7, "   ▁▃"},
		{"auto scale visible samples", []float64{1000, 0, 10, 20}, 3, 0, "▁▅█"},
		{"clamp", []float64{math.Inf(-1), -5, 200, math.Inf(1)}, 4, 100, "▁▁██"},
		{"zero width", []float64{100}, 0, 100, ""},
		{"no samples", nil, 3, 0, "   "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Sparkline(tc.values, tc.width, tc.limit, nil); got != tc.want {
				t.Errorf("Sparkline() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSparklineColorsByLevelAndCoalescesRuns(t *testing.T) {
	grad := []color.Color{
		color.RGBA{R: 32, G: 48, B: 64, A: 255},
		color.RGBA{R: 240, G: 160, B: 80, A: 255},
	}
	mid := Gradient(grad, 3.0/7)
	got := Sparkline([]float64{0, 0.1, 3, 3.1, math.NaN(), 3, 7, 9}, 9, 7, grad)
	want := strings.Join([]string{
		" ", fgOf(grad[0]), "▁▁", fgOf(mid), "▄▄", resetFG, " ",
		fgOf(mid), "▄", fgOf(grad[1]), "██", resetFG,
	}, "")
	if got != want {
		t.Errorf("Sparkline() = %q, want %q", got, want)
	}
	checkWidth(t, "colored sparkline", got, 9, 1)
}
