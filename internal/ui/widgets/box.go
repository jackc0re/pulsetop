package widgets

import "strings"

// Box draws a rounded frame of exactly width x height cells around content,
// with the title embedded in the top border: "╭─ cpu ──────╮".
//
// The frame is drawn in th.Border, the title in th.Title and the content in
// th.Text. Content lines may carry ANSI sequences of their own; they are
// truncated and padded ANSI-aware to the inner width, and content lines beyond
// height-2 are dropped. A title too long for the border is truncated.
//
// A box narrower or lower than 2x2 has no room for a frame and yields a blank
// block of the requested size.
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
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var sb strings.Builder
	sb.Grow((width + 16) * height)
	sb.WriteString(topBorder(title, info, inner, th))

	st := sgr{sb: &sb}
	pad := strings.Repeat(" ", inner)
	for r := 0; r < height-2; r++ {
		sb.WriteByte('\n')
		st.forget() // the previous line may have left a color on
		st.set(th.Border)
		sb.WriteString("│")
		st.forget() // content may open sequences of its own
		st.set(th.Text)
		if r < len(lines) {
			sb.WriteString(fitLine(lines[r], inner))
		} else {
			sb.WriteString(pad)
		}
		st.reset()
		st.forget()
		st.set(th.Border)
		sb.WriteString("│")
	}

	sb.WriteByte('\n')
	st.set(th.Border)
	sb.WriteString("╰")
	sb.WriteString(strings.Repeat("─", inner))
	sb.WriteString("╯")
	st.reset()
	return sb.String()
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
		infoSeg = segment(info, &room)
	}
	titleSeg := ""
	if title != "" {
		titleSeg = segment(title, &room)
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
