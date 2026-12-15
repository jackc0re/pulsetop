package ui

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/jackc0re/pulsetop/internal/metrics"
	"github.com/jackc0re/pulsetop/internal/ui/widgets"
)

// keyPress builds the key message a terminal sends for a single character or
// special key such as "left".
func keyPress(s string) tea.KeyPressMsg {
	switch s {
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	}
	return tea.KeyPressMsg{Code: rune(s[0]), Text: s}
}

// pressKey feeds a key press to the model and returns its command.
func pressKey(m *Model, s string) tea.Cmd {
	_, cmd := m.Update(keyPress(s))
	return cmd
}

func newModelForKeys() (*Model, *fakeSource) {
	src := &fakeSource{snap: testSnapshot(), interval: time.Second}
	m := New(src)
	m.SetSize(120, 40)
	return m, src
}

func TestProcessSortKeysInBothLayouts(t *testing.T) {
	snap := testSnapshot()
	snap.Procs.CPU = []metrics.ProcCPU{{Name: "cpu-busy", CPUPct: 85}}
	snap.Procs.RAM = []metrics.ProcCPU{{Name: "ram-heavy", MemBytes: 4 << 30}}
	snap.Procs.GPU = []metrics.ProcGPU{{Name: "gpu-busy", UtilPct: 90}}
	snap.Procs.VRAM = []metrics.ProcGPU{{Name: "vram-heavy", VRAMBytes: 6 << 30}}
	m := newTestModel(snap, 160, 48)
	for _, step := range []struct {
		key  string
		want []string
	}{
		{"", []string{"cpu↓", "cpu-busy", "gpu↓", "gpu-busy"}},
		{"c", []string{"ram↓", "ram-heavy", "gpu↓", "gpu-busy"}},
		{"g", []string{"ram↓", "ram-heavy", "vram↓", "vram-heavy"}},
		{"m", []string{"top ram ram-heavy", "top vram vram-heavy"}},
		{"c", []string{"top cpu cpu-busy", "top vram vram-heavy"}},
		{"g", []string{"top cpu cpu-busy", "top gpu gpu-busy"}},
	} {
		if step.key != "" {
			pressKey(m, step.key)
		}
		frame := plain(m.View().Content)
		for _, want := range step.want {
			if !strings.Contains(frame, want) {
				t.Errorf("after key %q, frame is missing %q", step.key, want)
			}
		}
	}
}

func TestThemeKeyCyclesAndWraps(t *testing.T) {
	src := &fakeSource{snap: testSnapshot(), interval: 250 * time.Millisecond}
	var changes []string
	m := NewWithOptions(src, Options{
		OnChange: func(theme string, refresh time.Duration, layout string) {
			changes = append(changes, theme)
			if refresh != src.Interval() {
				t.Errorf("callback refresh = %v, want %v", refresh, src.Interval())
			}
		},
	})
	m.SetSize(120, 40)
	first := m.View()
	if m.th.Name != "dusk" {
		t.Fatalf("initial theme = %q, want dusk", m.th.Name)
	}
	for i, name := range []string{"ember", "glacier", "phosphor", "sakura", "paper", "terminal", "dusk"} {
		pressKey(m, "t")
		view := m.View()
		if m.th.Name != name || len(changes) != i+1 || changes[i] != name {
			t.Fatalf("theme = %q and changes = %v after %d presses, want %q", m.th.Name, changes, i+1, name)
		}
		if view.BackgroundColor != m.th.Bg || view.ForegroundColor != m.th.Text {
			t.Errorf("%s view colors = %v, %v", name, view.BackgroundColor, view.ForegroundColor)
		}
		if !strings.Contains(ansi.Strip(view.Content), "theme "+name) {
			t.Errorf("frame did not show %q after cycling", name)
		}
	}
	if got := m.View().Content; got != first.Content {
		t.Error("cycling back to dusk changed the original frame")
	}
}

func TestInitialThemeAndRefreshPreference(t *testing.T) {
	theme, _ := widgets.ThemeByName("paper")
	src := &fakeSource{snap: testSnapshot(), interval: 250 * time.Millisecond}
	var refreshes []time.Duration
	m := NewWithOptions(src, Options{
		Theme: theme,
		OnChange: func(name string, refresh time.Duration, layout string) {
			if name != "paper" {
				t.Errorf("callback theme = %q, want paper", name)
			}
			refreshes = append(refreshes, refresh)
		},
	})
	pressKey(m, "h")
	view := m.View()
	if view.BackgroundColor != theme.Bg || view.ForegroundColor != theme.Text {
		t.Errorf("initial view does not use paper colors")
	}
	if !strings.Contains(ansi.Strip(view.Content), "t                theme paper") {
		t.Error("help overlay did not show the current theme and key")
	}
	pressKey(m, "+") // already at the fastest step
	pressKey(m, "-")
	pressKey(m, "+")
	if len(refreshes) != 2 || refreshes[0] != 500*time.Millisecond || refreshes[1] != 250*time.Millisecond {
		t.Errorf("preference changes = %v, want [500ms 250ms]", refreshes)
	}
}

func TestThemeColorsResetOnQuit(t *testing.T) {
	theme, _ := widgets.ThemeByName("paper")
	m := NewWithOptions(&fakeSource{interval: time.Second}, Options{Theme: theme})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var out bytes.Buffer
	program := tea.NewProgram(m, tea.WithContext(ctx), tea.WithInput(strings.NewReader("q")),
		tea.WithOutput(&out), tea.WithEnvironment([]string{"TERM=xterm-256color"}))
	if _, err := program.Run(); err != nil {
		t.Fatal(err)
	}
	output := out.String()
	for _, seq := range [][2]string{
		{ansi.SetBackgroundColor("#f5f3ec"), ansi.ResetBackgroundColor},
		{ansi.SetForegroundColor("#2a2a28"), ansi.ResetForegroundColor},
	} {
		if set := strings.Index(output, seq[0]); set < 0 || strings.LastIndex(output, seq[1]) <= set {
			t.Errorf("renderer did not emit %q followed by %q", seq[0], seq[1])
		}
	}
}

