package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

// fakeSource is a Source the tests drive by hand.
type fakeSource struct {
	snap     metrics.Snapshot
	interval time.Duration
	setCalls []time.Duration
}

func (f *fakeSource) Latest() metrics.Snapshot    { return f.snap }
func (f *fakeSource) Interval() time.Duration     { return f.interval }
func (f *fakeSource) SetInterval(d time.Duration) { f.interval = d; f.setCalls = append(f.setCalls, d) }

// testSnapshot is a realistic snapshot of the target machine: a 24-thread
// Ryzen, an RTX 3070, 64 GB of RAM with a pagefile, three adapters, six volumes
// and LHM temperatures.
func testSnapshot() metrics.Snapshot {
	perCore := make([]float64, 24)
	for i := range perCore {
		perCore[i] = float64((i*17)%100) + 0.5
	}
	disks := []metrics.Disk{
		{Mount: "C:", FSType: "NTFS", Total: 931 << 30, Used: 412 << 30, Free: 519 << 30, UsedPct: 44.3},
		{Mount: "D:", FSType: "NTFS", Total: 1863 << 30, Used: 1400 << 30, Free: 463 << 30, UsedPct: 75.1},
		{Mount: "E:", FSType: "NTFS", Total: 3725 << 30, Used: 900 << 30, Free: 2825 << 30, UsedPct: 24.2},
		{Mount: "F:", FSType: "exFAT", Total: 1863 << 30, Used: 10 << 30, Free: 1853 << 30, UsedPct: 0.5},
		{Mount: "G:", FSType: "NTFS", Total: 931 << 30, Used: 930 << 30, Free: 1 << 30, UsedPct: 99.9},
		{Mount: "H:", FSType: "NTFS", Total: 3725 << 30, Used: 1863 << 30, Free: 1862 << 30, UsedPct: 50.0},
	}
	return metrics.Snapshot{
		Time: time.Date(2026, 12, 6, 21, 30, 0, 0, time.UTC),
		CPU: metrics.CPU{
			Model:         "AMD Ryzen 9 5900X 12-Core Processor",
			PhysicalCores: 12,
			LogicalCores:  24,
			TotalPct:      37.4,
			PerCorePct:    perCore,
			FreqMHz:       4212,
		},
		GPUs: []metrics.GPU{{
			Index: 0, Name: "NVIDIA GeForce RTX 3070",
			UtilPct: 62, MemUtilPct: 31, TempC: 64,
			MemUsed: 3 << 30, MemTotal: 8 << 30,
			PowerW: 128, PowerLimitW: 220,
			ClockCoreMHz: 1920, ClockMemMHz: 7001,
			FanPct: 43, HasTemp: true, HasPower: true, HasFan: true,
		}},
		Mem: metrics.Mem{
			Total: 64 << 30, Used: 24 << 30, Available: 40 << 30, UsedPct: 37.5,
			SwapTotal: 8 << 30, SwapUsed: 2 << 30, SwapPct: 25,
		},
		Net: []metrics.NetIface{
			{Name: "Ethernet", RxBps: 12.3e6, TxBps: 1.2e6, RxTotal: 4 << 30, TxTotal: 812 << 20},
			{Name: "Wi-Fi", RxBps: 250e3, TxBps: 40e3, RxTotal: 900 << 20, TxTotal: 100 << 20},
			{Name: "Tailscale", RxBps: 0, TxBps: 0},
		},
		Disks:  disks,
		DiskIO: metrics.DiskIO{ReadBps: 42e6, WriteBps: 3e6},
		Procs: metrics.Procs{
			Total: 186,
			CPU: []metrics.ProcCPU{
				{Name: "chrome.exe", CPUPct: 14.2, Threads: 38, MemBytes: 890 << 20},
				{Name: "Code.exe", CPUPct: 6.1, MemBytes: 570 << 20},
				{Name: "go.exe", CPUPct: 3.2, MemBytes: 96 << 20},
			},
			GPU: []metrics.ProcGPU{
				{Name: "Cyberpunk2077.exe", UtilPct: 86, Engine: "3D", VRAMBytes: 5 << 30},
				{Name: "dwm.exe", UtilPct: 3, Engine: "3D", VRAMBytes: 128 << 20},
				{Name: "chrome.exe", UtilPct: 1, Engine: "VideoDecode", VRAMBytes: 70 << 20},
			},
		},
		Temps: metrics.Temps{
			Source:    "LibreHardwareMonitor",
			Available: true,
			CPU: []metrics.TempReading{
				{Label: "Tctl", Celsius: 64.8},
				{Label: "CCD1", Celsius: 56.0},
				{Label: "CCD2", Celsius: 47.8},
			},
			GPU: []metrics.TempReading{{Label: "Hot Spot", Celsius: 78, Index: 0}},
		},
	}
}

