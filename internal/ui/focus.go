package ui

import (
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/jackc0re/pulsetop/internal/metrics"
	"github.com/jackc0re/pulsetop/internal/ui/widgets"
)

// The focus layout gives every device one framed panel that holds everything
// about it: CPU and GPU side by side on top (load, details, history and their
// own busiest processes), memory, storage and network in a row below.

// focusWidth is the widest graph the focus layout draws, for the history
// rings; 0 when the terminal is too small to draw it.
func focusWidth(w, h int) int {
	if w < MinWidth || h < MinHeight {
		return 0
	}
	return w
}

const (
	// focusSideBySide is the width from which CPU and GPU sit next to each
	// other instead of stacked.
	focusSideBySide = 100
	// focusMarginFrom is the width from which a blank column is left at each
	// side.
	focusMarginFrom = 100
	// heroBigMinWidth is the narrowest panel that draws the big load number.
	heroBigMinWidth = 44
)

// heroWidth is the cell width the big number takes ("100" and " %"), the same
// for every value, so the bars beside it do not move as the value changes.
var heroWidth = widgets.DigitsWidth("100") + 2

func (m *Model) focusRows(w, h int) []string {
	margin := 0
	if w >= focusMarginFrom {
		margin = 1
	}
	cw := w - 2*margin
	rows := make([]string, 0, h)
	rows = append(rows, splitLine(m.focusTitle(), m.focusStatus(), cw))

	body := h - 2 // header and footer
	bottomH := m.focusBottomHeight(body)
	topH := body - bottomH
	gpu := len(m.snap.GPUs) > 0
	switch {
	case !gpu:
		rows = append(rows, m.focusBox("cpu", cw, topH)...)
	case cw >= focusSideBySide:
		lw := (cw - 1) / 2
		rows = append(rows, joinBoxes(m.focusBox("cpu", lw, topH), m.focusBox("gpu", cw-lw-1, topH))...)
	default:
		cpuH := (topH + 1) / 2
		rows = append(rows, m.focusBox("cpu", cw, cpuH)...)
		rows = append(rows, m.focusBox("gpu", cw, topH-cpuH)...)
	}
	if bottomH > 0 {
		widths := distribute(cw-2, []float64{1, 1.25, 1})
		rows = append(rows, joinBoxes(
			m.focusBox("mem", widths[0], bottomH),
			m.focusBox("disks", widths[1], bottomH),
			m.focusBox("net", widths[2], bottomH),
		)...)
	}
	pad := strings.Repeat(" ", margin)
	for i, row := range rows {
		rows[i] = pad + fit(row, cw) + pad
	}
	return append(rows, m.focusFooter(w))
}

func (m *Model) focusTitle() string {
	title := colored(m.th.Text, bold("pulsetop"))
	if m.version != "" {
		title += colored(m.th.Dim, " v"+sanitizeText(m.version))
	}
	return title
}

func (m *Model) focusStatus() string {
	return colored(m.th.Accent2, "●") + colored(m.th.Dim, " "+humanInterval(m.interval)+separator+"theme "+m.th.Name)
}

func (m *Model) focusFooter(w int) string {
	hints := []string{
		m.keyHint("q", "quit"), m.keyHint("m", "mode"), m.keyHint("t", "theme"),
		m.keyHint("+ -", "refresh "+humanInterval(m.interval)), m.keyHint("← →", "adapter"), m.keyHint("?", "help"),
	}
	line := strings.Join(hints, colored(m.th.Dim, separator))
	if width(line) > w {
		line = strings.Join([]string{hints[0], hints[1], hints[2], hints[5]}, colored(m.th.Dim, separator))
	}
	footer := center(line, w)
	if err := m.errorsLine(); err != "" {
		// Prefer a readable error even when it needs the space at the margins.
		footer = splitLine(line, colored(m.th.Dim, truncate(err, max(1, w/2))), w)
	}
	return footer
}

// focusBottomHeight is the height of the memory, storage and network row: one
// line per volume up to eight, at most a third of the body, and nothing at all
// when the terminal is too short for it next to a useful CPU panel.
func (m *Model) focusBottomHeight(body int) int {
	if body < 14 {
		return 0
	}
	minContent := 5
	if body >= 30 {
		minContent = 7
	}
	content := min(max(minContent, len(m.snap.Disks)), 8)
	return min(content+2, max(4, body/3))
}

