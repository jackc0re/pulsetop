package widgets

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Box draws a rounded frame of exactly width x height cells around content,
// with the title embedded in the top border: "╭─ cpu ──────╮".
//
// The frame is drawn in th.Border, the title in th.Title and the content in
// th.Text. Content lines may carry ANSI sequences of their own; they are
// truncated and padded ANSI-aware to the inner width, and only the first
// height-2 lines are looked at. A title too long for the border is truncated.
//
// Text that would break the frame is sanitized: a newline or tab in the title
// or the info string becomes a space, and control characters (other than ESC,
// which starts an escape sequence) are dropped from content lines. A box
// narrower or lower than 2x2 has no room for a frame and yields a blank block
// of the requested size. Nil colors draw nothing at all.
func Box(title, content string, width, height int, th Theme) string {
	return BoxWithInfo(title, "", content, width, height, th)
}

// BoxWithInfo is Box with a right-aligned info string in the top border, such
// as a percentage or a rate: "╭─ cpu ───── 42% ╮". The info is drawn in
// th.Text, truncated, and dropped when the box is too narrow for it.
func BoxWithInfo(title, info, content string, width, height int, th Theme) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	if width < 2 || height < 2 {
		return blankBlock(width, height)
	}

	inner := width - 2
	var sb strings.Builder
	sb.Grow((width + 16) * height)
	sb.WriteString(topBorder(title, info, inner, th))

	st := sgr{sb: &sb}
	rest := content
	for r := 0; r < height-2; r++ {
		sb.WriteByte('\n')
		st.forget() // the previous line may have left a color on
		st.set(th.Border)
		sb.WriteString("│")
		if th.Text == nil {
			st.reset() // default-foreground content follows the colored border
		}
		st.forget() // content may open sequences of its own
		st.set(th.Text)
		// Only the visible lines are touched: huge content must not be split
		// into a slice of every line on every frame.
		line := ""
		if rest != "" {
			line, rest = cutLine(rest)
		}
		sb.WriteString(fitLine(sanitizeContent(line), inner))
		st.reset()
		st.forget()
		st.set(th.Border)
		sb.WriteString("│")
		if th.Text == nil {
			st.reset() // leave the default foreground for adjacent content
		}
	}

	sb.WriteByte('\n')
	st.forget() // a box joined after another one starts after its reset
	st.set(th.Border)
	sb.WriteString("╰")
	sb.WriteString(strings.Repeat("─", inner))
	sb.WriteString("╯")
	st.reset()
	return sb.String()
}

// cutLine returns the first line of s and the rest, which is empty once s has
// no line break left.
func cutLine(s string) (line, rest string) {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i], s[i+1:]
	}
	return s, ""
}

// topBorder builds the top frame line of inner cells, fitting the info string
// and then the title into it and filling the rest with dashes. Both are framed
// by spaces so they never touch a corner or a dash.
func topBorder(title, info string, inner int, th Theme) string {
	var sb strings.Builder
	sb.Grow(inner + 32)
	st := sgr{sb: &sb}
	st.set(th.Border)
	sb.WriteString("╭")

	// One dash next to the left corner; the rest is shared by the title, the
	// info string and the filling dashes.
	room := inner - 1
	infoSeg := ""
	if info != "" {
		infoSeg = segment(sanitizeLabel(info), &room)
	}
	titleSeg := ""
	if title != "" {
		titleSeg = segment(sanitizeLabel(title), &room)
	}

	if inner >= 1 {
		sb.WriteString("─")
	}
	if titleSeg != "" {
		st.set(th.Title)
		sb.WriteString(titleSeg)
		st.set(th.Border)
	}
	if room > 0 {
		sb.WriteString(strings.Repeat("─", room))
	}
	if infoSeg != "" {
		st.set(th.Text)
		sb.WriteString(infoSeg)
		st.set(th.Border)
	}
	sb.WriteString("╮")
	st.reset()
	return sb.String()
}

// segment renders s as " s ", truncating it to the remaining room and
// returning "" when there is no room. room shrinks by the segment's width.
func segment(s string, room *int) string {
	if *room < 3 {
		return ""
	}
	w := ansiWidth(s)
	if w > *room-2 {
		s = ansiTruncate(s, *room-2)
		w = ansiWidth(s)
	}
	if w <= 0 {
		return ""
	}
	*room -= w + 2
	return " " + s + " "
}

// blankBlock is the fallback for boxes too small to frame.
func blankBlock(width, height int) string {
	line := strings.Repeat(" ", width)
	var sb strings.Builder
	sb.Grow((width + 1) * height)
	sb.WriteString(line)
	for i := 1; i < height; i++ {
		sb.WriteByte('\n')
		sb.WriteString(line)
	}
	return sb.String()
}

// sanitizeLabel makes a string safe for a single frame line: escape sequences
// are stripped, a line break or tab becomes a space so the text keeps its shape
// instead of moving the cursor to another row or column, and every other
// control character is dropped.
func sanitizeLabel(s string) string {
	return mapControls(ansi.Strip(s), ' ', false)
}

// sanitizeContent makes a content line safe for the frame: a tab becomes a
// space, and carriage returns and other control characters are dropped. ESC is
// kept, so content can style itself.
func sanitizeContent(s string) string {
	return mapControls(s, ' ', true)
}

// mapControls rewrites control characters in s: a tab or a line break becomes
// replacement, and every other C0 control and DEL is dropped (ESC is kept when
// keepESC is set). Strings that need no change are returned as they are,
// without allocating.
func mapControls(s string, replacement byte, keepESC bool) string {
	clean := true
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 || c == 0x7f {
			if c == 0x1b && keepESC {
				continue
			}
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	var sb strings.Builder
	sb.Grow(len(s))
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\t' || c == '\n':
			sb.WriteByte(replacement)
		case c < 0x20 || c == 0x7f:
			if c == 0x1b && keepESC {
				sb.WriteByte(c)
			}
			// every other control character is dropped
		default:
			sb.WriteByte(c)
		}
	}
	return sb.String()
}
