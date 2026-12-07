package ui

import (
	"image/color"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/jackc0re/pulsetop/internal/ui/widgets"
)

// colored wraps s in a foreground sequence and restores the
// terminal's default foreground color after it.
func colored(c color.Color, s string) string {
	if c == nil || s == "" {
		return s
	}
	buf := make([]byte, 0, len(s)+24)
	buf = widgets.AppendForeground(buf, c)
	buf = append(buf, s...)
	buf = append(buf, resetColor...)
	return string(buf)
}

// resetColor restores the terminal's default foreground color.
const resetColor = "\x1b[39m"

// resetStyle restores both default colors when leaving a heat tile.
const resetStyle = "\x1b[0m"

// activeColor returns the SGR needed to reopen the color at the end of s.
// Palette colors track foreground and background separately so bold and
// channel-specific resets don't hide a color that is still active.
func activeColor(s string) string {
	var last, fg, bg string
	var bold bool
	for i := 0; i < len(s); i++ {
		if s[i] != 0x1b || i+1 >= len(s) || s[i+1] != '[' {
			continue
		}
		// A CSI sequence runs up to its final byte; only SGR ('m') sets colors.
		j := i + 2
		for j < len(s) && (s[j] == ';' || s[j] >= '0' && s[j] <= '9') {
			j++
		}
		if j >= len(s) {
			break
		}
		if s[j] == 'm' {
			params := s[i+2 : j]
			switch params {
			case "", "0":
				last, fg, bg, bold = "", "", "", false
			case "39":
				last, fg = "", ""
			case "49":
				last, bg = "", ""
			case "1", "22":
				bold = params == "1"
				last = s[i : j+1]
			default:
				last = s[i : j+1]
				front, back, _ := strings.Cut(params, ";")
				switch {
				case basicColorParam(front, 30) && (back == "" || basicColorParam(back, 40)):
					fg = front
					if back != "" {
						bg = back
					}
				case basicColorParam(params, 40):
					bg = params
				default:
					fg, bg = "", "" // replay the original truecolor SGR
				}
			}
		}
		i = j
	}
	if fg == "" && bg == "" {
		return last
	}
	params := fg
	if bg != "" {
		if params != "" {
			params += ";"
		}
		params += bg
	}
	if bold {
		params += ";1"
	}
	return "\x1b[" + params + "m"
}

func basicColorParam(param string, base int) bool {
	n, err := strconv.Atoi(param)
	return err == nil && (n >= base && n < base+8 || n >= base+60 && n < base+68)
}

// width is the number of terminal cells s occupies.
func width(s string) int { return ansi.StringWidth(s) }

// truncate cuts s to at most w cells without splitting an escape sequence or a
// wide character. Call it before coloring text: a cut inside a colored run
// would drop the reset sequence.
func truncate(s string, w int) string { return ansi.Truncate(s, w, "") }

func ellipsis(s string, w int) string { return ansi.Truncate(s, w, "…") }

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

func center(s string, w int) string {
	left := max(0, (w-width(s))/2)
	return strings.Repeat(" ", left) + fit(s, w-left)
}

// splitLine places the right label flush to the edge, with a gap if both fit.
func splitLine(left, right string, w int) string {
	rw := width(right)
	if right == "" {
		return fit(left, w)
	}
	if rw >= w {
		return fit(right, w)
	}
	return fit(left, w-rw-1) + " " + right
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

// sanitizeText makes text safe for a single line: every control character
// (newlines, tabs, carriage returns, an embedded ESC, and the C1 controls such
// as U+009B, which some terminals read as a CSI) and every invalid UTF-8 byte
// becomes a space, so a process or adapter name cannot break the frame or
// change its colors. Clean strings are returned without allocating.
func sanitizeText(s string) string {
	clean := true
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 || c >= 0x7f {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	var out strings.Builder
	out.Grow(len(s))
	changed := false
	for i, r := range s {
		if unicode.IsControl(r) || r == utf8.RuneError && isInvalidAt(s, i) {
			out.WriteByte(' ')
			changed = true
			continue
		}
		out.WriteRune(r)
	}
	if !changed {
		return s
	}
	return out.String()
}

// isInvalidAt reports whether the RuneError decoded at s[i] comes from an
// invalid byte rather than a literal U+FFFD in the text.
func isInvalidAt(s string, i int) bool {
	_, size := utf8.DecodeRuneInString(s[i:])
	return size == 1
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
