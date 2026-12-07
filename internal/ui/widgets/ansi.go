package widgets

import (
	"image/color"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// resetFG restores the terminal's default foreground color.
const resetFG = "\x1b[39m"

// ansiWidth is the number of terminal cells s occupies.
func ansiWidth(s string) int { return ansi.StringWidth(s) }

// ansiTruncate cuts s to at most w cells without splitting an escape sequence
// or a wide character.
func ansiTruncate(s string, w int) string { return ansi.Truncate(s, w, "") }

// rgb is a 24-bit color. Widgets convert the colors of their cells to this
// form, so coloring a cell never boxes a color into an interface and allocates.
type rgb struct{ r, g, b uint8 }

// rgbOf converts any color.Color to its 8-bit sRGB triple.
func rgbOf(c color.Color) rgb {
	r, g, b, _ := c.RGBA()
	return rgb{r: uint8(r >> 8), g: uint8(g >> 8), b: uint8(b >> 8)}
}

// sgr writes foreground colors into a widget's strings.Builder and remembers
// what it wrote, so a run of same-colored cells costs one escape sequence
// instead of one per cell. Colors are emitted as 24-bit truecolor, which every
// terminal pulsetop targets supports.
type sgr struct {
	sb  *strings.Builder
	buf [20]byte // scratch for the escape sequence, so set never allocates
	cur rgb      // color of the last sequence written
	on  bool     // cur is the terminal's current color
}

// set makes c the current foreground color. A nil color resets to the terminal
// default.
func (s *sgr) set(c color.Color) {
	if c == nil {
		s.reset()
		return
	}
	s.setRGB(rgbOf(c))
}

// setRGB makes c the current foreground color, writing a sequence only when it
// differs from the current one.
func (s *sgr) setRGB(c rgb) {
	if s.on && s.cur == c {
		return
	}
	seq := append(s.buf[:0], "\x1b[38;2;"...)
	seq = strconv.AppendUint(seq, uint64(c.r), 10)
	seq = append(seq, ';')
	seq = strconv.AppendUint(seq, uint64(c.g), 10)
	seq = append(seq, ';')
	seq = strconv.AppendUint(seq, uint64(c.b), 10)
	seq = append(seq, 'm')
	s.sb.Write(seq)
	s.cur, s.on = c, true
}

// reset returns the terminal to its default foreground color.
func (s *sgr) reset() {
	if !s.on {
		return
	}
	s.sb.WriteString(resetFG)
	s.on = false
}

// forget marks the current color unknown. Call it after writing text that may
// carry SGR sequences of its own, so the next set always writes a sequence.
func (s *sgr) forget() {
	s.on = false
}
