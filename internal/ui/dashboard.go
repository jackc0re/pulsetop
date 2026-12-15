package ui

import (
	"fmt"
	"image/color"
	"math"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/jackc0re/pulsetop/internal/ui/widgets"
)

func (m *Model) dashboardRows(w, h int) []string {
	l := m.lay
	if l.Width != w || l.Height != h {
		l = layout(w, h, m.visiblePanels())
	}
	type panelRows struct {
		rect  Rect
		lines []string
	}
	panels := make([]panelRows, 0, len(l.Panels))
	for p, r := range l.Panels {
		panels = append(panels, panelRows{r, m.dashboardPanel(p, r)})
	}
	slices.SortFunc(panels, func(a, b panelRows) int { return a.rect.X - b.rect.X })
	rows := make([]string, h)
	for y := range rows[:h-footerRows] {
		var row strings.Builder
		x := 0
		for _, panel := range panels {
			r := panel.rect
			if y < r.Y || y >= r.Y+r.H {
				continue
			}
			row.WriteString(strings.Repeat(" ", r.X-x))
			row.WriteString(panel.lines[y-r.Y])
			x = r.X + r.W
		}
		row.WriteString(strings.Repeat(" ", w-x))
		rows[y] = row.String()
	}
	rows[h-footerRows] = m.dashboardFooter(w)
	return rows
}

func (m *Model) dashboardFooter(w int) string {
	hints := strings.Join([]string{
		m.keyHint("q", "quit"), m.keyHint("m", "mode"), m.keyHint("t", "theme"),
		m.keyHint("+ -", "refresh"), m.keyHint("1-5", "panels"), m.keyHint("h", "help"),
	}, colored(m.th.Dim, separator))
	status := colored(m.th.Dim, "theme "+m.th.Name+separator+humanInterval(m.interval))
	if err := m.errorsLine(); err != "" {
		budget := w - width(status) - 1
		if width(hints)+len(separator)+8 > budget {
			hints = strings.Join([]string{m.keyHint("q", "quit"), m.keyHint("m", "mode"), m.keyHint("h", "help")}, separator)
		}
		hints = joinParts(hints, colored(m.th.Dim, err))
	}
	return splitLine(hints, status, w)
}

func (m *Model) dashboardPanel(p Panel, r Rect) []string {
	inner := r.Inner()
	if inner.W <= 0 || inner.H <= 0 {
		return blankLines(r.W, r.H)
	}
	w, h := inner.W, inner.H
	title, info := p.Title(), ""
	var lines []string
	switch p {
	case PanelCPU:
		if identity := cpuIdentity(m.snap.CPU); identity != "" {
			title += "  " + identity
		}
		info, lines = m.cpuContent(w, h)
	case PanelGPU:
		info, lines = m.gpuContent(w, h)
		if len(m.snap.GPUs) == 1 {
			title += "  " + gpuName(m.snap.GPUs[0])
		}
	case PanelMem:
		info, lines = m.memContent(w, h)
	case PanelNet:
		lines = m.netContent(w, h)
	case PanelDisks:
		info, lines = m.disksContent(w, h)
	}
	// Keep the panel name visible when a long reading competes for the border.
	info = truncate(info, max(0, w-width(p.Title())-5))
	box := widgets.BoxWithInfo(title, info, strings.Join(lines, "\n"), r.W, r.H, m.th)
	return strings.Split(box, "\n")
}

func (m *Model) cpuContent(w, h int) (string, []string) {
	cpu := m.snap.CPU
	values := ringValues(m.hist.cpu)
	var stats [6]string
	for i, t := range m.cpuTemps() {
		if i >= 3 {
			break
		}
		stats[i] = m.temperature(t.Label, t.Celsius, 0)
	}
	if stats[0] == "" {
		stats[0] = colored(m.th.Dim, "temp n/a")
	}
	if peak, avg, ok := historyStats(values, w); ok {
		stats[3] = "peak " + percent(peak)
		stats[4] = "avg " + percent(avg)
	}
	if p := m.snap.Procs; p.Total > 0 || !p.Sampled.IsZero() {
		stats[5] = fmt.Sprintf("procs %d", p.Total)
	}
	lines := dashboardReadout("total", cpu.TotalPct, m.th.Accent, stats, w, h)
	free := h - len(lines)
	extra := max(0, free-2)
	cols := min(12, max(1, (w+1)/5))
	coreRows := min(extra, (len(cpu.PerCorePct)+cols-1)/cols)
	procs := m.cpuProcRows(w, extra-coreRows)
	lines = append(lines, graphLines(values, w, free-coreRows-len(procs), 100, m.th.CPU)...)
	lines = append(lines, m.coreTiles(cpu.PerCorePct, cols, coreRows)...)
	return cpuClock(cpu), append(lines, procs...)
}