// joinBoxes places boxes of equal height next to each other, one blank column
// apart.
func joinBoxes(boxes ...[]string) []string {
	rows := make([]string, len(boxes[0]))
	for i := range rows {
		parts := make([]string, len(boxes))
		for j, b := range boxes {
			parts[j] = b[i]
		}
		rows[i] = strings.Join(parts, " ")
	}
	return rows
}

// focusBox draws one panel of the focus layout, exactly w x h cells.
func (m *Model) focusBox(name string, w, h int) []string {
	if h <= 0 {
		return nil
	}
	iw, ih := w-2, h-2
	if iw <= 0 || ih <= 0 {
		return blankLines(w, h)
	}
	title, info := name, ""
	var lines []string
	switch name {
	case "cpu":
		if id := cpuIdentity(m.snap.CPU); id != "" {
			title += "  " + id
		}
		if p := m.snap.Procs; p.Total > 0 {
			info = fmt.Sprintf("%d procs", p.Total)
		}
		lines = m.focusCPU(iw, ih)
	case "gpu":
		g := m.snap.GPUs[0]
		title += "  " + gpuName(g)
		var fan, more string
		if g.HasFan {
			fan = "fan " + percent(g.FanPct)
		}
		if n := len(m.snap.GPUs) - 1; n > 0 {
			more = fmt.Sprintf("+%d gpu", n)
		}
		info = joinParts(fan, more)
		lines = m.focusGPU(g, iw, ih)
	case "mem":
		if m.snap.Mem.Total > 0 {
			info = percent(m.snap.Mem.UsedPct)
		}
		lines = m.focusMem(iw, ih)
	case "disks":
		info, lines = m.disksContent(iw, ih)
	case "net":
		info, lines = m.focusNet(iw, ih)
	}
	info = truncate(info, max(0, iw-width(name)-5))
	return strings.Split(widgets.BoxWithInfo(title, info, strings.Join(lines, "\n"), w, h, m.th), "\n")
}

// block is one section of a panel. Sections get their minimum rows in
// priority order (lower first), the ones that do not fit are left out, and the
// rows left over go to blank lines between sections and then to sections that
// want more.
//
// Growth is ordered separately from the drop order: prio says which section is
// dropped first when the panel is too small, grow says which section grows
// first when there are rows to spare (0 means "use prio"). A section grows to
// its soft want in stage one and its full want in stage two, so a medium panel
// gives every section a useful amount before any section takes all it wants. A
// fill block takes what is left after every section has what it wants, so a
// panel whose sections are all satisfied does not end in a run of blank rows.
type block struct {
	min, want, prio int
	grow            int
	soft            int // stage-one target; 0 means "same as want"
	fill            bool
	// whole means the section only looks different at its full want (the
	// core bars), so in stage two it takes all of it or nothing.
	whole  bool
	render func(rows int) []string
}

// growKeys is how many growth orders stackBlocks tells apart.
const growKeys = 10

// Growth order of the focus panel sections: the load headline first, then the
// section right under it, and so on. The numbers only order sections of one
// panel, where the CPU and GPU panels give their middle rows to different
// sections.
const (
	growHero    = 1 + iota // the gauge row or load headline
	growUnder              // cpu stats, gpu vram
	growDetail             // gpu stats
	growHistory            // the history graphs, up to their cap
	growCores              // cpu core bars
	growProcs              // the process tables
)

// growKey is the growth order of b: its grow field, or its prio when unset.
func (b block) growKey() int {
	if b.grow > 0 {
		return b.grow
	}
	return b.prio
}

// softWant is the stage-one target: soft when set, the full want otherwise.
func (b block) softWant() int {
	if b.soft > 0 {
		return min(b.soft, b.want)
	}
	return b.want
}

// fullWant is the stage-two target.
func (b block) fullWant() int { return b.want }

func stackBlocks(blocks []block, h int) []string {
	size, gaps := sizeBlocks(blocks, h)
	return renderBlocks(blocks, size, gaps, h)
}