func TestRefreshKeysWalkTheSteps(t *testing.T) {
	m, src := newModelForKeys()
	steps := []struct {
		key   string
		want  time.Duration
		calls int // SetInterval calls after the key
	}{
		{"-", 2 * time.Second, 1},
		{"-", 5 * time.Second, 2},
		{"-", 5 * time.Second, 2}, // already the slowest step
		{"+", 2 * time.Second, 3},
		{"+", time.Second, 4},
		{"+", 500 * time.Millisecond, 5},
		{"+", 250 * time.Millisecond, 6},
		{"+", 250 * time.Millisecond, 6}, // already the fastest step
	}
	for _, step := range steps {
		if cmd := pressKey(m, step.key); cmd == nil && step.calls > len(src.setCalls) {
			t.Errorf("%q: no tick command returned", step.key)
		}
		if got := src.Interval(); got != step.want {
			t.Errorf("%q: source interval %v, want %v", step.key, got, step.want)
		}
		if got := len(src.setCalls); got != step.calls {
			t.Errorf("%q: %d SetInterval calls, want %d", step.key, got, step.calls)
		}
		if m.interval != step.want {
			t.Errorf("%q: model interval %v, want %v", step.key, m.interval, step.want)
		}
	}
}

func TestRefreshKeyResetsTheTick(t *testing.T) {
	m, _ := newModelForKeys()
	before := m.tickID
	cmd := pressKey(m, "-")
	if cmd == nil {
		t.Fatal("changing the interval did not return a tick command")
	}
	if m.tickID == before {
		t.Fatal("changing the interval did not start a new tick generation")
	}
	// The tick left over from the old interval is ignored.
	if _, cmd := m.Update(tickMsg{id: before}); cmd != nil {
		t.Error("stale tick scheduled another tick")
	}
	// The current one refreshes and keeps ticking.
	if _, cmd := m.Update(tickMsg{id: m.tickID}); cmd == nil {
		t.Error("current tick did not reschedule")
	}
}

func TestPanelKeysToggle(t *testing.T) {
	m := newDashboardTestModel(testSnapshot(), 120, 40)
	panels := []Panel{PanelCPU, PanelGPU, PanelMem, PanelNet, PanelDisks}
	for i, p := range panels {
		key := p.Key()
		if key != string(rune('1'+i)) {
			t.Fatalf("%v has key %q", p, key)
		}
		pressKey(m, key)
		if m.visible.Has(p) {
			t.Errorf("%q did not hide %v", key, p)
		}
		pressKey(m, key)
		if !m.visible.Has(p) {
			t.Errorf("%q did not show %v again", key, p)
		}
	}
	// Unknown keys leave the panel set alone.
	pressKey(m, "9")
	if m.visible != AllPanels() {
		t.Errorf("an unused key changed the panel set: %v", m.visible)
	}
}

func TestQuitKeys(t *testing.T) {
	for _, key := range []string{"q", "ctrl+c"} {
		m, _ := newModelForKeys()
		cmd := pressKey(m, key)
		if cmd == nil {
			t.Fatalf("%q returned no command", key)
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Errorf("%q returned %T, want tea.QuitMsg", key, cmd())
		}
	}
}

func TestAdapterKeysCycle(t *testing.T) {
	m, _ := newModelForKeys()
	// The busiest adapter (Ethernet, 4 GiB down) is graphed by default.
	if got := m.graphedIface(); got != 0 {
		t.Fatalf("graphed adapter %d, want the busiest one (0)", got)
	}
	if cmd := pressKey(m, "right"); cmd != nil {
		t.Error("cycling adapters returned a command")
	}
	if got := m.snap.Net[m.graphedIface()].Name; got != "Wi-Fi" {
		t.Errorf("after right: graphed %q, want Wi-Fi", got)
	}
	pressKey(m, "n")
	if got := m.snap.Net[m.graphedIface()].Name; got != "Tailscale" {
		t.Errorf("after n: graphed %q, want Tailscale", got)
	}
	pressKey(m, "left")
	if got := m.snap.Net[m.graphedIface()].Name; got != "Wi-Fi" {
		t.Errorf("after left: graphed %q, want Wi-Fi", got)
	}
}

func TestWindowSizeResizesHistory(t *testing.T) {
	m, _ := newModelForKeys()
	m.SetSize(200, 60)
	widest := focusWidth(200, 60)
	if want := 2 * widest; m.hist.cpu.Cap() != want {
		t.Errorf("ring capacity %d, want 2 x the widest graph %d", m.hist.cpu.Cap(), want)
	}
	// The minimum keeps graphs usable on small terminals.
	m.SetSize(40, 12)
	if got := m.hist.cpu.Cap(); got < minHistory {
		t.Errorf("ring capacity %d, want at least %d", got, minHistory)
	}
	// Resizing keeps the samples it already has.
	m2, _ := newModelForKeys()
	for i := range 10 {
		m2.hist.cpu.Push(float64(i))
	}
	m2.SetSize(300, 80)
	if got := m2.hist.cpu.Len(); got != 10 {
		t.Errorf("after resize the ring holds %d samples, want 10", got)
	}
}