// dashboardReadout uses three digit rows when there is room for the graph and
// details. The six stats are arranged with three columns next to the readout.
func dashboardReadout(label string, pct float64, accent color.Color, stats [6]string, w, h int) []string {
	digitW := digitsWidth(pct)
	statW := w - digitW - 2
	if h < 8 || statW < 24 {
		fields := []string{label + " " + colored(accent, bold(percent(pct)))}
		fields = append(fields, stats[:]...)
		return []string{joinParts(fields...)}
	}
	lines := digits(pct, accent, widgets.DigitRows)
	cols, remainder := statW/3, statW%3
	for row := range 2 {
		lines[row] += "  "
		for col := range 3 {
			n := cols
			if col < remainder {
				n++
			}
			if col < 2 {
				n--
			}
			lines[row] += fit(stats[row*3+col], n)
			if col < 2 {
				lines[row] += " "
			}
		}
	}
	return lines
}

func (m *Model) coreTiles(values []float64, cols, rows int) []string {
	lines := make([]string, 0, rows)
	for start := 0; start < len(values) && len(lines) < rows; start += cols {
		var row strings.Builder
		for i, value := range values[start:min(start+cols, len(values))] {
			if i > 0 {
				row.WriteByte(' ')
			}
			if value < 0 || math.IsNaN(value) {
				row.WriteString("   –")
				continue
			}
			c := widgets.HeatColor(m.th, value/100)
			if c == nil {
				row.WriteString(widgets.Percent(value))
				continue
			}
			if bg, ok := c.(ansi.BasicColor); ok {
				fg := ansi.Black
				if bg < ansi.BrightBlack {
					fg = ansi.BrightWhite
				}
				style := ansi.NewStyle().ForegroundColor(fg).BackgroundColor(bg)
				row.WriteString(style.String())
				row.WriteString(widgets.Percent(value))
				row.WriteString(resetStyle)
				continue
			}
			r, g, b, _ := c.RGBA()
			r, g, b = r>>8, g>>8, b>>8
			fg := 30
			if 299*r+587*g+114*b < 128000 {
				fg = 97
			}
			// One SGR carries both colors so the help overlay can reopen it.
			fmt.Fprintf(&row, "\x1b[%d;48;2;%d;%d;%dm%s%s", fg, r, g, b, widgets.Percent(value), resetStyle)
		}
		lines = append(lines, row.String())
	}
	return lines
}

func (m *Model) cpuProcRows(w, room int) []string {
	ps, sortBy := m.cpuProcesses()
	if len(ps) == 0 && room > 0 {
		return []string{colored(m.th.Dim, "top …")}
	}
	var rows []string
	for i, p := range ps[:min(len(ps), room, 3)] {
		label := procCPU(p)
		if i == 0 {
			label = "top " + sortBy + " " + label
		} else {
			label = "    " + label
		}
		rows = append(rows, splitLine(label, widgets.HumanBytes(p.MemBytes), w))
	}
	return rows
}

func (m *Model) gpuContent(w, h int) (info string, lines []string) {
	gpus := m.snap.GPUs
	visible := min(len(gpus), h)
	if visible == 0 {
		return "", nil
	}
	info = gpuClock(gpus[0])
	if visible > 1 {
		info = fmt.Sprintf("%d GPUs", len(gpus))
	}
	weights := make([]float64, visible)
	for i := range weights {
		weights[i] = 1
	}
	for i, budget := range distribute(h, weights) {
		lines = append(lines, m.gpuSection(i, w, budget, len(gpus) > 1)...)
	}
	return info, lines
}