// sizeBlocks allocates rows before rendering so a panel can choose a compact
// arrangement based on the space its headline actually gets.
func sizeBlocks(blocks []block, h int) ([]int, bool) {
	size := make([]int, len(blocks))
	used, kept := 0, 0
	for i, b := range blocks {
		if b.min > 0 {
			size[i] = b.min
			used += b.min
			kept++
		}
	}
	for used > h && kept > 0 {
		worst := -1
		for i, b := range blocks {
			if size[i] > 0 && (worst < 0 || b.prio >= blocks[worst].prio) {
				worst = i
			}
		}
		used -= size[worst]
		size[worst] = 0
		kept--
	}
	// grow hands spare rows to the sections of one growth order, in block
	// order, up to the target the caller names.
	grow := func(first, last int, target func(block) int) {
		for key := first; key <= last; key++ {
			for i, b := range blocks {
				if size[i] > 0 && b.growKey() == key && size[i] < target(b) && used < h {
					if b.whole && target(b)-size[i] > h-used {
						continue
					}
					add := min(target(b)-size[i], h-used)
					size[i] += add
					used += add
				}
			}
		}
	}
	// The first growth section fills to its stage-one target before the gaps
	// are reserved, so a panel that is short of rows keeps a complete
	// headline.
	head := -1
	for i, b := range blocks {
		if size[i] > 0 && (head < 0 || b.growKey() < head) {
			head = b.growKey()
		}
	}
	if head >= 0 {
		grow(head, head, block.softWant)
	}
	gaps := kept > 1 && used+kept-1 <= h
	if gaps {
		used += kept - 1
	}
	if head >= 0 {
		grow(head, growKeys-1, block.softWant) // stage one
		grow(head, growKeys-1, block.fullWant) // stage two
	}
	// Whatever is left after every section has what it wants goes to the fill
	// sections, split evenly between them.
	if used < h {
		var fills []int
		for i, b := range blocks {
			if size[i] > 0 && b.fill {
				fills = append(fills, i)
			}
		}
		left := h - used
		for k, i := range fills {
			add := left / (len(fills) - k)
			size[i] += add
			used += add
			left -= add
		}
	}
	return size, gaps
}

func renderBlocks(blocks []block, size []int, gaps bool, h int) []string {
	lines := make([]string, 0, h)
	first := true
	for i, b := range blocks {
		if size[i] == 0 {
			continue
		}
		if gaps && !first {
			lines = append(lines, "")
		}
		first = false
		part := b.render(size[i])
		for len(part) < size[i] {
			part = append(part, "")
		}
		lines = append(lines, part[:size[i]]...)
	}
	return lines
}

// lineBlock is a section of fixed lines.
func lineBlock(prio int, lines ...string) block {
	return block{min: len(lines), want: len(lines), prio: prio, render: func(int) []string { return lines }}
}

// withGrow returns b grown in the given order.
func withGrow(b block, grow int) block {
	b.grow = grow
	return b
}

// elastic is the "as much as there is" size of a history graph.
const elastic = 1 << 10

func (m *Model) focusCPU(w, h int) []string {
	cpu := m.snap.CPU
	history := ringValues(m.hist.cpu)
	load := percentGauge("load", cpu.TotalPct, m.th.Accent, m.th.CPU)
	if p, avg, ok := historyStats(history, w); ok {
		load.shortNote = "peak " + percent(p)
		load.note = load.shortNote + separator + "avg " + percent(avg)
	}
	temps := m.cpuTemps()
	temp := m.tempGauge(math.NaN(), "")
	var ccdTemps []metrics.TempReading
	if len(temps) > 0 {
		temp = m.tempGauge(temps[0].Celsius, sanitizeText(temps[0].Label))
		ccdTemps = temps[1:]
	}
	var clock stat
	if reading := cpuClock(cpu); reading != "" {
		clock = stat{"clock", boldNumber(reading)}
	}
	widths := gridWidths(w, 3, gaugeGap)
	headline := m.gaugeRow(widths, func(cw int) []string {
		ccd := m.ccdStat(ccdTemps, 0)
		return []string{
			fit(colored(m.th.Dim, clock.label), cw),
			fit(ellipsis(clock.value, cw), cw),
			fit("", cw),
			fit(colored(m.th.Dim, ellipsis(ccd.label, cw)), cw),
			fit(ellipsis(ccd.value, cw), cw),
		}
	}, load, temp)
	threeColumns := headline.min > 0
	if !threeColumns {
		widths = gridWidths(w, 2, gaugeGap)
		headline = m.gaugeRow(widths, nil, load, temp)
	}
	legacy := headline.min == 0
	if legacy {
		headline = m.heroBlock(cpu.TotalPct, m.th.Accent, m.th.CPU, load.note, w)
		ccdTemps = ccdTemps[:min(len(ccdTemps), 3)]
	}
	blocks := []block{
		headline,
		{}, // the separate stats row, needed only below a compact or narrower headline
		m.historyBlock(history, m.th.CPU, w, h),
		m.coresBlock(cpu.PerCorePct, w),
		m.procBlock(m.cpuProcTable(w)),
	}
	if threeColumns {
		size, gaps := sizeBlocks(blocks, h)
		if size[0] == gaugeRows {
			return renderBlocks(blocks, size, gaps, h)
		}
		// Keep the headline compact when reintroducing the separate stats row.
		blocks[0].want = 1
	}

	var stats []stat
	if clock.label != "" {
		stats = append(stats, clock)
	}
	if legacy && len(temps) > 0 {
		stats = append(stats, stat{"temp " + sanitizeText(temps[0].Label), m.temperature("", temps[0].Celsius, 1)})
	}
	if len(ccdTemps) > 0 {
		stats = append(stats, m.ccdStat(ccdTemps, 1))
	}
	if !legacy && !threeColumns {
		blocks[1] = withGrow(m.statColumns(3, stats, widths, gaugeGap), growUnder)
	} else {
		blocks[1] = withGrow(m.statBlock(3, stats, w), growUnder)
	}
	return stackBlocks(blocks, h)
}

