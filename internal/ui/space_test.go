package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jackc0re/pulsetop/internal/metrics"
)

// rows returns a render that fills every given row with s.
func rows(s string) func(int) []string {
	return func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = s
		}
		return out
	}
}

func TestStackBlocksFillAndCappedGrowth(t *testing.T) {
	// A fill block takes the rows left over after every other block has its
	// want, instead of leaving a trailing run of blank rows.
	fill := stackBlocks([]block{
		{min: 1, want: 1, prio: 0, render: rows("hero")},
		{min: 1, want: 2, prio: 1, fill: true, render: rows("graph")},
	}, 5)
	if got := strings.Join(fill, ","); got != "hero,,graph,graph,graph" {
		t.Errorf("fill block did not take the leftover rows: %q", got)
	}

	// A capped history block stops at its want even when a later block also
	// wants rows: the process table grows only with what is left.
	capped := stackBlocks([]block{
		{min: 1, want: 1, prio: 0, grow: growHero, render: rows("hero")},
		{min: 2, want: 5, prio: 2, grow: growHistory, fill: true, render: rows("history")},
		{min: 3, want: 10, prio: 1, grow: growProcs, render: rows("proc")},
	}, 12)
	if n := countRows(capped, "history"); n != 5 {
		t.Errorf("history grew to %d rows, want its cap of 5", n)
	}
	if n := countRows(capped, "proc"); n != 4 {
		t.Errorf("processes grew to %d rows, want the 4 rows left over", n)
	}

	// The drop order is unchanged: a panel too small for its minimums drops
	// the highest-prio block first.
	tiny := stackBlocks([]block{
		{min: 1, want: 3, prio: 0, render: rows("hero")},
		{min: 2, want: 2, prio: 3, render: rows("stat")},
		{min: 2, want: elastic, prio: 2, render: rows("graph")},
		{min: 3, want: 5, prio: 1, render: rows("proc")},
	}, 6)
	if got := strings.Join(tiny, ","); got != "hero,graph,graph,proc,proc,proc" {
		t.Errorf("short panel kept %q, want the stats dropped first", got)
	}
}

func countRows(lines []string, s string) int {
	n := 0
	for _, line := range lines {
		if line == s {
			n++
		}
	}
	return n
}

// manyCPUProcs returns a snapshot with n fake CPU processes and 24 cores.
func manyCPUProcs(n int) metrics.Snapshot {
	snap := testSnapshot()
	snap.GPUs = nil
	snap.Procs.CPU = make([]metrics.ProcCPU, n)
	for i := range snap.Procs.CPU {
		snap.Procs.CPU[i] = metrics.ProcCPU{
			PID:      uint32(1000 + i),
			Name:     fmt.Sprintf("p%02d.exe", i),
			CPUPct:   float64((i*7)%100) + 1,
			MemBytes: uint64(i+1) << 20,
			Threads:  2,
		}
	}
	return snap
}

// TestFocusTallTerminalGrowsProcessesAndCoreBars checks that a tall panel with
// 32 processes and 24 cores shows many process rows and one bar per core, and
// that the history graph stays at its cap.
func TestFocusTallTerminalGrowsProcessesAndCoreBars(t *testing.T) {
	m := newTestModel(manyCPUProcs(32), 250, 70)
	checkFrame(t, "tall cpu", m.View().Content, 250, 70)

	// The CPU panel of a 250x70 terminal with no GPU is 246 cells wide and 58
	// cells tall (248 - 2 for the frame, 60 - 2 for the box).
	cpu := m.focusCPU(246, 58)
	text := plain(strings.Join(cpu, "\n"))

	procRows := 0
	for _, line := range cpu {
		if strings.Contains(plain(line), ".exe") {
			procRows++
		}
	}
	if procRows <= 8 {
		t.Errorf("only %d process rows shown, want more than 8", procRows)
	}
	if !strings.Contains(text, "c00") || !strings.Contains(text, "c23") {
		t.Error("per-core bars are missing their cNN labels")
	}
	if !strings.Contains(text, "━") {
		t.Error("per-core bars are missing their meter glyphs")
	}

	// The history block sits between its label and the cores header; one blank
	// gap line separates the two sections.
	histIdx, coresIdx := -1, -1
	for i, line := range cpu {
		if histIdx < 0 && strings.Contains(line, "history") {
			histIdx = i
		}
		if strings.Contains(line, "cores") {
			coresIdx = i
		}
	}
	if histIdx < 0 || coresIdx < 0 {
		t.Fatal("history or cores section missing")
	}
	if rows := coresIdx - histIdx - 1; rows > 14 {
		t.Errorf("CPU history graph is %d rows, want at most 14", rows)
	}
}