func (m *Model) gpuSection(i, w, h int, multi bool) []string {
	g := m.snap.GPUs[i]
	var prefix []string
	if multi && h > 1 {
		prefix = append(prefix, splitLine(colored(m.th.Title, gpuName(g)), gpuClock(g), w))
		h--
	}
	var stats [6]string
	if g.HasTemp {
		stats[0] = m.temperature("temp", g.TempC, 0)
	}
	if hot, ok := m.hotSpot(); ok {
		stats[1] = m.temperature("hot", hot, 0)
	}
	if g.HasFan {
		stats[2] = "fan " + percent(g.FanPct)
	}
	if g.HasPower {
		stats[3] = fmt.Sprintf("pwr %.0fW", g.PowerW)
	}
	if g.PowerLimitW > 0 {
		stats[4] = fmt.Sprintf("lim %.0fW", g.PowerLimitW)
	}
	if g.MemTotal > 0 {
		stats[5] = "vram " + percent(vramPercent(g))
	}
	lines := append(prefix, dashboardReadout("util", g.UtilPct, m.th.Accent2, stats, w, h)...)
	free := h - (len(lines) - len(prefix))
	extra := max(0, free-3)
	series := m.hist.gpus[keyOf(g)]
	sparks := ""
	if extra >= 2 && w >= 28 && (g.HasPower || g.HasTemp) {
		sparks = m.gpuSparks(series, w, g.PowerLimitW, g.HasPower, g.HasTemp)
		extra--
		free--
	}
	// The process collector reports machine-wide GPU activity.
	var procs []string
	if i == 0 {
		procs = m.gpuProcRows(w, extra)
	}
	lines = append(lines, m.dashboardMirror(
		plot{ringValues(series.util), 100, m.th.GPU},
		plot{ringValues(series.vram), 100, m.th.VRAM}, w, free-len(procs))...)
	if sparks != "" {
		lines = append(lines, sparks)
	}
	return append(lines, procs...)
}

func (m *Model) gpuSparks(h gpuHistory, w int, powerLimit float64, power, temp bool) string {
	powerLine := func(n int) string {
		return "power " + widgets.Sparkline(ringValues(h.power), n-6, powerLimit, m.th.GPU)
	}
	tempLine := func(n int) string {
		return "temp " + widgets.Sparkline(ringValues(h.temp), n-5, tempsHigh, m.th.Temp)
	}
	switch {
	case power && temp:
		head := (w - 2) / 2
		return powerLine(head) + "  " + tempLine(w-head-2)
	case power:
		return powerLine(w)
	default:
		return tempLine(w)
	}
}

func (m *Model) gpuProcRows(w, room int) []string {
	ps, sortBy := m.gpuProcesses()
	if len(ps) == 0 && room > 0 {
		return []string{colored(m.th.Dim, "top …")}
	}
	var rows []string
	for i, p := range ps[:min(len(ps), room, 3)] {
		label := procGPU(p)
		if i == 0 {
			label = "top " + sortBy + " " + label
		} else {
			label = "    " + label
		}
		rows = append(rows, splitLine(label, truncate(gpuProcDetails(p, m.sortGPUByVRAM), w/2), w))
	}
	return rows
}

type plot struct {
	values []float64
	limit  float64
	colors []color.Color
}

func (m *Model) dashboardMirror(upper, lower plot, w, h int) []string {
	if h < 2 {
		return graphLines(upper.values, w, h, upper.limit, upper.colors)
	}
	axisRows := 0
	if h > 2 {
		axisRows = 1
	}
	above := (h - axisRows + 1) / 2
	lines := graphLines(upper.values, w, above, upper.limit, upper.colors)
	if axisRows > 0 {
		lines = append(lines, axis(w, m.th.Border))
	}
	return append(lines, graphLinesInverted(lower.values, w, h-axisRows-above, lower.limit, lower.colors)...)
}

func (m *Model) memContent(w, h int) (string, []string) {
	mem := m.snap.Mem
	if mem.Total == 0 {
		return "", []string{colored(m.th.Dim, "mem …")}
	}
	info := percent(mem.UsedPct)
	if sizes := info + " " + capacity(mem.Used, mem.Total); width(sizes) <= w-width("mem")-5 {
		info = sizes
	}
	lines := []string{colored(m.th.Dim, swapAvailable(mem))}
	return info, append(lines, graphLines(ringValues(m.hist.mem), w, h-1, 100, m.th.Mem)...)
}

func (m *Model) disksContent(w, h int) (string, []string) {
	info := ""
	if _, failed := m.snap.Errors["diskio"]; !failed {
		r, wr := m.snap.DiskIO.ReadBps, m.snap.DiskIO.WriteBps
		info = "r " + widgets.HumanRate(r) + " w " + widgets.HumanRate(wr)
		if width(info) > w-width("disks")-5 {
			info = "r " + compactRate(r) + " w " + compactRate(wr)
		}
	}
	return info, m.diskRows(w, h)
}

func (m *Model) netContent(w, h int) []string {
	idx := m.graphedIface()
	if idx < 0 {
		return []string{colored(m.th.Dim, "no adapters")}
	}
	n := m.snap.Net[idx]
	lines := []string{joinParts(netRates(n), "top "+sanitizeText(n.Name))}
	return append(lines, m.dashboardMirror(
		plot{ringValues(m.hist.down[n.Name]), 0, m.th.NetDown},
		plot{ringValues(m.hist.up[n.Name]), 0, m.th.NetUp}, w, h-1)...)
}
