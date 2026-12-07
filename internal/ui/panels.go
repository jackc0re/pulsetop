package ui

import (
	"fmt"
	"image/color"
	"strings"

	"github.com/jackc0re/pulsetop/internal/metrics"
	"github.com/jackc0re/pulsetop/internal/ui/widgets"
)

// tempsLow and tempsHigh bound the CPU/GPU temperature gradient: comfortable
// idle up to throttling.
const (
	tempsLow  = 30.0
	tempsHigh = 95.0
)

// panel renders one panel as r.H rows of exactly r.W cells (no line breaks).
func (m *Model) panel(p Panel, r Rect) []string {
	if r.W < 2 || r.H < 2 {
		return blankLines(max(r.W, 0), max(r.H, 0))
	}
	inner := r.Inner()
	info, lines := m.content(p, inner.W, inner.H)
	box := widgets.BoxWithInfo(p.Title(), info, strings.Join(lines, "\n"), r.W, r.H, m.th)
	return strings.Split(box, "\n")
}

// content is the info string in the panel's top border plus the content lines
// (unpadded, at most innerH of them matter).
func (m *Model) content(p Panel, innerW, innerH int) (string, []string) {
	switch p {
	case PanelCPU:
		return m.cpuContent(innerW, innerH)
	case PanelGPU:
		return m.gpuContent(innerW, innerH)
	case PanelMem:
		return m.memContent(innerW, innerH)
	case PanelNet:
		return m.netContent(innerW, innerH)
	case PanelDisks:
		return m.disksContent(innerW, innerH)
	}
	return "", nil
}

// cpuContent is the model name, the total load meter, the temperatures, the
// total history graph and the per-core mini meters.
func (m *Model) cpuContent(w, h int) (info string, lines []string) {
	cpu := m.snap.CPU
	if cpu.FreqMHz > 0 {
		info = fmt.Sprintf("%.2f GHz", cpu.FreqMHz/1000)
	}
	temps := m.tempsLine()

	// Rows, top to bottom: model, total, temps, graph, per-core meters. The
	// total meter and the cores are what the panel is for; the static model
	// name and the temperatures step aside when the panel is short, so a
	// 24-thread machine never shows half its cores.
	cols := coreColumns(w, len(cpu.PerCorePct))
	coreRows := 0
	if cols > 0 {
		coreRows = (len(cpu.PerCorePct) + cols - 1) / cols
	}
	showModel := cpu.Model != ""
	showTemps := temps != ""
	head := 1 // the total meter
	if showModel {
		head++
	}
	if showTemps {
		head++
	}
	for head+coreRows > h {
		switch {
		case showModel:
			showModel, head = false, head-1
		case showTemps:
			showTemps, head = false, head-1
		default:
			coreRows = max(h-head, 0)
		}
	}

	if showModel {
		lines = append(lines, cpu.Model)
	}
	lines = append(lines, barLine("total", " ", cpu.TotalPct, "", m.th.CPU, w, m.th))
	if showTemps {
		lines = append(lines, temps)
	}
	// Whatever the cores do not need goes to the history graph.
	free := h - len(lines)
	coreRows = min(coreRows, max(free, 0))
	graphH := free - coreRows
	if graphH < 2 {
		// A single spare row is not a graph: give the space to the cores.
		graphH = 0
		coreRows = max(free, 0)
	}
	if graphH >= 2 {
		lines = append(lines, graphLines(ringValues(m.hist.cpu), w, graphH, 100, m.th.CPU)...)
	}
	return info, append(lines, coreLines(cpu.PerCorePct, cols, w, m.th, coreRows)...)
}

// tempsLine is the CPU temperature line, colored along the temperature
// gradient, or the hint when there is no usable sensor source.
func (m *Model) tempsLine() string {
	temps := m.snap.Temps
	if !temps.Available {
		if temps.Source == "" {
			return colored(m.th.Muted, "temp n/a")
		}
		return colored(m.th.Muted, "temp n/a · start LibreHardwareMonitor (see README)")
	}
	if len(temps.CPU) == 0 {
		return ""
	}
	parts := make([]string, 0, len(temps.CPU))
	for _, r := range temps.CPU {
		c := widgets.HeatColor(m.th, tempFraction(r.Celsius))
		parts = append(parts, colored(c, fmt.Sprintf("%s %.1f°", r.Label, r.Celsius)))
	}
	return strings.Join(parts, "  ")
}

