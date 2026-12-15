// Package ui renders pulsetop's focus and dashboard layouts from snapshots.
//
// The model renders only when Bubble Tea calls View, which happens after a
// tick, a key press or a resize, so an idle dashboard costs one frame per
// refresh interval and nothing in between.
package ui

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/jackc0re/pulsetop/internal/metrics"
	"github.com/jackc0re/pulsetop/internal/ui/widgets"
)

// Source is the data the dashboard renders. *collect.Hub implements it; tests
// use a fake, so the model never depends on the collectors.
type Source interface {
	// Latest is the newest snapshot. Treat it as read-only.
	Latest() metrics.Snapshot
	// Interval is the current sampling interval.
	Interval() time.Duration
	// SetInterval changes the sampling interval.
	SetInterval(time.Duration)
}

// Options supplies the initial theme and receives live preference changes.
type Options struct {
	Theme   widgets.Theme
	Layout  string // "focus" (default) or "dashboard"
	Version string
	// KeepTerminalColors leaves the terminal's own background and foreground
	// alone. Themes then color only text, which avoids terminals that cannot
	// reset colors on exit (e.g. Windows Terminal before 1.22).
	KeepTerminalColors bool
	OnChange           func(theme string, refresh time.Duration, layout string)
}

type layoutMode string

const (
	focusMode     layoutMode = "focus"
	dashboardMode layoutMode = "dashboard"
)

var themes = widgets.Themes()

// refreshSteps are the intervals "+" and "-" walk through.
var refreshSteps = []time.Duration{
	250 * time.Millisecond,
	500 * time.Millisecond,
	time.Second,
	2 * time.Second,
	5 * time.Second,
}

// tickMsg is the model's own refresh tick. id names the tick generation, so a
// tick left over from before a refresh-rate change is ignored.
type tickMsg struct{ id int }

// Model is the Bubble Tea model of the dashboard.
type Model struct {
	src      Source
	th       widgets.Theme
	mode     layoutMode
	version  string
	onChange func(theme string, refresh time.Duration, layout string)
	// keepTermColors leaves the terminal background and foreground alone.
	keepTermColors bool

	width, height int
	visible       Panels
	help          bool
	adapter       string // graphed adapter name; "" means the busiest one
	sortCPUByRAM  bool
	sortGPUByVRAM bool

	snap metrics.Snapshot
	hist history
	// lay holds the dashboard panel rectangles.
	lay Layout

	interval time.Duration
	tickID   int

	// frameCache is the last rendered frame; View is called after every Update
	// but the frame only changes when the data, the size or the model state do.
	frameCache  string
	frameValid  bool
	frameBuilds int // rebuilds, for tests
}

// New returns a focus model fed by src.
func New(src Source) *Model {
	return NewWithOptions(src, Options{})
}

// NewWithOptions returns a model with caller-supplied preferences.
func NewWithOptions(src Source, opts Options) *Model {
	if opts.Theme.Name == "" {
		opts.Theme = widgets.DefaultTheme()
	}
	m := &Model{
		src:            src,
		th:             opts.Theme,
		mode:           focusMode,
		version:        opts.Version,
		onChange:       opts.OnChange,
		keepTermColors: opts.KeepTerminalColors,
		visible:        AllPanels(),
		snap:           src.Latest(),
		interval:       src.Interval(),
	}
	if opts.Layout == string(dashboardMode) {
		m.mode = dashboardMode
	}
	if m.interval <= 0 {
		m.interval = time.Second
	}
	m.hist.init(minHistory)
	m.relayout()
	return m
}

// Init starts the refresh tick.
func (m *Model) Init() tea.Cmd { return m.tick() }

// Update handles ticks, keys and resizes.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.SetSize(msg.Width, msg.Height)
		return m, nil
	case tickMsg:
		if msg.id != m.tickID {
			return m, nil // a tick from before the last refresh-rate change
		}
		m.Refresh()
		return m, m.tick()
	case tea.KeyPressMsg:
		cmd, restart := m.press(msg)
		if restart != nil {
			return m, tea.Batch(cmd, restart)
		}
		return m, cmd
	}
	return m, nil
}