func (m *Model) ccdStat(temps []metrics.TempReading, precision int) stat {
	var labels, values []string
	for _, t := range temps {
		labels = append(labels, sanitizeText(t.Label))
		values = append(values, m.temperature("", t.Celsius, precision))
	}
	return stat{strings.Join(labels, separator), strings.Join(values, colored(m.th.Dim, separator))}
}

func (m *Model) focusGPU(g metrics.GPU, w, h int) []string {
	history := ringValues(m.hist.gpus[keyOf(g)].util)
	load := percentGauge("load", g.UtilPct, m.th.Accent2, m.th.GPU)
	if p, _, ok := historyStats(history, w); ok {
		load.note = "peak " + percent(p)
	}
	hot, hasHot := m.hotSpot()
	gauges := []gauge{load}
	if g.HasTemp {
		var note string
		if hasHot {
			note = fmt.Sprintf("hot %.0f°", hot)
		}
		gauges = append(gauges, m.tempGauge(g.TempC, note))
	}
	withoutVRAM := len(gauges)
	if g.MemTotal > 0 {
		vram := capacityGauge("vram", g.MemUsed, g.MemTotal, vramPercent(g), m.th.VRAM)
		vram.note = gbText(g.MemTotal-min(g.MemTotal, g.MemUsed)) + " free"
		gauges = append(gauges, vram)
	}
	widths := gridWidths(w, 3, gaugeGap)
	headline := m.gaugeRow(widths, nil, gauges...)
	threeColumns := headline.min > 0
	var vram block
	if !threeColumns {
		headline = m.gaugeRow(gridWidths(w, 2, gaugeGap), nil, gauges[:withoutVRAM]...)
		vram = m.vramBlock(g, w)
	}
	hasTempGauge := headline.min > 0 && g.HasTemp
	if headline.min == 0 {
		headline = m.heroBlock(g.UtilPct, m.th.Accent2, m.th.GPU, load.note, w)
	}
	var clock, temperature, power stat
	switch {
	case g.ClockCoreMHz > 0 && g.ClockMemMHz > 0:
		clock = stat{"clock core · mem", bold(fmt.Sprintf("%.0f", g.ClockCoreMHz)) + fmt.Sprintf(" · %.0f MHz", g.ClockMemMHz)}
	case g.ClockCoreMHz > 0:
		clock = stat{"clock", bold(fmt.Sprintf("%.0f", g.ClockCoreMHz)) + " MHz"}
	}
	if g.HasTemp && !hasTempGauge {
		label, value := "temp", m.temperature("", g.TempC, 0)
		if hasHot {
			label += " · hot spot"
			value += colored(m.th.Dim, separator) + m.temperature("", hot, 0)
		}
		temperature = stat{label, value}
	} else if hasHot && !hasTempGauge {
		temperature = stat{"hot spot", m.temperature("", hot, 0)}
	}
	if g.HasPower {
		value := bold(fmt.Sprintf("%.0f", g.PowerW)) + " W"
		if g.PowerLimitW > 0 {
			value = bold(fmt.Sprintf("%.0f", g.PowerW)) + fmt.Sprintf(" / %.0f W", g.PowerLimitW)
		}
		power = stat{"power", value}
	}
	var details block
	if threeColumns {
		details = m.statColumns(3, []stat{clock, power, temperature}, widths, gaugeGap)
	} else {
		var stats []stat
		for _, s := range []stat{clock, temperature, power} {
			if s.label != "" {
				stats = append(stats, s)
			}
		}
		details = m.statBlock(3, stats, w)
	}
	blocks := []block{
		headline,
		vram,
		withGrow(details, growDetail),
		m.historyBlock(history, m.th.GPU, w, h),
		m.procBlock(m.gpuProcTable(w)),
	}
	return stackBlocks(blocks, h)
}

