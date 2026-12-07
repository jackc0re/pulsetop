package ui

import (
	"image/color"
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

// activeColor returns the SGR needed to reopen the colors in effect at the end
// of s, or "" when s ends in the default colors. Cutting a rendered row in half
// drops the sequence that colored the second half, so it has to be written
// again after the cut. Foreground, background and bold are tracked separately,
// parameter by parameter, so combined sequences ("0;30;102") and channel resets
// ("39", "49", "22") leave exactly the state the terminal would have.
func activeColor(s string) string {
	var st sgrState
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
			st.apply(s[i+2:j], s[i:j+1])
		}
		i = j
	}
	return st.String()
}

// sgrState is the color state SGR parameters build up. fg and bg are
// parameter spans of the input ("34", "38;2;1;2;3"); seq is the last whole
// sequence when it alone sets the current state, so the common case returns
// a substring of the input and does not allocate.
type sgrState struct {
	fg, bg, seq string
	bold        bool
}

func (st *sgrState) apply(params, seq string) {
	st.seq = ""
	if params == "" {
		*st = sgrState{}
		return
	}
	for k := 0; k < len(params); {
		end := nextParam(params, k)
		switch n := sgrNumber(params[k:end]); {
		case n == 0:
			st.fg, st.bg, st.bold = "", "", false
		case n == 1:
			st.bold = true
		case n == 22:
			st.bold = false
		case n == 39:
			st.fg = ""
		case n == 49:
			st.bg = ""
		case n >= 30 && n <= 37 || n >= 90 && n <= 97:
			st.fg = params[k:end]
		case n >= 40 && n <= 47 || n >= 100 && n <= 107:
			st.bg = params[k:end]
		case n == 38 || n == 48:
			// Extended color: 5;index or 2;r;g;b.
			args := 0
			if end < len(params) {
				switch sgrNumber(params[end+1 : nextParam(params, end+1)]) {
				case 5:
					args = 2
				case 2:
					args = 4
				}
			}
			stop := end
			for a := 0; a < args && stop < len(params); a++ {
				stop = nextParam(params, stop+1)
			}
			if n == 38 {
				st.fg = params[k:stop]
			} else {
				st.bg = params[k:stop]
			}
			end = stop
		}
		k = end + 1
	}
	// The sequence alone reproduces the state when it sets exactly one color.
	if !st.bold && (st.fg == params && st.bg == "" || st.bg == params && st.fg == "") {
		st.seq = seq
	}
}

func (st sgrState) String() string {
	if st.fg == "" && st.bg == "" && !st.bold {
		return ""
	}
	if st.seq != "" {
		return st.seq
	}
	b := make([]byte, 0, 2+len(st.fg)+len(st.bg)+4)
	b = append(b, "\x1b["...)
	for _, p := range [...]string{st.fg, st.bg} {
		if p != "" {
			if len(b) > 2 {
				b = append(b, ';')
			}
			b = append(b, p...)
		}
	}
	if st.bold {
		if len(b) > 2 {
			b = append(b, ';')
		}
		b = append(b, '1')
	}
	return string(append(b, 'm'))
}

// nextParam returns the index of the ';' ending the parameter at k, or len(p).
func nextParam(p string, k int) int {
	for k < len(p) && p[k] != ';' {
		k++
	}
	return k
}

// sgrNumber parses an SGR parameter; an empty one means 0. Values that are
// too long to be an SGR code return -1.
func sgrNumber(p string) int {
	if len(p) > 3 {
		return -1
	}
	n := 0
	for i := 0; i < len(p); i++ {
		n = n*10 + int(p[i]-'0')
	}
	return n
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