// tempFraction maps a temperature to the 0..1 position on the temp gradient.
func tempFraction(celsius float64) float64 {
	return (celsius - tempsLow) / (tempsHigh - tempsLow)
}

// gpuContent shows one section per card: utilization meter and graph, VRAM,
// temperature, power, clocks and fan.
func (m *Model) gpuContent(w, h int) (info string, lines []string) {
	gpus := m.snap.GPUs
	if len(gpus) == 0 {
		return "", nil
	}
	info = gpus[0].Name
	// Every card gets the same row budget and renders to exactly that budget, so
	// the first card cannot push the second one out of the panel.
	weights := make([]float64, len(gpus))
	for i := range weights {
		weights[i] = 1
	}
	heights := distribute(h, weights)
	for i, g := range gpus {
		lines = append(lines, m.gpuSection(g, w, heights[i], len(gpus) > 1)...)
	}
	return info, lines
}

// gpuSection renders one card into at most budget rows, in screen order: name
// (multi-GPU only), utilization meter, VRAM meter, stats line, graph. The
// utilization meter always stays; as the budget shrinks the stats line goes
// first, then the VRAM meter, then the name, and the graph takes whatever is
// left over.
func (m *Model) gpuSection(g metrics.GPU, w, budget int, multi bool) []string {
	if budget <= 0 {
		return nil
	}
	showName, showVram, showStats := multi, true, true
	rows := func() int {
		n := 1 // the utilization meter
		if showName {
			n++
		}
		if showVram {
			n++
		}
		if showStats {
			n++
		}
		return n
	}
	for rows() > budget {
		switch {
		case showStats:
			showStats = false
		case showVram:
			showVram = false
		case showName:
			showName = false
		default:
			return nil // unreachable: budget >= 1 and the meter alone is one row
		}
	}

	lines := make([]string, 0, 4)
	if showName {
		lines = append(lines, colored(m.th.Title, g.Name))
	}
	lines = append(lines, barLine("util", " ", g.UtilPct, "", m.th.GPU, w, m.th))
	if showVram {
		memPct := 0.0
		if g.MemTotal > 0 {
			memPct = float64(g.MemUsed) / float64(g.MemTotal) * 100
		}
		vram := widgets.HumanBytes(g.MemUsed) + "/" + widgets.HumanBytes(g.MemTotal)
		lines = append(lines, barLine("vram", " ", memPct, vram, m.th.VRAM, w, m.th))
	}
	if showStats {
		if stats := m.gpuStats(g); stats != "" {
			lines = append(lines, stats)
		}
	}
	if rest := budget - len(lines); rest > 0 {
		lines = append(lines, graphLines(ringValues(m.hist.gpuRing(keyOf(g))), w, rest, 100, m.th.GPU)...)
	}
	return lines
}

// gpuStats is the "49°  hot 61°  128/220W  1920/7001 MHz  fan 43%" line.
func (m *Model) gpuStats(g metrics.GPU) string {
	var parts []string
	if g.HasTemp {
		c := widgets.HeatColor(m.th, tempFraction(g.TempC))
		parts = append(parts, colored(c, fmt.Sprintf("%.0f°", g.TempC)))
	}
	if hot, ok := m.hotSpot(); ok {
		c := widgets.HeatColor(m.th, tempFraction(hot))
		parts = append(parts, colored(c, fmt.Sprintf("hot %.0f°", hot)))
	}
	if g.HasPower {
		if g.PowerLimitW > 0 {
			parts = append(parts, fmt.Sprintf("%.0f/%.0fW", g.PowerW, g.PowerLimitW))
		} else {
			parts = append(parts, fmt.Sprintf("%.0fW", g.PowerW))
		}
	}
	switch {
	case g.ClockCoreMHz > 0 && g.ClockMemMHz > 0:
		parts = append(parts, fmt.Sprintf("%.0f/%.0f MHz", g.ClockCoreMHz, g.ClockMemMHz))
	case g.ClockCoreMHz > 0:
		parts = append(parts, fmt.Sprintf("%.0f MHz", g.ClockCoreMHz))
	}
	if g.HasFan {
		parts = append(parts, fmt.Sprintf("fan %.0f%%", g.FanPct))
	}
	return strings.Join(parts, "  ")
}

