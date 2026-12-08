package ui

import (
	"image/color"
	"strings"

	"github.com/jackc0re/pulsetop/internal/ui/widgets"
)

// tempsLow and tempsHigh bound the CPU/GPU temperature gradient: comfortable
// idle up to throttling.
const (
	tempsLow  = 30.0
	tempsHigh = 95.0
)

// diskRows renders the existing volume meters with details adapted to width.
func (m *Model) diskRows(w, h int) (lines []string) {
	disks := m.snap.Disks
	if len(disks) == 0 && h > 0 {
		return []string{colored(m.th.Muted, "no volumes")}
	}
	// One line per volume: "C: NTFS  ■■■■■■■■  73%  675G used  256G free / 931G".
	// Labels and sizes are padded to a common width so every meter starts in the
	// same column. On a narrow panel the details give way in a fixed order, for
	// all rows at once: the free space goes first, then the file system name.
	// The meter is not negotiable.
	mounts := make([]string, len(disks))
	labels := make([]string, len(disks))
	full := make([]string, len(disks))
	mid := make([]string, len(disks))
	for i, d := range disks {
		mounts[i] = sanitizeText(d.Mount)
		labels[i] = mounts[i]
		if d.FSType != "" {
			labels[i] += " " + sanitizeText(d.FSType)
		}
		used := widgets.HumanBytes(d.Used)
		full[i] = used + " used  " + widgets.HumanBytes(d.Free) + " free / " + widgets.HumanBytes(d.Total)
		mid[i] = used + " / " + widgets.HumanBytes(d.Total)
	}
	// Most detailed first; the last variant is used even when it does not fit,
	// in which case barLine drops the meter instead of the numbers.
	pick := diskVariant{mounts, mid}
	for _, v := range []diskVariant{{labels, full}, {labels, mid}, {mounts, mid}} {
		if v.fits(w) {
			pick = v
			break
		}
	}
	labelW, suffixW := pick.widths()
	for i := range disks {
		if len(lines) >= h {
			break
		}
		label := padRight(pick.labels[i], labelW)
		suffix := padLeft(pick.suffixes[i], suffixW)
		lines = append(lines, barLine(label, "  ", disks[i].UsedPct, suffix, m.th.Disk, w, m.th))
	}
	return lines
}

// diskVariant is one way to write the disk rows: which labels (with or without
// the file system name) and which sizes (with or without the free space).
type diskVariant struct {
	labels   []string
	suffixes []string
}

// widths is the widest label and suffix, so the meters of all rows align.
func (v diskVariant) widths() (labelW, suffixW int) {
	for i := range v.labels {
		labelW = max(labelW, width(v.labels[i]))
		suffixW = max(suffixW, width(v.suffixes[i]))
	}
	return labelW, suffixW
}

// fits reports whether this variant leaves a usable meter in a panel w cells
// wide.
func (v diskVariant) fits(w int) bool {
	labelW, suffixW := v.widths()
	filler := strings.Repeat("x", suffixW)
	return barRoom(strings.Repeat("x", labelW), "  ", filler, w) >= minBar
}

// graphedIface is the adapter whose graphs are drawn: the one the user cycled
// to, or the busiest by session total.
func (m *Model) graphedIface() int {
	ifaces := m.snap.Net
	if len(ifaces) == 0 {
		return -1
	}
	for i, n := range ifaces {
		if n.Name == m.adapter {
			return i
		}
	}
	best, bestTotal := 0, uint64(0)
	for i, n := range ifaces {
		if t := n.RxTotal + n.TxTotal; t > bestTotal {
			best, bestTotal = i, t
		}
	}
	return best
}

// cycleIface makes the next (dir > 0) or previous adapter the graphed one.
func (m *Model) cycleIface(dir int) {
	n := len(m.snap.Net)
	if n == 0 {
		return
	}
	next := ((m.graphedIface()+dir)%n + n) % n
	m.adapter = m.snap.Net[next].Name
	m.invalidate() // the net panel draws a different adapter now
}

// barLine lays out "label<sep>bar<sep>37%<sep>suffix", shrinking the bar to the
// room left over and dropping it when the panel is too narrow for it.
func barLine(label, sep string, pct float64, suffix string, grad []color.Color, w int, th widgets.Theme) string {
	head := label + sep
	tail := widgets.Percent(pct)
	if suffix != "" {
		tail += sep + suffix
	}
	bar := w - width(head) - width(tail) - width(sep)
	if bar < minBar {
		return head + tail
	}
	return head + widgets.LineMeter(bar, pct, grad, th) + sep + tail
}

// minBar is the shortest meter worth drawing; below it the numbers alone read
// better than a two-cell bar.
const minBar = 3

// barRoom is the width barLine would give the meter.
func barRoom(label, sep, suffix string, w int) int {
	tail := widgets.Percent(0)
	if suffix != "" {
		tail += sep + suffix
	}
	return w - width(label) - width(sep) - width(tail) - width(sep)
}

// graphLines renders a graph growing upwards.
func graphLines(values []float64, w, h int, maxValue float64, grad []color.Color) []string {
	if w <= 0 || h <= 0 {
		return nil
	}
	return strings.Split(widgets.Graph(graphWindow(values, w), w, h, maxValue, grad), "\n")
}

// graphLinesInverted renders a graph growing downwards, for the upload series
// stacked under the download one.
func graphLinesInverted(values []float64, w, h int, maxValue float64, grad []color.Color) []string {
	if w <= 0 || h <= 0 {
		return nil
	}
	return strings.Split(widgets.GraphInverted(graphWindow(values, w), w, h, maxValue, grad), "\n")
}

// graphWindow is the tail of values a graph of width w draws: braille cells hold
// two samples each. Auto-scaling must look at these samples only, or a spike
// that already scrolled out of the graph would flatten every visible column.
func graphWindow(values []float64, w int) []float64 {
	if n := 2 * w; n > 0 && len(values) > n {
		return values[len(values)-n:]
	}
	return values
}