// View renders the active layout on the alternate screen.
func (m *Model) View() tea.View {
	view := tea.NewView(m.frame())
	view.AltScreen = true
	view.WindowTitle = "pulsetop"
	if !m.keepTermColors {
		view.BackgroundColor = m.th.Bg
		view.ForegroundColor = m.th.Text
	}
	return view
}

// SetSize sets the viewport size. Bubble Tea reports it with WindowSizeMsg, and
// -dump sets it explicitly.
func (m *Model) SetSize(w, h int) {
	m.width, m.height = w, h
	m.relayout()
}

// Refresh pulls the newest snapshot. A sample lands in the history rings only
// when the snapshot's time changed, so an unchanged snapshot never stretches
// the graphs.
func (m *Model) Refresh() {
	s := m.src.Latest()
	if s.Time.Equal(m.snap.Time) {
		m.snap = s
		return
	}
	before := m.visiblePanels()
	m.snap = s
	m.push(s)
	if after := m.visiblePanels(); after != before {
		// A GPU came or went, so the gpu panel (and with it the layout and the
		// ring capacity) changed.
		m.relayout()
	}
	m.invalidate()
}

// nanSample marks a series with no fresh value. widgets.Graph draws NaN as an
// empty column, so a stale reading is never replayed as if it were new.
var nanSample = math.NaN()

// push appends one sample per series. Snapshot.Time advances whenever *any*
// collector reports, so a collector that failed would otherwise have yesterday's
// values replayed forever: its series gets an empty sample instead.
func (m *Model) push(s metrics.Snapshot) {
	failed := func(collector string) bool {
		_, bad := s.Errors[collector]
		return bad
	}
	m.hist.times.Push(s.Time)
	switch {
	case failed("cpu"):
		m.hist.cpu.Push(nanSample)
	default:
		m.hist.cpu.Push(s.CPU.TotalPct)
	}
	switch {
	case failed("mem"):
		m.hist.mem.Push(nanSample)
	case s.Mem.Total > 0:
		m.hist.mem.Push(s.Mem.UsedPct)
	}
	netFailed := failed("net")
	gpuFailed := failed("gpu")
	for _, g := range s.GPUs {
		h := m.hist.gpuSeries(keyOf(g))
		h.util.Push(sample(g.UtilPct, !gpuFailed))
		h.vram.Push(sample(vramPercent(g), !gpuFailed && g.MemTotal > 0))
		h.power.Push(sample(g.PowerW, !gpuFailed && g.HasPower))
		h.temp.Push(sample(g.TempC, !gpuFailed && g.HasTemp))
	}
	for _, n := range s.Net {
		rx, tx := n.RxBps, n.TxBps
		if netFailed {
			rx, tx = nanSample, nanSample
		}
		m.hist.downRing(n.Name).Push(rx)
		m.hist.upRing(n.Name).Push(tx)
	}
	m.hist.diskIO.Push(sample(s.DiskIO.ReadBps+s.DiskIO.WriteBps, !failed("diskio")))
	m.hist.prune(s.GPUs, s.Net)
}

func sample(value float64, available bool) float64 {
	if !available {
		return nanSample
	}
	return value
}

// relayout recomputes the layout for the current size and visible panels, sizes
// the history rings after the graphs that layout really draws, and drops the
// cached frame.
func (m *Model) relayout() {
	w, h := m.size()
	if m.mode == dashboardMode {
		m.lay = layout(w, h, m.visiblePanels())
		m.hist.resize(historyCap(m.lay))
	} else {
		m.hist.resize(2 * focusWidth(w, h))
	}
	m.invalidate()
}

// invalidate drops the cached frame; the next View renders it again.
func (m *Model) invalidate() { m.frameValid = false }

// size is the viewport, with a sane default until the first WindowSizeMsg.
func (m *Model) size() (int, int) {
	if m.width <= 0 || m.height <= 0 {
		return 80, 24
	}
	return m.width, m.height
}