// hotSpot returns LibreHardwareMonitor's GPU hot-spot reading, which NVML does
// not expose. It is only trusted on a machine with exactly one card and exactly
// one hot-spot reading: NVML and LHM number GPUs independently, so with more
// than one the reading could belong to another card.
func (m *Model) hotSpot() (float64, bool) {
	if !m.snap.Temps.Available {
		return 0, false
	}
	if len(m.snap.GPUs) != 1 || len(m.snap.Temps.GPU) != 1 {
		return 0, false
	}
	return m.snap.Temps.GPU[0].Celsius, true
}

// memContent is the RAM meter, the pagefile meter (only when there is one), the
// available memory and the used-percentage history graph.
func (m *Model) memContent(w, h int) (info string, lines []string) {
	mem := m.snap.Mem
	if mem.Total > 0 {
		info = widgets.Percent(mem.UsedPct)
	}
	used := widgets.HumanBytes(mem.Used) + "/" + widgets.HumanBytes(mem.Total)
	lines = append(lines, barLine("used", " ", mem.UsedPct, used, m.th.Mem, w, m.th))
	if mem.SwapTotal > 0 {
		swap := widgets.HumanBytes(mem.SwapUsed) + "/" + widgets.HumanBytes(mem.SwapTotal)
		lines = append(lines, barLine("swap", " ", mem.SwapPct, swap, m.th.Mem, w, m.th))
	}
	lines = append(lines, "avail "+widgets.HumanBytes(mem.Available))
	if rest := h - len(lines); rest >= 2 {
		lines = append(lines, graphLines(ringValues(m.hist.mem), w, rest, 100, m.th.Mem)...)
	}
	return info, lines
}

// netContent draws the graphed adapter's download graph with the upload graph
// inverted right under it, then the other adapters one line each.
func (m *Model) netContent(w, h int) (info string, lines []string) {
	ifaces := m.snap.Net
	idx := m.graphedIface()
	if idx < 0 {
		return "", []string{colored(m.th.Muted, "no adapters")}
	}
	cur := ifaces[idx]
	info = cur.Name
	head := "↓ " + widgets.HumanRate(cur.RxBps) + "  ↑ " + widgets.HumanRate(cur.TxBps)
	// The session totals are a nice extra: add them only when the row fits
	// whole, so a narrow panel loses them instead of half a number.
	if session := "  session ↓ " + widgets.HumanBytes(cur.RxTotal) + " ↑ " + widgets.HumanBytes(cur.TxTotal); width(head)+width(session) <= w {
		head += session
	}
	lines = append(lines, head)

	rest := h - 1
	// Other adapters only get rows the graphs can spare.
	others := 0
	if n := len(ifaces) - 1; n > 0 {
		others = min(n, 3, max(0, rest-4))
	}
	graphs := rest - others
	if graphs < 2 {
		// Too little room for graphs: use it for the other adapters instead.
		graphs = 0
		others = min(len(ifaces)-1, rest)
	}
	if graphs >= 2 {
		downH := (graphs + 1) / 2
		lines = append(lines, graphLines(ringValues(m.hist.downRing(cur.Name)), w, downH, 0, m.th.NetDown)...)
		lines = append(lines, graphLinesInverted(ringValues(m.hist.upRing(cur.Name)), w, graphs-downH, 0, m.th.NetUp)...)
	}
	lines = append(lines, m.otherAdapters(w, ifaces, idx, others)...)
	return info, lines
}