// TestFocusTallTerminalFewProcsStillFills checks that a tall panel with only
// two processes fills its whole height: the history graph takes the rows the
// process table does not use.
// TestFocusTallTerminalGPUShowsVRAMHistory checks that a tall GPU panel splits
// its history block into a utilization graph and a VRAM graph.
func TestFocusTallTerminalGPUShowsVRAMHistory(t *testing.T) {
	m := newTestModel(testSnapshot(), 250, 70)
	checkFrame(t, "tall gpu", m.View().Content, 250, 70)
	if !strings.Contains(plain(m.View().Content), "vram history") {
		t.Error("tall GPU panel is missing the VRAM history graph")
	}
}

// TestFocusTallTerminalFewProcsStillFills checks that a tall panel with only
// two processes fills its whole height: the history graph takes the rows the
// process table does not use.
func TestFocusTallTerminalFewProcsStillFills(t *testing.T) {
	snap := manyCPUProcs(2)
	m := newTestModel(snap, 250, 70)
	checkFrame(t, "tall few procs", m.View().Content, 250, 70)

	cpu := m.focusCPU(246, 58)
	if len(cpu) != 58 {
		t.Fatalf("CPU panel is %d rows, want the full 58", len(cpu))
	}
	if strings.TrimSpace(cpu[len(cpu)-1]) == "" {
		t.Error("CPU panel ends in a blank row")
	}
}

// TestStackBlocksSoftWantStages checks that a block with a soft want below its
// full want grows only to its soft target in stage one while a later block
// reaches its own soft target, and takes the rest only in stage two.
func TestStackBlocksSoftWantStages(t *testing.T) {
	got := stackBlocks([]block{
		{min: 1, want: 1, prio: 0, grow: 1, render: rows("hero")},
		{min: 2, want: 8, soft: 4, prio: 1, grow: 2, render: rows("cores")},
		{min: 2, want: 6, soft: 4, prio: 2, grow: 3, render: rows("proc")},
	}, 13)
	if n := countRows(got, "cores"); n != 6 {
		t.Errorf("cores grew to %d rows, want 6 (soft 4 in stage one, +2 in stage two)", n)
	}
	if n := countRows(got, "proc"); n != 4 {
		t.Errorf("processes grew to %d rows, want their soft 4 before cores finished growing", n)
	}
	if got[0] != "hero" || got[1] != "" {
		t.Errorf("headline or gap misplaced: %q", got)
	}
}

// TestFocusMediumTerminalKeepsProcesses checks that a 120x40 terminal keeps at
// least eight process rows, uses the compact core grid (not the bars) and a
// history graph of at least five rows.
func TestFocusMediumTerminalKeepsProcesses(t *testing.T) {
	m := newTestModel(manyCPUProcs(32), 120, 40)
	checkFrame(t, "medium cpu", m.View().Content, 120, 40)

	// The CPU panel of a 120x40 terminal with no GPU is 116 cells wide and 28
	// cells tall (118 - 2 for the frame, 30 - 2 for the box).
	cpu := m.focusCPU(116, 28)
	text := plain(strings.Join(cpu, "\n"))

	procRows := 0
	for _, line := range cpu {
		if strings.Contains(plain(line), ".exe") {
			procRows++
		}
	}
	if procRows < 8 {
		t.Errorf("only %d process rows shown, want at least 8", procRows)
	}
	if strings.Contains(text, "c00") {
		t.Error("compact core grid expected, but per-core bars appeared")
	}

	histIdx, coresIdx := -1, -1
	for i, line := range cpu {
		if histIdx < 0 && strings.Contains(line, "history") {
			histIdx = i
		}
		if strings.Contains(line, "cores") {
			coresIdx = i
		}
	}
	if histIdx < 0 || coresIdx < 0 {
		t.Fatal("history or cores section missing")
	}
	if rows := coresIdx - histIdx - 1; rows < 5 {
		t.Errorf("CPU history graph is only %d rows, want at least 5", rows)
	}
}