// visiblePanels is what the user asked for minus panels with nothing to show.
// Without GPUs the gpu panel is dropped so the others grow into its space.
func (m *Model) visiblePanels() Panels {
	v := m.visible
	if len(m.snap.GPUs) == 0 {
		v &^= panelBit(PanelGPU)
	}
	return v
}

// tick schedules the next refresh, tagged with the current tick generation.
func (m *Model) tick() tea.Cmd {
	id, d := m.tickID, m.interval
	return tea.Tick(d, func(time.Time) tea.Msg { return tickMsg{id: id} })
}

// press handles a key press. restart is the command replacing the pending tick
// when the refresh interval changed.
func (m *Model) press(msg tea.KeyPressMsg) (cmd, restart tea.Cmd) {
	switch key := msg.String(); key {
	case "q", "ctrl+c":
		return tea.Quit, nil
	case "+", "=":
		return nil, m.stepRefresh(-1)
	case "-", "_":
		return nil, m.stepRefresh(1)
	case "t":
		i := slices.IndexFunc(themes, func(t widgets.Theme) bool { return t.Name == m.th.Name })
		m.th = themes[(i+1)%len(themes)]
		m.preferencesChanged()
	case "m":
		if m.mode == focusMode {
			m.mode = dashboardMode
		} else {
			m.mode = focusMode
		}
		m.relayout()
		m.preferencesChanged()
	case "h", "?":
		m.help = !m.help
		m.invalidate()
	case "c":
		m.sortCPUByRAM = !m.sortCPUByRAM
		m.invalidate()
	case "g":
		m.sortGPUByVRAM = !m.sortGPUByVRAM
		m.invalidate()
	case "left", "up":
		m.cycleIface(-1)
	case "right", "down", "n":
		m.cycleIface(1)
	default:
		if m.mode == dashboardMode && len(key) == 1 && key[0] >= '1' && key[0] < '1'+byte(panelCount) {
			m.visible.Toggle(Panel(key[0] - '1'))
			m.relayout()
		}
	}
	return nil, nil
}

// stepRefresh moves one step along refreshSteps: dir < 0 is faster, dir > 0
// slower. It returns the command that replaces the pending tick when the
// interval actually changed.
func (m *Model) stepRefresh(dir int) tea.Cmd {
	next := min(max(nearestStep(m.interval)+dir, 0), len(refreshSteps)-1)
	if refreshSteps[next] == m.interval {
		return nil
	}
	m.interval = refreshSteps[next]
	m.src.SetInterval(m.interval)
	m.preferencesChanged()
	m.tickID++ // the pending tick is stale now
	return m.tick()
}

func (m *Model) preferencesChanged() {
	m.invalidate()
	if m.onChange != nil {
		m.onChange(m.th.Name, m.interval, string(m.mode))
	}
}

// nearestStep is the index in refreshSteps closest to d.
func nearestStep(d time.Duration) int {
	best, bestDiff := 0, time.Duration(math.MaxInt64)
	for i, step := range refreshSteps {
		diff := step - d
		if diff < 0 {
			diff = -diff
		}
		if diff < bestDiff {
			best, bestDiff = i, diff
		}
	}
	return best
}

// frame returns the rendered view, rebuilding it only when the model
// changed: View runs after every Update, including ones that changed nothing.
func (m *Model) frame() string {
	if m.frameValid {
		return m.frameCache
	}
	m.frameBuilds++
	m.frameCache = m.buildFrame()
	m.frameValid = true
	return m.frameCache
}

// buildFrame renders exactly width cells per row, at most height rows.
func (m *Model) buildFrame() string {
	w, h := m.size()
	if w < MinWidth || h < MinHeight {
		return m.tooSmall(w, h)
	}
	var rows []string
	if m.mode == dashboardMode {
		rows = m.dashboardRows(w, h)
	} else {
		rows = m.focusRows(w, h)
	}
	if m.help {
		rows = m.overlayHelp(rows)
	}
	return strings.Join(rows, "\n")
}

