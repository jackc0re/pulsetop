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
)

// Theme is the palette the TUI draws with. The single colors style the frame,
// the gradients color meters and graphs from low to high (left to right for a
// meter, bottom to top for a graph).
//
// Colors are image/color values; lipgloss.Color returns one, so a theme is
// normally written as lipgloss.Color("#rrggbb").
type Theme struct {
	Border color.Color // box frames, separators
	Title  color.Color // panel titles
	Text   color.Color // ordinary values and labels
	Muted  color.Color // secondary labels, empty meter / graph cells

	CPU     []color.Color // low → high load
	GPU     []color.Color
	Mem     []color.Color
	NetDown []color.Color
	NetUp   []color.Color
	Temp    []color.Color
	Disk    []color.Color
}

// DefaultTheme returns the dark, btop-inspired palette pulsetop ships with.
// Loads run green → yellow → red, temperatures are a heat scale
// (green → yellow → orange → red, cool to hot), network traffic is cyan → blue
// (down) and magenta → purple (up), and everything else stays in the cool part
// of the wheel so the graphs read as a single image.
func DefaultTheme() Theme {
	return Theme{
		Border: lipgloss.Color("#3b4a5a"),
		Title:  lipgloss.Color("#8fd8ff"),
		Text:   lipgloss.Color("#c9d4dd"),
		Muted:  lipgloss.Color("#3a4450"),

		CPU: []color.Color{
			lipgloss.Color("#2ee36b"),
			lipgloss.Color("#e8e337"),
			lipgloss.Color("#e8453c"),
		},
		GPU: []color.Color{
			lipgloss.Color("#6e7bff"),
			lipgloss.Color("#c05cff"),
			lipgloss.Color("#ff4f9d"),
		},
		Mem: []color.Color{
			lipgloss.Color("#3fd0ff"),
			lipgloss.Color("#4f7cff"),
			lipgloss.Color("#b45cff"),
		},
		NetDown: []color.Color{
			lipgloss.Color("#39e6e6"),
			lipgloss.Color("#3f8cff"),
		},
		NetUp: []color.Color{
			lipgloss.Color("#ff4fd2"),
			lipgloss.Color("#a76bff"),
		},
		Temp: []color.Color{
			lipgloss.Color("#2ee36b"),
			lipgloss.Color("#e8e337"),
			lipgloss.Color("#ff9a3c"),
			lipgloss.Color("#e8453c"),
		},
		Disk: []color.Color{
			lipgloss.Color("#3fe6b8"),
			lipgloss.Color("#3f9dff"),
		},
	}
}
