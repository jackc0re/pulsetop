package ui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/jackc0re/pulsetop/internal/ui/widgets"
)

func focusWidth(w, h int) int {
	if w < MinWidth || h < MinHeight {
		return 0
	}
	if w < 100 {
		return w - 4
	}
	return w - 2*(w*7/100)
}

type focusRows struct {
	digits, info, strip, graph int
	identity, guides, airy     bool
}

// focusBudget reserves four drawable graph rows before assigning optional rows.
func focusBudget(w, h int, gpu bool) focusRows {
	b := focusRows{digits: widgets.BigDigitsRows, identity: true, strip: 3, info: 2, guides: h >= 15, airy: h >= 36}
	heroW := w
	if gpu {
		heroW = (w - 2) / 2
	}
	switch {
	case heroW < widgets.BigDigitsCompactWidth("100%") || h < 16:
		b.digits = 1
	case heroW < widgets.BigDigitsWidth("100%") || h < 32:
		b.digits = widgets.BigDigitsCompactRows
	}
	// Header, hero labels, two graph labels, axis, footer.
	b.graph = h - 6 - b.digits - 1 - (b.strip + 1) - b.info
	if b.guides {
		b.graph--
		if gpu {
			b.graph--
		}
	}
	if b.airy {
		b.graph -= 4
	}
	if b.graph < 4 {
		b.identity = false
		b.graph++
	}
	if b.graph < 4 {
		b.strip--
		b.graph++
	}
	if b.graph < 4 {
		b.graph += b.strip + 1
		b.strip = 0
	}
	if b.graph < 4 {
		drop := min(b.info, 4-b.graph)
		b.info -= drop
		b.graph += drop
	}
	if b.graph < 4 && b.digits > 1 {
		b.graph += b.digits - 1
		b.digits = 1
	}
	return b
}

func (m *Model) focusRows(w, h int) []string {
	cw := focusWidth(w, h)
	gpu := len(m.snap.GPUs) > 0
	b := focusBudget(cw, h, gpu)
	rows := make([]string, 0, h)
	title := colored(m.th.Text, "pulsetop")
	if m.version != "" {
		title += colored(m.th.Dim, " v"+sanitizeText(m.version))
	}
	status := colored(m.th.Accent2, "●") + colored(m.th.Dim, " "+humanInterval(m.interval)+separator+"theme "+m.th.Name)
	rows = append(rows, splitLine(title, status, cw))
	gap := func() {
		if b.airy {
			rows = append(rows, "")
		}
	}
	gap()
	cpuHistory := ringValues(m.hist.cpu)
	rows = append(rows, m.focusHero(cw, b, cpuHistory)...)
	gap()
	rows = append(rows, m.focusGraph(cw, b, cpuHistory)...)
	gap()
	if b.info > 0 {
		rows = append(rows, m.focusInfo(cw)[:b.info]...)
	}
	if b.strip > 0 {
		rows = append(rows, axis(cw, m.th.Border))
		rows = append(rows, m.focusStrip(cw, b.strip)...)
	}
	gap()
	margin := strings.Repeat(" ", (w-cw)/2)
	for i, row := range rows {
		rows[i] = margin + fit(row, cw) + margin
	}
	hints := strings.Join([]string{
		m.keyHint("q", "quit"), m.keyHint("m", "mode"), m.keyHint("t", "theme"),
		m.keyHint("+ -", "refresh "+humanInterval(m.interval)), m.keyHint("?", "help"),
	}, colored(m.th.Dim, separator))
	footer := center(hints, w)
	if err := m.errorsLine(); err != "" {
		// Prefer a readable error even when it needs the space at the margins.
		footer = splitLine(hints, colored(m.th.Dim, truncate(err, max(1, w/2))), w)
	}
	return append(rows, footer)
}

