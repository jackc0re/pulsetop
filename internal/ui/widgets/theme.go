// Package widgets renders the small pieces the pulsetop TUI is composed of:
// gradient meters, braille history graphs, titled boxes, and the colors and
// formatting helpers they share.
//
// Every widget is a pure function from values to a string with ANSI color
// escapes, so the package has no Bubble Tea dependency and its output can be
// compared as text. Rendering runs on every frame, so widgets build their
// output with a strings.Builder and emit one SGR sequence per run of
// same-colored cells instead of styling every cell on its own.
package widgets

import (
	"image/color"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Theme is the palette the TUI draws with. The single colors style the frame,
// the gradients color meters and graphs from low to high (left to right for a
// meter, bottom to top for a graph).
//
// Colors are image/color values; lipgloss.Color returns one, so a theme is
// normally written as lipgloss.Color("#rrggbb").
type Theme struct {
	Name   string
	Bg     color.Color // terminal background; nil inherits the default
	Dim    color.Color // secondary labels
	Border color.Color // box frames, separators
	Title  color.Color // panel titles and primary accent
	Text   color.Color // ordinary values and labels; nil inherits the default
	Muted  color.Color // secondary labels, empty meter / graph cells

	Accent, AccentLow   color.Color // CPU series
	Accent2, Accent2Low color.Color // GPU series
	Warn, Hot           color.Color

	CPU     []color.Color // low → high load
	GPU     []color.Color
	Mem     []color.Color
	VRAM    []color.Color
	NetDown []color.Color
	NetUp   []color.Color
	Temp    []color.Color
	Disk    []color.Color
}

type themePalette struct {
	name, bg, fg, dim, line           string
	a1, a1b, a2, a2b, warn, hot, cool string
	mem, disk, vram, netDown, netUp   [2]string // low and high
}

var themePalettes = [...]themePalette{
	{
		name: "dusk", bg: "#1f2228", fg: "#c9d1d9", dim: "#6e7681", line: "#3a3f47",
		a1: "#5fb3ff", a1b: "#2f55d4", a2: "#3ddc97", a2b: "#178a60", warn: "#f2cc60", hot: "#ff6b6b",
		mem: [2]string{"#3979a9", "#79c0ff"}, disk: [2]string{"#287e87", "#39c5cf"}, vram: [2]string{"#805ac3", "#a371f7"},
		netDown: [2]string{"#4168db", "#5fb3ff"},
	},
	{
		name: "ember", bg: "#1c1714", fg: "#eadfcf", dim: "#8f7f6d", line: "#3b322b",
		a1: "#ffa657", a1b: "#c2410c", a2: "#ffd166", a2b: "#a16207", warn: "#f4a261", hot: "#ef4444", cool: "#8fcb83",
		mem: [2]string{"#737eaa", "#adbdf5"}, disk: [2]string{"#397b7f", "#71c1c2"}, vram: [2]string{"#945e94", "#dca3d8"},
	},
	{
		name: "glacier", bg: "#242a35", fg: "#d8dee9", dim: "#808a9c", line: "#3b4352",
		a1: "#8fd1e0", a1b: "#3f7f99", a2: "#c3a6e0", a2b: "#7a5aa6", warn: "#ebcb8b", hot: "#e07a80", cool: "#8fbc8f",
		mem: [2]string{"#5777aa", "#9eb8f0"}, disk: [2]string{"#437e6b", "#92cbb2"}, vram: [2]string{"#a06992", "#de9ac6"},
		netUp: [2]string{"#8769ac", "#c3a6e0"},
	},
	{
		name: "phosphor", bg: "#0c110d", fg: "#b6f2c4", dim: "#5f8a69", line: "#1f2d22",
		a1: "#5cf28a", a1b: "#1f7a3e", a2: "#a6f7be", a2b: "#3d8f57", warn: "#d7f25c", hot: "#f2a65c",
		mem: [2]string{"#357a66", "#73dfb8"}, disk: [2]string{"#537b36", "#b9e879"}, vram: [2]string{"#637b39", "#d7ed9f"},
	},
	{
		name: "sakura", bg: "#1f1a20", fg: "#ecdfe8", dim: "#8e7c8a", line: "#3b3039",
		a1: "#ff8fc1", a1b: "#b83b7a", a2: "#5fd4c8", a2b: "#1f8a80", warn: "#f7c873", hot: "#ff6b6b",
		mem: [2]string{"#6277a8", "#a6bff5"}, disk: [2]string{"#447f5b", "#89df9e"}, vram: [2]string{"#8558a5", "#cea3ef"},
	},
	{
		name: "paper", bg: "#f5f3ec", fg: "#2a2a28", dim: "#6c685f", line: "#d9d4c7",
		a1: "#2457c5", a1b: "#7fa3ec", a2: "#0e7a55", a2b: "#6cc4a3", warn: "#9a5b00", hot: "#c02626",
		mem: [2]string{"#9d713b", "#7c460f"}, disk: [2]string{"#3d838f", "#146075"}, vram: [2]string{"#896bb4", "#613d90"},
		netDown: [2]string{"#547bb9", "#2457c5"}, netUp: [2]string{"#418a70", "#0e7a55"},
	},
}

func (p themePalette) theme() Theme {
	hex := lipgloss.Color
	a1, a1b, a2, a2b := hex(p.a1), hex(p.a1b), hex(p.a2), hex(p.a2b)
	warn, hot := hex(p.warn), hex(p.hot)
	dim := hex(p.dim)
	cool := a2
	if p.cool != "" {
		cool = hex(p.cool)
	}
	netDown, netUp := []color.Color{a1b, a1}, []color.Color{a2b, a2}
	if p.netDown[0] != "" {
		netDown = []color.Color{hex(p.netDown[0]), hex(p.netDown[1])}
	}
	if p.netUp[0] != "" {
		netUp = []color.Color{hex(p.netUp[0]), hex(p.netUp[1])}
	}
	return Theme{
		Name: p.name, Bg: hex(p.bg), Border: hex(p.line), Title: a1, Text: hex(p.fg), Dim: dim, Muted: dim,
		Accent: a1, AccentLow: a1b, Accent2: a2, Accent2Low: a2b, Warn: warn, Hot: hot,
		CPU:     []color.Color{a1b, a1},
		GPU:     []color.Color{a2b, a2},
		Mem:     []color.Color{hex(p.mem[0]), hex(p.mem[1])},
		VRAM:    []color.Color{hex(p.vram[0]), hex(p.vram[1])},
		Disk:    []color.Color{hex(p.disk[0]), hex(p.disk[1])},
		NetDown: netDown,
		NetUp:   netUp,
		Temp:    []color.Color{cool, warn, hot},
	}
}

const terminalThemeName = "terminal"

func terminalTheme() Theme {
	return Theme{
		Name: terminalThemeName,
		Dim:  ansi.BrightBlack, Border: ansi.BrightBlack, Muted: ansi.BrightBlack,
		Title:  ansi.BrightBlue,
		Accent: ansi.BrightBlue, AccentLow: ansi.Blue,
		Accent2: ansi.BrightGreen, Accent2Low: ansi.Green,
		Warn: ansi.BrightYellow, Hot: ansi.BrightRed,
		CPU:     []color.Color{ansi.Blue, ansi.BrightBlue},
		GPU:     []color.Color{ansi.Green, ansi.BrightGreen},
		Mem:     []color.Color{ansi.Cyan, ansi.BrightCyan},
		Disk:    []color.Color{ansi.Cyan, ansi.BrightCyan},
		VRAM:    []color.Color{ansi.Magenta, ansi.BrightMagenta},
		NetDown: []color.Color{ansi.Blue, ansi.BrightBlue},
		NetUp:   []color.Color{ansi.Green, ansi.BrightGreen},
		Temp:    []color.Color{ansi.BrightGreen, ansi.BrightYellow, ansi.Red},
	}
}

// DefaultTheme returns dusk, the palette used when no theme is selected.
func DefaultTheme() Theme { return themePalettes[0].theme() }

// Themes returns the built-in themes in cycling order, starting with dusk.
func Themes() []Theme {
	themes := make([]Theme, len(themePalettes)+1)
	for i, p := range themePalettes {
		themes[i] = p.theme()
	}
	themes[len(themePalettes)] = terminalTheme()
	return themes
}

// ThemeByName returns the built-in theme with the given name.
func ThemeByName(name string) (Theme, bool) {
	if name == terminalThemeName {
		return terminalTheme(), true
	}
	for _, p := range themePalettes {
		if p.name == name {
			return p.theme(), true
		}
	}
	return Theme{}, false
}

// HeatColor returns the temperature or load color for a fraction from 0 to 1.
func HeatColor(t Theme, v float64) color.Color { return Gradient(t.Temp, v) }