// noSensorSnapshot is a machine without an NVIDIA GPU and without a working
// LibreHardwareMonitor.
func noSensorSnapshot() metrics.Snapshot {
	s := testSnapshot()
	s.GPUs = nil
	s.Temps = metrics.Temps{Source: "LibreHardwareMonitor", Available: false}
	return s
}

// newTestModel returns a model showing snap, with a few samples of history so
// the graphs have something to draw.
func newTestModel(snap metrics.Snapshot, w, h int) *Model {
	return newTestModelWithLayout(snap, w, h, focusMode)
}

func newDashboardTestModel(snap metrics.Snapshot, w, h int) *Model {
	return newTestModelWithLayout(snap, w, h, dashboardMode)
}

func newTestModelWithLayout(snap metrics.Snapshot, w, h int, mode layoutMode) *Model {
	m := NewWithOptions(&fakeSource{snap: snap, interval: time.Second}, Options{Layout: string(mode)})
	m.SetSize(w, h)
	for range 8 {
		snap.Time = snap.Time.Add(time.Second)
		m.src.(*fakeSource).snap = snap
		m.Refresh()
	}
	return m
}

func TestViewFitsEverySizeAndPanelSet(t *testing.T) {
	snaps := map[string]metrics.Snapshot{
		"full":   testSnapshot(),
		"no gpu": noSensorSnapshot(),
		"zero":   {},
	}
	for name, snap := range snaps {
		for _, size := range testSizes {
			w, h := size[0], size[1]
			for set := Panels(0); set <= AllPanels(); set++ {
				m := newDashboardTestModel(snap, w, h)
				m.visible = set
				m.relayout()
				frame := m.View().Content
				checkFrame(t, name, frame, w, h)
				checkTitles(t, name, m, frame, w, h)
			}
		}
	}
}

// checkFrame asserts the two hard promises of the view: never wider than the
// terminal, never taller.
func checkFrame(t *testing.T, name, frame string, w, h int) {
	t.Helper()
	lines := strings.Split(frame, "\n")
	if len(lines) > h {
		t.Fatalf("%s %dx%d: %d lines", name, w, h, len(lines))
	}
	for i, line := range lines {
		if got := ansi.StringWidth(line); got != w {
			t.Fatalf("%s %dx%d: line %d is %d cells wide: %q", name, w, h, i, got, ansi.Strip(line))
		}
	}
	if len(lines) != h {
		t.Errorf("%s %dx%d: %d lines, want the full height %d", name, w, h, len(lines), h)
	}
}

// checkTitles asserts that every panel the layout places shows its title and
// that the frame sits where the layout says.
func checkTitles(t *testing.T, name string, m *Model, frame string, w, h int) {
	t.Helper()
	lines := strings.Split(frame, "\n")
	plain := ansi.Strip(frame)
	for p, r := range layout(w, h, m.visiblePanels()).Panels {
		if !strings.Contains(plain, p.Title()) {
			t.Errorf("%s %dx%d: title %q missing from the frame", name, w, h, p.Title())
		}
		// The title sits in the top border of the panel.
		if top := ansi.Strip(lines[r.Y]); !strings.Contains(top, p.Title()) {
			t.Errorf("%s %dx%d: %v row %d has no title: %q", name, w, h, p, r.Y, top)
		}
	}
}