// heroBlock is the load headline: a big number with a bar beside it, or one
// line when there is no room for the big number.
func (m *Model) heroBlock(pct float64, accent color.Color, grad []color.Color, note string, w int) block {
	return block{min: 1, want: widgets.DigitRows, prio: 0, grow: growHero, render: func(rows int) []string {
		if rows >= widgets.DigitRows && w >= heroBigMinWidth {
			num := digits(pct, accent, widgets.DigitRows)
			bw := w - heroWidth - 2
			return []string{
				fit(num[0], heroWidth),
				fit(num[1], heroWidth) + "  " + splitLine(colored(m.th.Dim, "load"), colored(m.th.Dim, note), bw),
				fit(num[2], heroWidth) + "  " + widgets.LineMeter(bw, pct, grad, m.th),
			}
		}
		head := colored(accent, bold(widgets.Percent(pct))) + " "
		tail := ""
		if note != "" && w-width(head)-width(note) > 12 {
			tail = " " + colored(m.th.Dim, note)
		}
		return []string{head + widgets.LineMeter(w-width(head)-width(tail), pct, grad, m.th) + tail}
	}}
}

// vramBlock shows video memory in GB, not only as a percentage.
func (m *Model) vramBlock(g metrics.GPU, w int) block {
	if g.MemTotal == 0 {
		return block{}
	}
	pct := vramPercent(g)
	accent := widgets.Gradient(m.th.VRAM, 1)
	value := colored(accent, gbPair(g.MemUsed, g.MemTotal))
	free := uint64(0)
	if g.MemTotal > g.MemUsed {
		free = g.MemTotal - g.MemUsed
	}
	lw := max(heroWidth, width(value))
	bw := w - lw - 2
	if bw < 8 {
		return withGrow(lineBlock(1, colored(m.th.Dim, "vram ")+value+colored(m.th.Dim, " "+percent(pct))), growUnder)
	}
	return withGrow(lineBlock(1,
		fit(colored(m.th.Dim, "vram"), lw)+"  "+splitLine(colored(m.th.Dim, percent(pct)+" used"), colored(m.th.Dim, gbText(free)+" free"), bw),
		fit(value, lw)+"  "+widgets.LineMeter(bw, pct, m.th.VRAM, m.th),
	), growUnder)
}

const gib = 1 << 30

func gbNumber(n uint64) string { return fmt.Sprintf("%.1f", float64(n)/gib) }

// gbPair writes used and total sharing one unit: "2.9 / 8.0 GB", with the
// used amount bold.
func gbPair(used, total uint64) string {
	if total < gib {
		return bold(widgets.HumanBytes(used)) + " / " + widgets.HumanBytes(total)
	}
	return bold(gbNumber(used)) + " / " + gbText(total)
}

// gbText writes an amount in GB with one decimal, or a shorter unit below 1 GB.
func gbText(n uint64) string {
	if n < gib {
		return widgets.HumanBytes(n)
	}
	return gbNumber(n) + " GB"
}

// boldNumber makes the leading number of "3.70 GHz" bold.
func boldNumber(s string) string {
	if i := strings.IndexByte(s, ' '); i > 0 {
		return bold(s[:i]) + s[i:]
	}
	return bold(s)
}

// stat is a labeled reading in a stat row: a dim label over its value.
type stat struct{ label, value string }

// statBlock lays out as many readings as fit, with labels above values.
func (m *Model) statBlock(prio int, stats []stat, w int) block {
	if len(stats) == 0 {
		return block{}
	}
	cols := len(stats)
	for cols > 1 && w/cols < 14 {
		cols--
	}
	return m.statColumns(prio, stats[:cols], gridWidths(w, cols, 0), 0)
}

