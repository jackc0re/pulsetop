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

// rgb holds a 24-bit color or an ANSI palette index. Widgets use it to color
// cells without boxing colors into interfaces in their hot paths.
type rgb struct {
	r, g, b uint8
	basic   uint8 // ANSI index plus one; zero denotes truecolor
}

// rgbOf preserves basic ANSI colors and converts other colors to 8-bit sRGB.
func rgbOf(c color.Color) rgb {
	if basic, ok := c.(ansi.BasicColor); ok && basic <= ansi.BrightWhite {
		return rgb{basic: uint8(basic) + 1}
	}
	r, g, b, _ := c.RGBA()
	return rgb{r: uint8(r >> 8), g: uint8(g >> 8), b: uint8(b >> 8)}
}

// AppendForeground appends the SGR sequence for c. A nil color restores the
// terminal's default foreground.
func AppendForeground(dst []byte, c color.Color) []byte {
	if c == nil {
		return append(dst, resetFG...)
	}
	return rgbOf(c).appendForeground(dst)
}

func (c rgb) appendForeground(dst []byte) []byte {
	if c.basic != 0 {
		index := c.basic - 1
		dst = append(dst, '\x1b', '[')
		if index < 8 {
			return append(dst, '3', '0'+index, 'm')
		}
		return append(dst, '9', '0'+index-8, 'm')
	}
	dst = append(dst, "\x1b[38;2;"...)
	dst = strconv.AppendUint(dst, uint64(c.r), 10)
	dst = append(dst, ';')
	dst = strconv.AppendUint(dst, uint64(c.g), 10)
	dst = append(dst, ';')
	dst = strconv.AppendUint(dst, uint64(c.b), 10)
	return append(dst, 'm')
}

// sgr writes foreground colors into a widget's strings.Builder and remembers
// what it wrote, so a run of same-colored cells costs one escape sequence
// instead of one per cell.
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
	s.sb.Write(c.appendForeground(s.buf[:0]))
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