func (m *Model) focusHero(w int, b focusRows, history []float64) []string {
	cpu := m.snap.CPU
	var temp, peak string
	if temps := m.cpuTemps(); len(temps) > 0 {
		temp = m.temperature(temps[0].Label, temps[0].Celsius, 1)
	}
	if p, _, ok := historyStats(history, w); ok {
		peak = "peak " + percent(p)
	}
	left := append(digits(cpu.TotalPct, m.th.Accent, b.digits), joinParts("cpu", cpuClock(cpu), temp, peak))
	if b.identity {
		left = append(left, colored(m.th.Dim, cpuIdentity(cpu)))
	}
	if len(m.snap.GPUs) == 0 {
		for i := range left {
			left[i] = center(left[i], w)
		}
		return left
	}

	g := m.snap.GPUs[0]
	var clock, gtemp, power, vram, fan, more string
	if g.ClockCoreMHz > 0 {
		clock = fmt.Sprintf("%.0f MHz", g.ClockCoreMHz)
	}
	if g.HasTemp {
		gtemp = m.temperature("", g.TempC, 0)
	}
	if g.HasPower {
		power = fmt.Sprintf("%.0fW", g.PowerW)
		if g.PowerLimitW > 0 {
			power = fmt.Sprintf("%.0f/%.0fW", g.PowerW, g.PowerLimitW)
		}
	}
	if g.MemTotal > 0 {
		vram = "vram " + capacity(g.MemUsed, g.MemTotal)
	}
	if g.HasFan {
		fan = "fan " + percent(g.FanPct)
	}
	if n := len(m.snap.GPUs) - 1; n > 0 {
		more = fmt.Sprintf("+%d gpu", n)
	}
	details := joinParts("gpu", clock, gtemp, power)
	if !b.identity && more != "" {
		details = joinParts(details, colored(m.th.Dim, more))
	}
	right := append(digits(g.UtilPct, m.th.Accent2, b.digits), details)
	if b.identity {
		right = append(right, colored(m.th.Dim, joinParts(gpuName(g), vram, fan, more)))
	}
	lw := (w - 2) / 2
	for i, line := range left {
		left[i] = center(line, lw) + "  " + center(right[i], w-lw-2)
	}
	return left
}