// statColumns fits readings to a column grid, preserving any empty slots.
func (m *Model) statColumns(prio int, stats []stat, widths []int, gap int) block {
	spacer := strings.Repeat(" ", gap)
	var labels, values strings.Builder
	hasStats := false
	for i, cw := range widths {
		var s stat
		if i < len(stats) {
			s = stats[i]
		}
		if i > 0 {
			labels.WriteString(spacer)
			values.WriteString(spacer)
		}
		hasStats = hasStats || s.label != "" || s.value != ""
		labels.WriteString(fit(colored(m.th.Dim, ellipsis(s.label, cw-1)), cw))
		values.WriteString(fit(s.value, cw))
	}
	if !hasStats {
		return block{}
	}
	return lineBlock(prio, labels.String(), values.String())
}

// clamp bounds v to lo..hi.
func clamp(v, lo, hi int) int { return min(max(v, lo), hi) }

// historyBlock is a labeled braille area graph. Its want is capped at a
// quarter of the panel (at least six rows, never more than fourteen), and it
// is the fill block: whatever rows the process table cannot use come back to
// it. The scale follows the visible peak (see percentScale), so a quiet device
// still draws a readable curve; dotted guides mark half and full scale, and
// the header names the full-scale value.
func (m *Model) historyBlock(values []float64, grad []color.Color, w, panelH int) block {
	want := clamp(panelH/4, 6, 14)
	return block{min: 2, soft: want, want: want, prio: 2, grow: growHistory, fill: true, render: func(rows int) []string {
		span := m.hist.span(2*w, m.interval)
		window := graphWindow(values, w)
		scale := percentScale(window)
		left := colored(m.th.Dim, "history") + colored(m.th.Dim, separator+"scale ") + percent(scale)
		label := splitLine(left, colored(m.th.Dim, focusTimeAxis(span)), w)
		graph := strings.Split(widgets.AreaGraph(window, w, rows-1, scale, grad, widgets.GraphStyle{
			Guides:     []float64{0.5, 1},
			GuideColor: m.th.Dim,
		}), "\n")
		return append([]string{label}, graph...)
	}}
}

// percentScales are the full-scale values a percentage history may use.
var percentScales = [...]float64{10, 25, 50, 100}

// percentScale is the smallest of percentScales that leaves the visible peak
// some headroom, so the curve fills the graph without touching its top.
func percentScale(values []float64) float64 {
	peak := 0.0
	for _, v := range values {
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			peak = max(peak, v)
		}
	}
	for _, s := range percentScales {
		if peak*1.15 <= s {
			return s
		}
	}
	return 100
}

// compactCoreCell is the width of one number cell in the compact core grid.
const compactCoreCell = 4

// barsCoreCell is the narrowest a per-core bar cell may be, and barsCoreGap is
// the blank run between two cells.
const (
	barsCoreCell = 22
	barsCoreGap  = 2
)

// coresBlock shows the load of every logical core. Given few rows it draws the
// compact number grid (its minimum); given enough rows and width it draws one
// small bar per core.
func (m *Model) coresBlock(values []float64, w int) block {
	n := len(values)
	if n == 0 || w < 2*compactCoreCell {
		return block{}
	}
	header := func() string {
		return splitLine(colored(m.th.Dim, "cores"), colored(m.th.Dim, fmt.Sprintf("%d threads", n)), w)
	}
	compactCols := min(n, w/compactCoreCell)
	compactRows := (n + compactCols - 1) / compactCols
	compactCols = (n + compactRows - 1) / compactRows // balance the rows
	compact := func() []string {
		lines := []string{header()}
		for start := 0; start < n; start += compactCols {
			var row strings.Builder
			for _, v := range values[start:min(start+compactCols, n)] {
				if math.IsNaN(v) || v < 0 {
					row.WriteString(colored(m.th.Dim, "   –"))
					continue
				}
				text := padLeft(strconv.Itoa(int(math.Round(min(v, 100)))), compactCoreCell)
				c := widgets.HeatColor(m.th, v/100)
				if v < 10 {
					c = m.th.Dim
				}
				row.WriteString(colored(c, text))
			}
			lines = append(lines, row.String())
		}
		return lines
	}
	minRows := 1 + compactRows

	// Bars form: pick the most columns that keep a cell at least barsCoreCell
	// wide, then drop to the compact grid if even one column cannot leave a
	// meter of eight cells.
	cols := min(n, (w+barsCoreGap)/(barsCoreCell+barsCoreGap))
	if cols < 1 {
		cols = 1
	}
	cellW := (w - barsCoreGap*(cols-1)) / cols
	labelW := max(2, len(strconv.Itoa(n-1))) // digits of the highest core number
	meterW := cellW - labelW - 6             // "c" + digits, space, meter, space, value (3)
	barsRows := 1 + (n+cols-1)/cols
	if meterW < 8 {
		return block{min: minRows, soft: minRows, want: minRows, prio: 4, grow: growCores, render: func(int) []string { return compact() }}
	}
	bars := func() []string {
		lines := []string{header()}
		for start := 0; start < n; start += cols {
			var row strings.Builder
			for j := 0; j < cols && start+j < n; j++ {
				if j > 0 {
					row.WriteString(strings.Repeat(" ", barsCoreGap))
				}
				v := values[start+j]
				row.WriteString(colored(m.th.Dim, fmt.Sprintf("c%0*d", labelW, start+j)))
				row.WriteByte(' ')
				row.WriteString(widgets.LineMeter(meterW, v, m.th.CPU, m.th))
				row.WriteByte(' ')
				val := "–"
				c := m.th.Dim
				if !math.IsNaN(v) && v >= 0 {
					val = strconv.Itoa(int(math.Round(min(v, 100))))
					c = widgets.HeatColor(m.th, v/100)
					if v < 10 {
						c = m.th.Dim
					}
				}
				row.WriteString(colored(c, padLeft(val, 3)))
			}
			lines = append(lines, fit(row.String(), w))
		}
		return lines
	}
	return block{min: minRows, soft: minRows, want: barsRows, prio: 4, grow: growCores, whole: true, render: func(rows int) []string {
		if rows >= barsRows {
			return bars()
		}
		return compact()
	}}
}