func TestStackBlocksWholeBlockTakesAllOrNothing(t *testing.T) {
	// A whole block that cannot reach its full want in stage two keeps its
	// soft size, and the rows go to the next block instead of to padding.
	got := stackBlocks([]block{
		{min: 3, soft: 3, want: 7, whole: true, grow: growCores, render: rows("cores")},
		{min: 2, soft: 2, want: 10, grow: growProcs, render: rows("proc")},
	}, 9)
	if n := countRows(got, "cores"); n != 3 {
		t.Errorf("whole block got %d rows, want its soft 3", n)
	}
	if n := countRows(got, "proc"); n != 5 {
		t.Errorf("next block got %d rows, want the 5 left over", n)
	}
	// soft above want is clamped to want.
	clamped := stackBlocks([]block{
		{min: 1, soft: 4, want: 2, grow: growHero, render: rows("a")},
		{min: 1, want: 4, grow: growProcs, render: rows("b")},
	}, 7)
	if countRows(clamped, "a") != 2 || countRows(clamped, "b") != 4 {
		t.Errorf("soft above want took extra rows: %q", clamped)
	}
}

func TestFocusCoreBarsNoBlankPadding(t *testing.T) {
	// A CPU panel a few rows short of the bars must not pad the compact grid
	// with blank rows: those rows go to the process table.
	m := newTestModel(manyCPUProcs(32), 120, 40)
	for h := 20; h <= 40; h++ {
		cpu := m.focusCPU(116, h)
		start, end := -1, -1
		for i, line := range cpu {
			text := plain(line)
			if strings.HasPrefix(text, "cores") {
				start = i
			}
			if start >= 0 && strings.HasPrefix(text, "process") {
				end = i
				break
			}
		}
		if start < 0 || end < 0 {
			continue // too short for both sections
		}
		blank := 0
		for _, line := range cpu[start:end] {
			if strings.TrimSpace(plain(line)) == "" {
				blank++
			}
		}
		if blank > 1 {
			t.Errorf("h=%d: %d blank rows between the cores and the processes:\n%s", h, blank, plain(strings.Join(cpu[start:end+1], "\n")))
		}
	}
}

func TestFocusCoreBarsWideLabelsFit(t *testing.T) {
	snap := manyCPUProcs(4)
	snap.CPU.PerCorePct = make([]float64, 102)
	for i := range snap.CPU.PerCorePct {
		snap.CPU.PerCorePct[i] = 100
	}
	m := newTestModel(snap, 120, 70)
	block := m.coresBlock(snap.CPU.PerCorePct, 46)
	for _, line := range block.render(block.want) {
		if width(line) != 46 && strings.Contains(plain(line), "c") {
			t.Errorf("bar row is %d cells, want 46: %q", width(line), plain(line))
		}
	}
	text := plain(strings.Join(block.render(block.want), "\n"))
	if !strings.Contains(text, "c101") || strings.Count(text, " 100") < 102 {
		t.Errorf("wide core labels clipped the values:\n%s", text)
	}
}

func TestFocusGPUNoVRAMNoSplit(t *testing.T) {
	snap := testSnapshot()
	snap.GPUs[0].MemTotal = 0
	snap.GPUs[0].MemUsed = 0
	m := newTestModel(snap, 250, 70)
	if strings.Contains(plain(m.View().Content), "vram history") {
		t.Error("GPU without VRAM data shows an empty vram history graph")
	}
}