// TestViewHidesEmptyGPUPanel checks that a machine without a GPU loses the gpu
// panel and the others grow into its space.
func TestViewHidesEmptyGPUPanel(t *testing.T) {
	m := newDashboardTestModel(noSensorSnapshot(), 120, 40)
	frame := ansi.Strip(m.View().Content)
	if strings.Contains(frame, "gpu") {
		t.Error("no-GPU snapshot still draws a gpu panel")
	}
	if !strings.Contains(frame, "cpu") || !strings.Contains(frame, "net") {
		t.Error("other panels did not survive")
	}
	if _, ok := layout(120, 40, m.visiblePanels()).Panels[PanelGPU]; ok {
		t.Error("layout still places the gpu panel")
	}
}

// TestViewMissingTemps checks the dashboard and focus fallbacks.
func TestViewMissingTemps(t *testing.T) {
	snap := noSensorSnapshot()
	if got := plain(newDashboardTestModel(snap, 200, 60).View().Content); !strings.Contains(got, "temp n/a") {
		t.Errorf("dashboard is missing the temperature status: %s", got)
	}
	if got := plain(newTestModel(snap, 200, 60).View().Content); strings.Contains(got, "Tctl") || strings.Contains(got, "0°") {
		t.Errorf("focus shows an unavailable temperature: %s", got)
	}
}

func TestViewTooSmall(t *testing.T) {
	m := newTestModel(testSnapshot(), 30, 8)
	frame := m.View().Content
	lines := strings.Split(frame, "\n")
	if len(lines) != 8 {
		t.Fatalf("%d lines, want 8", len(lines))
	}
	for i, line := range lines {
		if got := ansi.StringWidth(line); got != 30 {
			t.Fatalf("line %d is %d cells wide, want 30", i, got)
		}
	}
	if !strings.Contains(ansi.Strip(frame), "terminal too small (30x8)") {
		t.Errorf("missing the size hint:\n%s", ansi.Strip(frame))
	}
}

func TestViewHelpOverlay(t *testing.T) {
	m := newTestModel(testSnapshot(), 100, 30)
	before := m.View().Content
	if strings.Contains(ansi.Strip(before), "toggle cpu, gpu") {
		t.Fatal("help is visible before pressing h")
	}
	m.press(keyPress("h"))
	after := m.View().Content
	checkFrame(t, "help", after, 100, 30)
	if !strings.Contains(ansi.Strip(after), "toggle cpu, gpu") {
		t.Errorf("help overlay missing:\n%s", ansi.Strip(after))
	}
	m.press(keyPress("h"))
	if strings.Contains(ansi.Strip(m.View().Content), "toggle cpu, gpu") {
		t.Error("help overlay does not close")
	}
}

func TestViewFooterShowsErrors(t *testing.T) {
	snap := testSnapshot()
	snap.Errors = map[string]string{"lhm": "connection refused"}
	m := newTestModel(snap, 200, 60)
	last := ansi.Strip(strings.Split(m.View().Content, "\n")[59])
	if !strings.Contains(last, "lhm: connection refused") {
		t.Errorf("footer misses the collector error: %q", last)
	}
	if !strings.Contains(last, "1s") {
		t.Errorf("footer misses the refresh interval: %q", last)
	}
}

