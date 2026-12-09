package ui

import (
	"fmt"
	"image/color"
	"math"
	"strings"

	"github.com/jackc0re/pulsetop/internal/ui/widgets"
)

const (
	gaugeRows     = widgets.DigitRows + 2
	gaugeGap      = 3
	gaugeMinWidth = 18
)

// gauge holds the text, value, and color scale for one cockpit readout.
type gauge struct {
	label, note, shortNote string
	value, unit            string
	pct                    float64
	accent                 color.Color
	grad                   []color.Color
}

func percentGauge(label string, pct float64, accent color.Color, grad []color.Color) gauge {
	return gauge{label: label, value: strings.TrimSuffix(percent(pct), "%"), unit: " %", pct: pct, accent: accent, grad: grad}
}

func (m *Model) tempGauge(celsius float64, note string) gauge {
	if math.IsNaN(celsius) || math.IsInf(celsius, 0) {
		return gauge{label: "temp", note: "n/a", value: "--°", accent: m.th.Dim}
	}
	fraction := tempFraction(celsius)
	return gauge{
		label: "temp", note: note, value: fmt.Sprintf("%.0f°", celsius),
		pct: min(max(fraction*100, 0), 100), accent: widgets.HeatColor(m.th, fraction), grad: m.th.Temp,
	}
}

func capacityGauge(label string, used, total uint64, pct float64, grad []color.Color) gauge {
	accent := widgets.Gradient(grad, 1)
	if total < gib {
		return percentGauge(label, pct, accent, grad)
	}
	return gauge{label: label, value: gbNumber(used), unit: " / " + gbText(total), pct: pct, accent: accent, grad: grad}
}

// gaugeLines renders a full readout or a compact line when height is scarce.
func (m *Model) gaugeLines(g gauge, w, rows int) []string {
	unit := g.unit
	if rows < gaugeRows {
		if unit == " %" {
			unit = "%"
		}
		prefix := g.label + " "
		if width(prefix+g.value+unit) > w {
			unit = ""
		}
		line := colored(m.th.Dim, prefix) + colored(g.accent, g.value+unit)
		// Keep the note (e.g. the GPU hot spot) when it fits: the compact form
		// must not hide a reading the stat row no longer shows.
		for _, note := range []string{g.note, g.shortNote} {
			if note != "" && width(line)+1+width(note) <= w {
				line += " " + colored(m.th.Dim, note)
				break
			}
		}
		return []string{fit(line, w)}
	}
	if widgets.DigitsWidth(g.value)+width(unit) > w {
		unit = ""
	}
	note := g.note
	if room := w - width(g.label) - 1; width(note) > room {
		note = g.shortNote
		if width(note) > room {
			note = ""
		}
	}
	lines := []string{splitLine(colored(m.th.Dim, g.label), colored(m.th.Dim, note), w)}
	number := strings.Split(widgets.Digits(g.value, g.accent), "\n")
	number[widgets.DigitRows-1] += colored(g.accent, unit)
	for _, row := range number {
		lines = append(lines, fit(row, w))
	}
	th := m.th
	if g.grad == nil {
		th.Muted = th.Dim
	}
	return append(lines, widgets.LineMeter(w, g.pct, g.grad, th))
}

// gridWidths divides the available space, giving the last column the
// rounding remainder.
func gridWidths(w, cols, gap int) []int {
	cw := (w - (cols-1)*gap) / cols
	widths := make([]int, cols)
	for i := range widths {
		widths[i] = cw
	}
	widths[cols-1] = w - (cw+gap)*(cols-1)
	return widths
}

// gaugeRow leaves unused columns blank unless the last one has details to
// display at full height. An empty block asks the caller for a narrower grid.
func (m *Model) gaugeRow(widths []int, lastColumn func(int) []string, gauges ...gauge) block {
	if widths[0] < gaugeMinWidth {
		return block{}
	}
	// A gauge whose value and unit do not fit asks for a narrower grid rather
	// than lose the unit: "3.0" without "/ 8.0 GB" says less than the old line.
	for i, g := range gauges {
		if widgets.DigitsWidth(g.value)+width(g.unit) > widths[i] {
			return block{}
		}
	}
	return block{min: 1, want: gaugeRows, prio: 0, grow: growHero, render: func(rows int) []string {
		if rows < gaugeRows {
			rows = 1
		}
		cols := len(widths)
		columns := make([][]string, cols)
		for i, cw := range widths {
			switch {
			case i < len(gauges):
				columns[i] = m.gaugeLines(gauges[i], cw, rows)
			case i == cols-1 && rows == gaugeRows && lastColumn != nil:
				columns[i] = lastColumn(cw)
			default:
				columns[i] = blankLines(cw, rows)
			}
		}
		lines := make([]string, rows)
		for i := range lines {
			parts := make([]string, cols)
			for j, column := range columns {
				parts[j] = column[i]
			}
			lines[i] = strings.Join(parts, strings.Repeat(" ", gaugeGap))
		}
		return lines
	}}
}
