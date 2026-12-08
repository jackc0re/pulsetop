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
	content := min(max(5, len(m.snap.Disks)), 8)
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
// want more, again by priority.
type block struct {
	min, want, prio int
	render          func(rows int) []string
}

func stackBlocks(blocks []block, h int) []string {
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
	grow := func(prio int, only bool) {
		for p := 0; p <= 9; p++ {
			if only && p != prio {
				continue
			}
			for i, b := range blocks {
				if size[i] > 0 && b.prio == p && size[i] < b.want && used < h {
					add := min(b.want-size[i], h-used)
					size[i] += add
					used += add
				}
			}
		}
	}
	grow(0, true)
	gaps := kept > 1 && used+kept-1 <= h
	if gaps {
		used += kept - 1
	}
	grow(0, false)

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

// elastic is the "as much as there is" size of a history graph.
const elastic = 1 << 10

func (m *Model) focusCPU(w, h int) []string {
	cpu := m.snap.CPU
	history := ringValues(m.hist.cpu)
	var peak string
	if p, avg, ok := historyStats(history, w); ok {
		peak = "peak " + percent(p) + separator + "avg " + percent(avg)
	}
	var stats []stat
	if clock := cpuClock(cpu); clock != "" {
		stats = append(stats, stat{"clock", boldNumber(clock)})
	}
	temps := m.cpuTemps()
	if len(temps) > 0 {
		stats = append(stats, stat{"temp " + sanitizeText(temps[0].Label), m.temperature("", temps[0].Celsius, 1)})
	}
	if len(temps) > 1 {
		var labels, values []string
		for _, t := range temps[1:min(len(temps), 4)] {
			labels = append(labels, sanitizeText(t.Label))
			values = append(values, m.temperature("", t.Celsius, 1))
		}
		stats = append(stats, stat{strings.Join(labels, separator), strings.Join(values, colored(m.th.Dim, separator))})
	}
	blocks := []block{
		m.heroBlock(cpu.TotalPct, m.th.Accent, m.th.CPU, peak, w),
		m.statBlock(3, stats, w),
		m.historyBlock(history, m.th.CPU, w),
		m.coresBlock(cpu.PerCorePct, w),
		m.procBlock(m.cpuProcTable(w)),
	}
	return stackBlocks(blocks, h)
}

func (m *Model) focusGPU(g metrics.GPU, w, h int) []string {
	series := m.hist.gpus[keyOf(g)]
	history := ringValues(series.util)
	var peak string
	if p, _, ok := historyStats(history, w); ok {
		peak = "peak " + percent(p)
	}
	var stats []stat
	switch {
	case g.ClockCoreMHz > 0 && g.ClockMemMHz > 0:
		stats = append(stats, stat{"clock core · mem", bold(fmt.Sprintf("%.0f", g.ClockCoreMHz)) + fmt.Sprintf(" · %.0f MHz", g.ClockMemMHz)})
	case g.ClockCoreMHz > 0:
		stats = append(stats, stat{"clock", bold(fmt.Sprintf("%.0f", g.ClockCoreMHz)) + " MHz"})
	}
	if g.HasTemp {
		label, value := "temp", m.temperature("", g.TempC, 0)
		if hot, ok := m.hotSpot(); ok {
			label += " · hot spot"
			value += colored(m.th.Dim, separator) + m.temperature("", hot, 0)
		}
		stats = append(stats, stat{label, value})
	}
	if g.HasPower {
		value := bold(fmt.Sprintf("%.0f", g.PowerW)) + " W"
		if g.PowerLimitW > 0 {
			value = bold(fmt.Sprintf("%.0f", g.PowerW)) + fmt.Sprintf(" / %.0f W", g.PowerLimitW)
		}
		stats = append(stats, stat{"power", value})
	}
	blocks := []block{
		m.heroBlock(g.UtilPct, m.th.Accent2, m.th.GPU, peak, w),
		m.vramBlock(g, w),
		m.statBlock(3, stats, w),
		m.historyBlock(history, m.th.GPU, w),
		m.procBlock(m.gpuProcTable(w)),
	}
	return stackBlocks(blocks, h)
}

// heroBlock is the load headline: a big number with a bar beside it, or one
// line when there is no room for the big number.
func (m *Model) heroBlock(pct float64, accent color.Color, grad []color.Color, note string, w int) block {
	return block{min: 1, want: widgets.DigitRows, prio: 0, render: func(rows int) []string {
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
		return lineBlock(1, colored(m.th.Dim, "vram ")+value+colored(m.th.Dim, " "+percent(pct)))
	}
	return lineBlock(1,
		fit(colored(m.th.Dim, "vram"), lw)+"  "+splitLine(colored(m.th.Dim, percent(pct)+" used"), colored(m.th.Dim, gbText(free)+" free"), bw),
		fit(value, lw)+"  "+widgets.LineMeter(bw, pct, m.th.VRAM, m.th),
	)
}

// gbPair writes used and total sharing one unit: "2.9 / 8.0 GB", with the
// used amount bold.
func gbPair(used, total uint64) string {
	const gib = 1 << 30
	if total < gib {
		return bold(widgets.HumanBytes(used)) + " / " + widgets.HumanBytes(total)
	}
	return bold(fmt.Sprintf("%.1f", float64(used)/gib)) + fmt.Sprintf(" / %.1f GB", float64(total)/gib)
}

// gbText writes an amount in GB with one decimal, or a shorter unit below 1 GB.
func gbText(n uint64) string {
	const gib = 1 << 30
	if n < gib {
		return widgets.HumanBytes(n)
	}
	return fmt.Sprintf("%.1f GB", float64(n)/gib)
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

// statBlock lays out up to cols readings in equal columns, labels above
// values.
func (m *Model) statBlock(prio int, stats []stat, w int) block {
	if len(stats) == 0 {
		return block{}
	}
	cols := len(stats)
	for cols > 1 && w/cols < 14 {
		cols--
	}
	stats = stats[:cols]
	colW := w / cols
	var labels, values strings.Builder
	for i, s := range stats {
		cw := colW
		if i == cols-1 {
			cw = w - colW*(cols-1)
		}
		labels.WriteString(fit(colored(m.th.Dim, ellipsis(s.label, cw-1)), cw))
		values.WriteString(fit(s.value, cw))
	}
	return lineBlock(prio, labels.String(), values.String())
}

// historyBlock is a labeled block graph that takes the rows nobody else wants.
// It draws one sample per cell.
func (m *Model) historyBlock(values []float64, grad []color.Color, w int) block {
	return block{min: 2, want: elastic, prio: 2, render: func(rows int) []string {
		span := m.hist.span(w, m.interval)
		label := splitLine(colored(m.th.Dim, "history"), colored(m.th.Dim, focusTimeAxis(span)), w)
		graph := strings.Split(widgets.BlockGraph(values, w, rows-1, 100, grad), "\n")
		return append([]string{label}, graph...)
	}}
}

// coresBlock shows the load of every logical core as a number, colored by
// how busy it is.
func (m *Model) coresBlock(values []float64, w int) block {
	const cellW = 4
	n := len(values)
	if n == 0 || w < 2*cellW {
		return block{}
	}
	cols := min(n, w/cellW)
	rows := (n + cols - 1) / cols
	cols = (n + rows - 1) / rows // balance the rows
	lines := []string{splitLine(colored(m.th.Dim, "cores"), colored(m.th.Dim, fmt.Sprintf("%d threads", n)), w)}
	for start := 0; start < n; start += cols {
		var row strings.Builder
		for _, v := range values[start:min(start+cols, n)] {
			if math.IsNaN(v) || v < 0 {
				row.WriteString(colored(m.th.Dim, "   –"))
				continue
			}
			text := padLeft(strconv.Itoa(int(math.Round(min(v, 100)))), cellW)
			c := widgets.HeatColor(m.th, v/100)
			if v < 10 {
				c = m.th.Dim
			}
			row.WriteString(colored(c, text))
		}
		lines = append(lines, row.String())
	}
	return lineBlock(4, lines...)
}

// procBlock shows a header and the busiest processes: at least two, up to
// eight.
func (m *Model) procBlock(lines []string) block {
	if len(lines) == 0 {
		return block{}
	}
	want := len(lines)
	return block{min: min(3, want), want: min(9, want), prio: 1, render: func(int) []string { return lines }}
}

// column is one column of a process table.
type column struct {
	title string
	w     int
}

// table renders a header and rows; the first column takes the width the
// others leave, and columns that do not fit are dropped from the right.
func (m *Model) table(cols []column, rows [][]string, colors []color.Color, w int) []string {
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
	}
	out := []string{line(titles, true)}
	for _, r := range rows {
		out = append(out, line(r, false))
	}
	return out
}

func (m *Model) cpuProcTable(w int) []string {
	ps := m.snap.Procs.CPU
	if len(ps) == 0 {
		return []string{colored(m.th.Dim, "process …")}
	}
	rows := make([][]string, 0, 8)
	for _, p := range ps[:min(len(ps), 8)] {
		thr := ""
		if p.Threads > 0 {
			thr = strconv.Itoa(p.Threads)
		}
		mem := ""
		if p.MemBytes > 0 {
			mem = widgets.HumanBytes(p.MemBytes)
		}
		rows = append(rows, []string{sanitizeText(p.Name), fmt.Sprintf("%.1f%%", p.CPUPct), mem, thr})
	}
	cols := []column{{"process", 0}, {"cpu", 6}, {"mem", 6}, {"thr", 4}}
	return m.table(cols, rows, []color.Color{nil, m.th.Accent, nil, m.th.Dim}, w)
}

func (m *Model) gpuProcTable(w int) []string {
	ps := m.snap.Procs.GPU
	if len(ps) == 0 {
		return []string{colored(m.th.Dim, "process …")}
	}
	rows := make([][]string, 0, 8)
	for _, p := range ps[:min(len(ps), 8)] {
		vram := ""
		if p.VRAMBytes > 0 {
			vram = widgets.HumanBytes(p.VRAMBytes)
		}
		rows = append(rows, []string{sanitizeText(p.Name), percent(p.UtilPct), vram, sanitizeText(p.Engine)})
	}
	cols := []column{{"process", 0}, {"gpu", 4}, {"vram", 6}, {"engine", 8}}
	return m.table(cols, rows, []color.Color{nil, m.th.Accent2, widgets.Gradient(m.th.VRAM, 1), m.th.Dim}, w)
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
	blocks := []block{
		lineBlock(0, colored(widgets.Gradient(m.th.Mem, 1), gbPair(mem.Used, mem.Total)), widgets.LineMeter(w, mem.UsedPct, m.th.Mem, m.th)),
		m.statBlock(1, stats, w),
		{min: 1, want: elastic, prio: 2, render: func(rows int) []string {
			return strings.Split(widgets.BlockGraph(ringValues(m.hist.mem), w, rows, 100, m.th.Mem), "\n")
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
			top := (rows + 1) / 2
			lines := strings.Split(widgets.BlockGraph(down, w, top, 0, m.th.NetDown), "\n")
			return append(lines, strings.Split(widgets.BlockGraph(up, w, rows-top, 0, m.th.NetUp), "\n")...)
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