// procBlock shows a header and the busiest processes the snapshot has: at
// least two rows, up to all of them.
func (m *Model) procBlock(lines []string) block {
	if len(lines) == 0 {
		return block{}
	}
	want := len(lines)
	return block{min: min(3, want), soft: min(want, 9), want: want, prio: 1, grow: growProcs, render: func(int) []string { return lines }}
}

// column is one column of a process table.
type column struct {
	title string
	w     int
}

// table renders a header and rows; the first column takes the width the
// others leave, and columns that do not fit are dropped from the right.
func (m *Model) table(cols []column, rows [][]string, colors []color.Color, sortBy string, w int) []string {
	keep := len(cols)
	rest := func(k int) int {
		n := w
		for _, c := range cols[1:k] {
			n -= c.w + 1
		}
		return n
	}
	for keep > 1 && rest(keep) < 12 {
		keep--
	}
	nameW := rest(keep)
	line := func(cells []string, head bool) string {
		var b strings.Builder
		b.WriteString(fit(ellipsis(cells[0], nameW), nameW))
		for i := 1; i < keep; i++ {
			b.WriteByte(' ')
			cell := padLeft(truncate(cells[i], cols[i].w), cols[i].w)
			if !head && colors[i] != nil {
				cell = colored(colors[i], cell)
			}
			b.WriteString(cell)
		}
		if head {
			return colored(m.th.Dim, b.String())
		}
		return b.String()
	}
	titles := make([]string, len(cols))
	for i, c := range cols {
		titles[i] = c.title
		if c.title == sortBy {
			titles[i] += "↓"
		}
	}
	out := []string{line(titles, true)}
	for _, r := range rows {
		out = append(out, line(r, false))
	}
	return out
}

func (m *Model) cpuProcTable(w int) []string {
	ps, sortBy := m.cpuProcesses()
	if len(ps) == 0 {
		return []string{colored(m.th.Dim, "process …")}
	}
	rows := make([][]string, 0, len(ps))
	for _, p := range ps {
		thr := ""
		if p.Threads > 0 {
			thr = strconv.Itoa(p.Threads)
		}
		mem := ""
		if p.MemBytes > 0 {
			mem = widgets.HumanBytes(p.MemBytes)
		}
		rows = append(rows, []string{sanitizeText(p.Name), fmt.Sprintf("%.1f%%", p.CPUPct), mem, thr, strconv.FormatUint(uint64(p.PID), 10)})
	}
	cols := []column{{"process", 0}, {"cpu", 6}, {"ram", 6}, {"thr", 4}, {"pid", 7}}
	return m.table(cols, rows, []color.Color{nil, m.th.Accent, nil, m.th.Dim, m.th.Dim}, sortBy, w)
}