// TestFrameCacheRebuildsOnlyOnChange guards the frame cache: Bubble Tea calls
// View after every Update, but most Updates do not change what is on screen.
func TestFrameCacheRebuildsOnlyOnChange(t *testing.T) {
	m := newTestModel(testSnapshot(), 120, 40)
	_ = m.View()
	builds := m.frameBuilds

	// Rendering an unchanged model is free.
	_ = m.View()
	_ = m.View()
	if m.frameBuilds != builds {
		t.Fatalf("View rebuilt an unchanged frame %d times", m.frameBuilds-builds)
	}
	// A key that changes nothing on screen is free too.
	pressKey(m, "q")
	_ = m.View()
	if m.frameBuilds != builds {
		t.Errorf("a key with no visible effect rebuilt the frame")
	}
	// A tick that brings new data rebuilds exactly once.
	src := m.src.(*fakeSource)
	src.snap.Time = src.snap.Time.Add(time.Second)
	m.Refresh()
	_ = m.View()
	_ = m.View()
	if got := m.frameBuilds - builds; got != 1 {
		t.Errorf("a data change rebuilt the frame %d times, want 1", got)
	}

	// A resize rebuilds.
	builds = m.frameBuilds
	m.SetSize(100, 30)
	_ = m.View()
	if m.frameBuilds != builds+1 {
		t.Errorf("a resize did not rebuild the frame")
	}
	// So does every state-changing key: help, a panel toggle, the adapter, and
	// the refresh interval (it shows in the footer).
	for _, key := range []string{"h", "m", "2", "right", "+"} {
		builds = m.frameBuilds
		pressKey(m, key)
		_ = m.View()
		if m.frameBuilds != builds+1 {
			t.Errorf("%q did not rebuild the frame", key)
		}
	}
	// Two Views after the same change still build once.
	builds = m.frameBuilds
	m.SetSize(90, 25)
	_ = m.View()
	_ = m.View()
	if got := m.frameBuilds - builds; got != 1 {
		t.Errorf("a single change rebuilt the frame %d times", got)
	}
}

// TestFooterSanitizesCollectorErrors: an error with line breaks or control
// characters must not break the one-line footer (or push the frame taller).
func TestFooterSanitizesCollectorErrors(t *testing.T) {
	snap := testSnapshot()
	snap.Errors = map[string]string{
		"lhm": "Get \"http://localhost\": dial tcp\n\tconnection refused\r\n",
		"net": "boom\x00\x1b[31mred",
	}
	m := newTestModel(snap, 120, 40)
	frame := m.View().Content
	lines := strings.Split(frame, "\n")
	if len(lines) != 40 {
		t.Fatalf("%d lines, want 40", len(lines))
	}
	last := ansi.Strip(lines[39])
	if !strings.Contains(last, "lhm: Get") {
		t.Errorf("footer lost the error text: %q", last)
	}
	if !strings.Contains(last, "connection refused") {
		t.Errorf("the second line of the error is not on the same row: %q", last)
	}
	for _, bad := range []string{"\n", "\r", "\t", "\x00", "\x1b", "\x7f"} {
		if strings.Contains(last, bad) {
			t.Errorf("footer still holds %q: %q", bad, last)
		}
	}
	if got := ansi.StringWidth(lines[39]); got != 120 {
		t.Errorf("footer is %d cells wide, want 120", got)
	}

	// A very long error is truncated into the footer row, never wrapped into
	// the panels: the text stays on the last row and the frame keeps its height.
	long := testSnapshot()
	long.Errors = map[string]string{"disk": strings.Repeat("very long error ", 40)}
	lines = strings.Split(newTestModel(long, 120, 40).View().Content, "\n")
	if len(lines) != 40 {
		t.Fatalf("%d lines with a long error, want 40", len(lines))
	}
	if !strings.Contains(ansi.Strip(lines[39]), "disk: very long error") {
		t.Errorf("footer lost the long error: %q", ansi.Strip(lines[39]))
	}
	for i, line := range lines[:39] {
		if strings.Contains(ansi.Strip(line), "very long error") {
			t.Errorf("the long error wrapped into row %d", i)
		}
	}
}
