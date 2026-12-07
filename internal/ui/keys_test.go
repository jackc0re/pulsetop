package ui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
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
	m, _ := newModelForKeys()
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
	widest := 0
	for _, r := range layout(200, 60, m.visible).Panels {
		if r.W-2 > widest {
			widest = r.W - 2
		}
	}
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