func (m *Model) gpuProcTable(w int) []string {
	ps, sortBy := m.gpuProcesses()
	if len(ps) == 0 {
		return []string{colored(m.th.Dim, "process …")}
	}
	rows := make([][]string, 0, len(ps))
	for _, p := range ps {
		vram := ""
		if p.VRAMBytes > 0 {
			vram = widgets.HumanBytes(p.VRAMBytes)
		}
		rows = append(rows, []string{sanitizeText(p.Name), percent(p.UtilPct), vram, sanitizeText(p.Engine), strconv.FormatUint(uint64(p.PID), 10)})
	}
	cols := []column{{"process", 0}, {"gpu", 4}, {"vram", 6}, {"engine", 8}, {"pid", 7}}
	return m.table(cols, rows, []color.Color{nil, m.th.Accent2, widgets.Gradient(m.th.VRAM, 1), m.th.Dim, m.th.Dim}, sortBy, w)
}

func (m *Model) focusMem(w, h int) []string {
	mem := m.snap.Mem
	if mem.Total == 0 {
		return []string{colored(m.th.Dim, "mem …")}
	}
	stats := []stat{{"available", boldNumber(gbText(mem.Available))}}
	if mem.SwapTotal > 0 {
		stats = append(stats, stat{"pagefile", gbPair(mem.SwapUsed, mem.SwapTotal)})
	}
	used := capacityGauge("used", mem.Used, mem.Total, mem.UsedPct, m.th.Mem)
	var headline block
	// The gauge needs its own five rows plus the two of the stat row below it,
	// so available memory and the pagefile never give way to it.
	if w >= widgets.DigitsWidth("88.8")+width(" / 63.9 GB") && w >= widgets.DigitsWidth(used.value)+width(used.unit) && h >= gaugeRows+2 {
		headline = lineBlock(0, m.gaugeLines(used, w, gaugeRows)...)
	} else {
		headline = lineBlock(0, colored(used.accent, gbPair(mem.Used, mem.Total)), widgets.LineMeter(w, mem.UsedPct, m.th.Mem, m.th))
	}
	blocks := []block{
		headline,
		m.statBlock(1, stats, w),
		{min: 1, want: elastic, prio: 2, render: func(rows int) []string {
			return graphLines(ringValues(m.hist.mem), w, rows, 100, m.th.Mem)
		}},
	}
	return stackBlocks(blocks, h)
}

func (m *Model) focusNet(w, h int) (string, []string) {
	idx := m.graphedIface()
	if idx < 0 {
		return "", []string{colored(m.th.Dim, "no adapters")}
	}
	n := m.snap.Net[idx]
	info := sanitizeText(n.Name)
	if len(m.snap.Net) > 1 {
		info = "‹ " + info + " ›"
	}
	rate := func(v float64) string { return boldNumber(widgets.HumanRate(v)) }
	stats := []stat{
		{"↓ down", colored(widgets.Gradient(m.th.NetDown, 1), rate(n.RxBps))},
		{"↑ up", colored(widgets.Gradient(m.th.NetUp, 1), rate(n.TxBps))},
	}
	session := colored(m.th.Dim, "session ↓ "+widgets.HumanBytes(n.RxTotal)+" ↑ "+widgets.HumanBytes(n.TxTotal))
	down, up := ringValues(m.hist.down[n.Name]), ringValues(m.hist.up[n.Name])
	blocks := []block{
		m.statBlock(0, stats, w),
		{min: 2, want: elastic, prio: 2, render: func(rows int) []string {
			// Mirrored around the middle: download grows up, upload down.
			top := (rows + 1) / 2
			return append(graphLines(down, w, top, 0, m.th.NetDown), graphLinesInverted(up, w, rows-top, 0, m.th.NetUp)...)
		}},
		lineBlock(1, session),
	}
	return info, stackBlocks(blocks, h)
}

// focusTimeAxis labels a graph's time span, e.g. "-64s ····· now".
func focusTimeAxis(span time.Duration) string {
	return "-" + spanText(span) + " ····· now"
}

// spanText formats a span compactly: tenths of a second below 10s, whole
// seconds below two minutes, then minutes and seconds.
func spanText(d time.Duration) string {
	switch {
	case d < 10*time.Second:
		return strconv.FormatFloat(math.Round(d.Seconds()*10)/10, 'f', -1, 64) + "s"
	case d < 2*time.Minute:
		return strconv.Itoa(int(math.Round(d.Seconds()))) + "s"
	default:
		s := int(math.Round(d.Seconds()))
		return fmt.Sprintf("%dm%02ds", s/60, s%60)
	}
}
