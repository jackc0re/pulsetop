package widgets

import (
	"image/color"
	"strings"
)

// DigitRows is the height of Digits: three rows of heavy box-drawing lines,
// which read like a digital readout instead of a pixel font.
const DigitRows = 3

// lineDigits are four cells wide each, so a number does not jitter sideways as
// its value changes.
var lineDigits = [10][DigitRows]string{
	{"┏━━┓", "┃  ┃", "┗━━┛"}, // 0
	{"╺┓  ", " ┃  ", "╺┻╸ "}, // 1
	{"╺━━┓", "┏━━┛", "┗━━╸"}, // 2
	{"╺━━┓", " ━━┫", "╺━━┛"}, // 3
	{"╻  ╻", "┗━━┫", "   ╹"}, // 4
	{"┏━━╸", "┗━━┓", "╺━━┛"}, // 5
	{"┏━━╸", "┣━━┓", "┗━━┛"}, // 6
	{"╺━━┓", "   ┃", "   ╹"}, // 7
	{"┏━━┓", "┣━━┫", "┗━━┛"}, // 8
	{"┏━━┓", "┗━━┫", "╺━━┛"}, // 9
}

// glyphRows supports the characters used in numeric readouts. Anything else
// is drawn as a space.
func glyphRows(r rune) [DigitRows]string {
	switch {
	case r >= '0' && r <= '9':
		return lineDigits[r-'0']
	case r == '.':
		return [DigitRows]string{" ", " ", "╸"}
	case r == '°':
		return [DigitRows]string{"┏┓", "┗┛", "  "}
	case r == '-':
		return [DigitRows]string{"    ", "╺━━╸", "    "}
	default:
		return [DigitRows]string{"  ", "  ", "  "}
	}
}

// DigitsWidth is the cell width of Digits(s): glyphs with one blank column
// between them.
func DigitsWidth(s string) int {
	n, glyphs := 0, 0
	for _, r := range s {
		n += len([]rune(glyphRows(r)[0]))
		glyphs++
	}
	if glyphs == 0 {
		return 0
	}
	return n + glyphs - 1
}

// Digits renders s DigitRows rows tall in heavy box-drawing lines, joined by
// newlines and colored c. Percent signs and units are left to the caller, who
// writes them as ordinary text beside the number. Empty input returns "".
func Digits(s string, c color.Color) string {
	if s == "" {
		return ""
	}
	var sb strings.Builder
	st := sgr{sb: &sb}
	for row := range DigitRows {
		if row > 0 {
			sb.WriteByte('\n')
		}
		st.set(c)
		i := 0
		for _, r := range s {
			if i > 0 {
				sb.WriteByte(' ')
			}
			sb.WriteString(glyphRows(r)[row])
			i++
		}
		st.reset()
	}
	return sb.String()
}