// otherAdapters lists the adapters that are not graphed, one line each: names
// padded (and cut) to a common width and rates right-aligned inside a common
// rate column, so the ↓ and ↑ columns line up down the panel. An adapter that
// moved nothing since pulsetop started is drawn in the muted color.
func (m *Model) otherAdapters(w int, ifaces []metrics.NetIface, skip, limit int) []string {
	type row struct {
		name   string
		rx, tx string
		idle   bool
	}
	rows := make([]row, 0, limit)
	rateW := 0
	for i, n := range ifaces {
		if i == skip || len(rows) >= limit {
			continue
		}
		rx, tx := widgets.HumanRate(n.RxBps), widgets.HumanRate(n.TxBps)
		rows = append(rows, row{name: n.Name, rx: rx, tx: tx, idle: n.RxBps == 0 && n.TxBps == 0})
		rateW = max(rateW, width(rx), width(tx))
	}
	if len(rows) == 0 {
		return nil
	}
	// "  ↓ " + rate + "  ↑ " + rate around the name.
	fixed := 8 + 2*rateW
	nameW := min(max(w-fixed, 4), widest(rows, func(r row) int { return width(r.name) }))
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		line := padRight(truncate(r.name, nameW), nameW) +
			"  ↓ " + padLeft(r.rx, rateW) + "  ↑ " + padLeft(r.tx, rateW)
		if r.idle {
			line = colored(m.th.Muted, line)
		}
		out = append(out, line)
	}
	return out
}

// widest is the largest width measure of rows.
func widest[T any](rows []T, measure func(T) int) int {
	widest := 0
	for _, r := range rows {
		widest = max(widest, measure(r))
	}
	return widest
}

// disksInfoMin is the narrowest disk panel whose title row can carry the
// aggregate used/total next to the title and the percentage.
const disksInfoMin = 25

// disksContent is one line per volume, as many as fit.
func (m *Model) disksContent(w, h int) (info string, lines []string) {
	disks := m.snap.Disks
	if len(disks) == 0 {
		return "", []string{colored(m.th.Muted, "no volumes")}
	}
	var total, used uint64
	for _, d := range disks {
		total += d.Total
		used += d.Used
	}
	if total > 0 {
		info = widgets.Percent(float64(used) / float64(total) * 100)
		// The aggregate sizes ride along in the title row when it is wide
		// enough for "disks" plus the numbers; otherwise the percentage alone.
		if w >= disksInfoMin {
			info += " " + widgets.HumanBytes(used) + "/" + widgets.HumanBytes(total)
		}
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
		mounts[i] = d.Mount
		labels[i] = d.Mount
		if d.FSType != "" {
			labels[i] += " " + d.FSType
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
	return info, lines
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
	return head + widgets.Meter(bar, pct, grad, th) + sep + tail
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

// coreColumns is how many per-core meters fit side by side. Each needs
// "C01 " + a bar + " " + "37%" plus a two-cell gap, so a slot of 16 cells leaves
// a bar of 5.
func coreColumns(w, cores int) int {
	const minSlot = 16
	if cores <= 0 || w < 12 {
		return 0
	}
	return min(max(w/minSlot, 1), cores)
}

// coreLines draws the per-core meters in cols columns, at most rows rows:
// "C01 ██████ 37%".
func coreLines(pcts []float64, cols, w int, th widgets.Theme, rows int) []string {
	if len(pcts) == 0 || cols <= 0 || rows <= 0 {
		return nil
	}
	slot := w / cols
	barW := max(slot-11, 1) // label(4) + bar + space(1) + percent(4) + gap(2)
	out := make([]string, 0, rows)
	for r := 0; r < rows && r*cols < len(pcts); r++ {
		var sb strings.Builder
		sb.Grow(w + 40)
		for c := 0; c < cols; c++ {
			i := r*cols + c
			if i >= len(pcts) {
				break
			}
			if c > 0 {
				sb.WriteString("  ")
			}
			fmt.Fprintf(&sb, "C%02d ", i+1)
			heat := widgets.HeatColor(th, pcts[i]/100)
			sb.WriteString(widgets.Meter(barW, pcts[i], []color.Color{heat}, th))
			sb.WriteString(" ")
			sb.WriteString(widgets.Percent(pcts[i]))
		}
		out = append(out, sb.String())
	}
	return out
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