// focusTimeAxis labels a graph's time span, e.g. "-64s ····· now ▏".
func focusTimeAxis(span time.Duration) string {
	return "-" + spanText(span) + " ····· now ▏"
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

// graphSpan is the time a graph w cells wide shows (two samples per cell).
func (m *Model) graphSpan(w int) time.Duration { return m.hist.span(2*w, m.interval) }

func (m *Model) focusGraph(w int, b focusRows, cpu []float64) []string {
	rows := make([]string, 0, b.graph+5)
	label := func(s string) string { return colored(m.th.Dim, s) }
	rows = append(rows, splitLine(label("cpu ↑"), label("100%"), w))
	guide := colored(m.th.Dim, strings.Repeat("· ", w/2)+strings.Repeat("·", w%2))
	if b.guides {
		rows = append(rows, guide)
	}
	if len(m.snap.GPUs) == 0 {
		rows = append(rows, graphLines(cpu, w, b.graph, 100, m.th.CPU)...)
		return append(rows, axis(w, m.th.Border), splitLine("", label(focusTimeAxis(m.graphSpan(w))), w))
	}
	up := (b.graph + 1) / 2
	rows = append(rows, graphLines(cpu, w, up, 100, m.th.CPU)...)
	rows = append(rows, axis(w, m.th.Border))
	gpu := m.hist.gpus[keyOf(m.snap.GPUs[0])]
	rows = append(rows, graphLinesInverted(ringValues(gpu.util), w, b.graph-up, 100, m.th.GPU)...)
	if b.guides {
		rows = append(rows, guide)
	}
	return append(rows, splitLine(label("gpu ↓"), label(focusTimeAxis(m.graphSpan(w))), w))
}

func (m *Model) focusInfo(w int) []string {
	if len(m.snap.GPUs) == 0 {
		top, cores := m.focusCPUInfo(w)
		return []string{ellipsis(top, w), cores}
	}
	lw := (w - 2) / 2
	rw := w - lw - 2
	cpuTop, cores := m.focusCPUInfo(lw)
	gpuTop, vram := m.focusGPUInfo(rw)
	return []string{
		fit(ellipsis(cpuTop, lw), lw) + "  " + fit(ellipsis(gpuTop, rw), rw),
		fit(cores, lw) + "  " + fit(vram, rw),
	}
}

func (m *Model) focusCPUInfo(w int) (top, cores string) {
	top = colored(m.th.Dim, "top …")
	if ps := m.snap.Procs.CPU; len(ps) > 0 {
		top = "top " + procCPU(ps[0])
		if ps[0].Threads > 0 {
			top = joinParts(top, fmt.Sprintf("%d thr", ps[0].Threads))
		}
		if len(ps) > 1 {
			top = joinParts(top, "next "+procCPU(ps[1]))
		}
	}
	values := m.snap.CPU.PerCorePct
	if len(values) > 0 {
		n := min(len(values), max(1, w-width("cores …")))
		cores = "cores " + widgets.Sparkline(values[:n], n, 100, m.th.Temp)
		if n < len(values) {
			cores += colored(m.th.Dim, "…")
		}
	}
	if temps := m.cpuTemps(); len(temps) > 1 {
		for _, t := range temps[1:] {
			part := joinParts(cores, colored(m.th.Dim, temperatureText(t.Label, t.Celsius, 1)))
			if width(part) <= w {
				cores = part
			}
		}
	}
	return top, cores
}

func (m *Model) focusGPUInfo(w int) (top, vram string) {
	top = colored(m.th.Dim, "top …")
	if ps := m.snap.Procs.GPU; len(ps) > 0 {
		top = joinParts("top "+procGPU(ps[0]), gpuProcDetails(ps[0]))
		if len(ps) > 1 {
			top = joinParts(top, "next "+procGPU(ps[1]))
		}
	}
	if g := m.snap.GPUs[0]; g.MemTotal > 0 {
		pct := vramPercent(g)
		text := percent(pct)
		meterW := min(16, w-width("vram  "+text))
		if meterW > 0 {
			text = widgets.BlockMeter(meterW, pct, m.th.VRAM, m.th) + " " + text
		}
		vram = "vram " + text
	}
	return top, vram
}

func (m *Model) focusStrip(w, n int) []string {
	gap := 2
	left := (w - 2*gap) / 3
	right := w - 2*gap - 2*left
	mem := m.snap.Mem
	memLines := [3]string{colored(m.th.Dim, "mem …")}
	if mem.Total > 0 {
		memLines[0] = "mem " + percent(mem.UsedPct) + " " + capacity(mem.Used, mem.Total)
		memLines[1] = widgets.Sparkline(ringValues(m.hist.mem), left, 100, m.th.Mem)
		memLines[2] = colored(m.th.Dim, swapAvailable(mem))
	}
	diskLines := m.focusDisk(left)
	netLines := m.focusNet(right)
	rows := make([]string, n)
	for i := range rows {
		rows[i] = fit(memLines[i], left) + "  " + fit(diskLines[i], left) + "  " + fit(netLines[i], right)
	}
	return rows
}

func (m *Model) focusDisk(w int) [3]string {
	disks := m.snap.Disks
	primary := -1
	for i, d := range disks {
		if strings.EqualFold(d.Mount, "C:") || d.Mount == "/" {
			primary = i
			break
		}
		if primary < 0 || d.UsedPct > disks[primary].UsedPct {
			primary = i
		}
	}
	label := "disk"
	var others []string
	if primary >= 0 {
		d := disks[primary]
		label += " " + sanitizeText(d.Mount) + " " + percent(d.UsedPct)
		for i, d := range disks {
			if i != primary {
				others = append(others, strings.TrimSuffix(sanitizeText(d.Mount), ":")+" "+percent(d.UsedPct))
			}
		}
	}
	if _, failed := m.snap.Errors["diskio"]; !failed {
		rate := widgets.HumanRate(m.snap.DiskIO.ReadBps)
		if head := joinParts(label, "read "+rate); width(head) <= w {
			label = head
		} else {
			label = joinParts(label, "r "+rate)
		}
	}
	return [3]string{
		label,
		widgets.Sparkline(ringValues(m.hist.diskIO), w, 0, m.th.Disk),
		colored(m.th.Dim, ellipsis(strings.Join(others, separator), w)),
	}
}

func (m *Model) focusNet(w int) [3]string {
	idx := m.graphedIface()
	if idx < 0 {
		return [3]string{colored(m.th.Dim, "net …")}
	}
	n := m.snap.Net[idx]
	rates := "net " + netRates(n)
	if width(rates) > w {
		rates = "net ↓" + compactRate(n.RxBps) + " ↑" + compactRate(n.TxBps)
	}
	session := "↓ " + widgets.HumanBytes(n.RxTotal) + " ↑ " + widgets.HumanBytes(n.TxTotal)
	full := joinParts(sanitizeText(n.Name), "session "+session)
	if width(full) > w {
		full = joinParts(sanitizeText(n.Name), session)
	}
	return [3]string{
		rates,
		widgets.Sparkline(ringValues(m.hist.down[n.Name]), w, 0, m.th.NetDown),
		colored(m.th.Dim, full),
	}
}
