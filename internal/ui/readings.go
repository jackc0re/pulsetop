package ui

import (
	"fmt"
	"image/color"
	"math"
	"strings"

	"github.com/jackc0re/pulsetop/internal/metrics"
	"github.com/jackc0re/pulsetop/internal/ui/widgets"
)

const separator = " · "

func percent(p float64) string { return strings.TrimSpace(widgets.Percent(p)) }

func bold(s string) string { return "\x1b[1m" + s + "\x1b[22m" }

// digits renders a percentage DigitRows rows tall, with the percent sign as
// ordinary text on the bottom row, or as one bold line when rows is smaller.
// Every big line is digitsWidth(p) cells wide.
func digits(p float64, accent color.Color, rows int) []string {
	if rows < widgets.DigitRows {
		return []string{colored(accent, bold(percent(p)))}
	}
	lines := strings.Split(widgets.Digits(strings.TrimSuffix(percent(p), "%"), accent), "\n")
	last := len(lines) - 1
	for i := range lines[:last] {
		lines[i] += "  "
	}
	lines[last] += " " + colored(accent, bold("%"))
	return lines
}

// digitsWidth is the width of the big lines digits returns.
func digitsWidth(p float64) int {
	return widgets.DigitsWidth(strings.TrimSuffix(percent(p), "%")) + 2
}

func capacity(used, total uint64) string {
	return widgets.HumanBytes(used) + " / " + widgets.HumanBytes(total)
}

func vramPercent(g metrics.GPU) float64 {
	if g.MemTotal == 0 {
		return 0
	}
	return float64(g.MemUsed) / float64(g.MemTotal) * 100
}

func cpuClock(cpu metrics.CPU) string {
	if cpu.FreqMHz > 0 {
		return fmt.Sprintf("%.2f GHz", cpu.FreqMHz/1000)
	}
	return ""
}

func cpuIdentity(cpu metrics.CPU) string {
	model := strings.TrimPrefix(sanitizeText(cpu.Model), "AMD ")
	if cpu.PhysicalCores > 0 {
		model = strings.TrimSuffix(model, fmt.Sprintf(" %d-Core Processor", cpu.PhysicalCores))
	}
	var cores string
	switch {
	case cpu.PhysicalCores > 0 && cpu.LogicalCores > 0:
		cores = fmt.Sprintf("%dc / %dt", cpu.PhysicalCores, cpu.LogicalCores)
	case cpu.PhysicalCores > 0:
		cores = fmt.Sprintf("%dc", cpu.PhysicalCores)
	case cpu.LogicalCores > 0:
		cores = fmt.Sprintf("%dt", cpu.LogicalCores)
	}
	return joinParts(model, cores)
}

func gpuName(g metrics.GPU) string {
	return strings.TrimPrefix(sanitizeText(g.Name), "NVIDIA GeForce ")
}

func gpuClock(g metrics.GPU) string {
	switch {
	case g.ClockCoreMHz > 0 && g.ClockMemMHz > 0:
		return fmt.Sprintf("%.0f / %.0f MHz", g.ClockCoreMHz, g.ClockMemMHz)
	case g.ClockCoreMHz > 0:
		return fmt.Sprintf("%.0f MHz", g.ClockCoreMHz)
	case g.ClockMemMHz > 0:
		return fmt.Sprintf("%.0f MHz mem", g.ClockMemMHz)
	}
	return ""
}

func (m *Model) cpuTemps() []metrics.TempReading {
	if !m.hasExternalTemps() {
		return nil
	}
	return m.snap.Temps.CPU
}

func (m *Model) hasExternalTemps() bool {
	_, failed := m.snap.Errors["temps"]
	return m.snap.Temps.Available && !failed
}

// hotSpot is trusted only on single-card machines with one hot-spot reading.
// NVML and LibreHardwareMonitor number devices independently.
func (m *Model) hotSpot() (float64, bool) {
	t := m.snap.Temps
	if !m.hasExternalTemps() || len(m.snap.GPUs) != 1 || len(t.GPU) != 1 {
		return 0, false
	}
	return t.GPU[0].Celsius, true
}

func (m *Model) temperature(label string, celsius float64, precision int) string {
	text := temperatureText(label, celsius, precision)
	if text == "" {
		return ""
	}
	return colored(widgets.HeatColor(m.th, tempFraction(celsius)), text)
}

func temperatureText(label string, celsius float64, precision int) string {
	if celsius == 0 || math.IsNaN(celsius) || math.IsInf(celsius, 0) {
		return ""
	}
	text := fmt.Sprintf("%.*f°", precision, celsius)
	if label != "" {
		text = sanitizeText(label) + " " + text
	}
	return text
}

func tempFraction(celsius float64) float64 {
	return (celsius - tempsLow) / (tempsHigh - tempsLow)
}

func historyStats(values []float64, w int) (peak, avg float64, ok bool) {
	var count int
	for _, v := range graphWindow(values, w) {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		peak = max(peak, v)
		avg += v
		count++
	}
	if count > 0 {
		return peak, avg / float64(count), true
	}
	return 0, 0, false
}

func swapAvailable(mem metrics.Mem) string {
	if mem.Total == 0 {
		return ""
	}
	avail := "avail " + widgets.HumanBytes(mem.Available)
	if mem.SwapTotal == 0 {
		return avail
	}
	return "swap " + capacity(mem.SwapUsed, mem.SwapTotal) + separator + avail
}

func netRates(n metrics.NetIface) string {
	return "↓ " + widgets.HumanRate(n.RxBps) + " ↑ " + widgets.HumanRate(n.TxBps)
}

func compactRate(value float64) string { return strings.ReplaceAll(widgets.HumanRate(value), " ", "") }

func (m *Model) cpuProcesses() ([]metrics.ProcCPU, string) {
	if m.sortCPUByRAM {
		return m.snap.Procs.RAM, "ram"
	}
	return m.snap.Procs.CPU, "cpu"
}

func (m *Model) gpuProcesses() ([]metrics.ProcGPU, string) {
	if m.sortGPUByVRAM {
		return m.snap.Procs.VRAM, "vram"
	}
	return m.snap.Procs.GPU, "gpu"
}

func procCPU(p metrics.ProcCPU) string {
	return fmt.Sprintf("%s %.1f%%", sanitizeText(p.Name), p.CPUPct)
}

func procGPU(p metrics.ProcGPU) string {
	return sanitizeText(p.Name) + " " + percent(p.UtilPct)
}

func gpuProcDetails(p metrics.ProcGPU, vramFirst bool) string {
	vram := ""
	if p.VRAMBytes > 0 {
		vram = widgets.HumanBytes(p.VRAMBytes) + " vram"
	}
	engine := sanitizeText(p.Engine)
	if vramFirst {
		return joinParts(vram, engine)
	}
	return joinParts(engine, vram)
}

func joinParts(parts ...string) string {
	var b strings.Builder
	for _, p := range parts {
		if p == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteString(separator)
		}
		b.WriteString(p)
	}
	return b.String()
}

func axis(w int, c color.Color) string { return colored(c, strings.Repeat("─", w)) }