func (m *Model) keyHint(key, action string) string {
	return colored(m.th.Text, key) + colored(m.th.Dim, " "+action)
}

// errorsLine lists the collectors that failed, "cpu: <error> · disk: ...".
// Error text is one line: control characters (a multi-line HTTP error, a tab)
// become spaces before the footer truncates it.
func (m *Model) errorsLine() string {
	if len(m.snap.Errors) == 0 {
		return ""
	}
	names := slices.Sorted(maps.Keys(m.snap.Errors))
	parts := make([]string, 0, len(names))
	for _, name := range names {
		parts = append(parts, name+": "+sanitizeText(m.snap.Errors[name]))
	}
	return "! " + strings.Join(parts, " · ")
}

// humanInterval formats a refresh interval the way the footer shows it.
func humanInterval(d time.Duration) string {
	if d%time.Second == 0 {
		return strconv.Itoa(int(d/time.Second)) + "s"
	}
	return strconv.Itoa(int(d/time.Millisecond)) + "ms"
}

// helpLines is the key reference shown by the help overlay.
func (m *Model) helpLines() []string {
	return []string{
		"q, ctrl+c        quit",
		"+, -             refresh faster / slower: 250ms 500ms 1s 2s 5s",
		"1 2 3 4 5        toggle cpu, gpu, mem, net, disks (dashboard)",
		"left, right, n   cycle the graphed network adapter",
		"t                theme " + m.th.Name,
		"m                switch layout (" + string(m.mode) + ")",
		"c                sort CPU processes by CPU / RAM",
		"g                sort GPU processes by utilization / VRAM",
		"h, ?             close this help",
	}
}

// helpBox is the key reference as a box of lines.
func (m *Model) helpBox(w int) []string {
	bw := min(w, 64)
	if bw < 8 {
		return nil
	}
	lines := m.helpLines()
	box := widgets.Box("keys", strings.Join(lines, "\n"), bw, len(lines)+2, m.th)
	return strings.Split(box, "\n")
}

// overlayHelp draws the key reference centred over the frame. Only the box's own
// rectangle is replaced: the panels left and right of it stay visible.
func (m *Model) overlayHelp(rows []string) []string {
	if len(rows) == 0 {
		return rows
	}
	box := m.helpBox(width(rows[0]))
	if len(box) == 0 {
		return rows
	}
	x := max(0, (width(rows[0])-width(box[0]))/2)
	y := max(0, (len(rows)-len(box))/2)
	return overlayBox(rows, box, x, y)
}

// overlayBox draws box (rows of equal width) at column x, row y over the frame.
//
// Each covered row is rebuilt as: the frame's cells left of the box, the box
// row, the frame's cells right of the box. Both parts are cut ANSI-aware, and
// because a cut drops the sequence that colored the right part, the color active
// at the cut is written again after the box. A reset sits on both sides of the
// box, so it never inherits the panel's color either.
func overlayBox(rows, box []string, x, y int) []string {
	if len(rows) == 0 || len(box) == 0 {
		return rows
	}
	w := width(rows[0])
	for i, line := range box {
		row := y + i
		if row < 0 || row >= len(rows) {
			continue
		}
		whole := rows[row]
		bw := width(line)
		left := truncate(whole, x)
		right := ansi.TruncateLeft(whole, x+bw, "")
		reopen := activeColor(truncate(whole, x+bw))
		rows[row] = fit(left+resetStyle+line+resetStyle+reopen+right, w)
	}
	return rows
}

// tooSmall is the message shown below MinWidth x MinHeight.
func (m *Model) tooSmall(w, h int) string {
	rows := blankLines(w, h)
	if h <= 0 {
		return ""
	}
	msg := truncate(fmt.Sprintf("terminal too small (%dx%d)", w, h), w)
	left := max(0, (w-width(msg))/2)
	rows[h/2] = fit(strings.Repeat(" ", left)+colored(m.th.Muted, msg), w)
	return strings.Join(rows, "\n")
}
