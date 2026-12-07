package ui

import (
	"image/color"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// colored wraps s in a truecolor foreground sequence and restores the
// terminal's default foreground color after it.
func colored(c color.Color, s string) string {
	if c == nil || s == "" {
		return s
	}
	r, g, b, _ := c.RGBA()
	buf := make([]byte, 0, len(s)+24)
	buf = append(buf, "\x1b[38;2;"...)
	buf = strconv.AppendUint(buf, uint64(r>>8), 10)
	buf = append(buf, ';')
	buf = strconv.AppendUint(buf, uint64(g>>8), 10)
	buf = append(buf, ';')
	buf = strconv.AppendUint(buf, uint64(b>>8), 10)
	buf = append(buf, 'm')
	buf = append(buf, s...)
	buf = append(buf, "\x1b[39m"...)
	return string(buf)
}

// width is the number of terminal cells s occupies.
func width(s string) int { return ansi.StringWidth(s) }

// truncate cuts s to at most w cells without splitting an escape sequence or a
// wide character. Call it before coloring text: a cut inside a colored run
// would drop the reset sequence.
func truncate(s string, w int) string { return ansi.Truncate(s, w, "") }

// fit truncates s to at most w cells and pads it with spaces to exactly w.
// Every row of the view goes through fit, so no line can wrap.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	sw := width(s)
	if sw > w {
		s = truncate(s, w)
		sw = width(s)
	}
	if sw < w {
		s += strings.Repeat(" ", w-sw)
	}
	return s
}

// blankLines returns n rows of width spaces.
func blankLines(w, n int) []string {
	if w <= 0 || n <= 0 {
		return nil
	}
	line := strings.Repeat(" ", w)
	out := make([]string, n)
	for i := range out {
		out[i] = line
	}
	return out
}

// padRight pads s with spaces to w cells (plain text only, no escapes).
func padRight(s string, w int) string {
	if n := w - width(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}

// padLeft pads s with spaces on the left to w cells, right-aligning numbers.
func padLeft(s string, w int) string {
	if n := w - width(s); n > 0 {
		return strings.Repeat(" ", n) + s
	}
	return s
}
