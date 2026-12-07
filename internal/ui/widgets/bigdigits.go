package widgets

import (
	"image/color"
	"strings"
)

// The big-digit font is 7 pixels tall. Digits are 5 pixels wide so a number
// does not jitter sideways as its value changes; the period and space are
// narrower. Each row is a bit mask whose most significant of the glyph's
// width bits is the leftmost pixel.
const glyphHeight = 7

type glyph struct {
	width int
	rows  [glyphHeight]uint8
}

var digitGlyphs = [...]glyph{
	{5, [7]uint8{0b01110, 0b10001, 0b10001, 0b10001, 0b10001, 0b10001, 0b01110}}, // 0
	{5, [7]uint8{0b00100, 0b01100, 0b00100, 0b00100, 0b00100, 0b00100, 0b01110}}, // 1
	{5, [7]uint8{0b01110, 0b10001, 0b00001, 0b00010, 0b00100, 0b01000, 0b11111}}, // 2
	{5, [7]uint8{0b11110, 0b00001, 0b00001, 0b01110, 0b00001, 0b00001, 0b11110}}, // 3
	{5, [7]uint8{0b00010, 0b00110, 0b01010, 0b10010, 0b11111, 0b00010, 0b00010}}, // 4
	{5, [7]uint8{0b11111, 0b10000, 0b11110, 0b00001, 0b00001, 0b10001, 0b01110}}, // 5
	{5, [7]uint8{0b00110, 0b01000, 0b10000, 0b11110, 0b10001, 0b10001, 0b01110}}, // 6
	{5, [7]uint8{0b11111, 0b00001, 0b00010, 0b00100, 0b01000, 0b01000, 0b01000}}, // 7
	{5, [7]uint8{0b01110, 0b10001, 0b10001, 0b01110, 0b10001, 0b10001, 0b01110}}, // 8
	{5, [7]uint8{0b01110, 0b10001, 0b10001, 0b01111, 0b00001, 0b00010, 0b01100}}, // 9
}

var (
	percentGlyph = glyph{5, [7]uint8{0b11001, 0b11001, 0b00010, 0b00100, 0b01000, 0b10011, 0b10011}}
	periodGlyph  = glyph{2, [7]uint8{0, 0, 0, 0, 0, 0b11, 0b11}}
	spaceGlyph   = glyph{3, [7]uint8{}}
)

func glyphOf(r rune) glyph {
	switch {
	case r >= '0' && r <= '9':
		return digitGlyphs[r-'0']
	case r == '%':
		return percentGlyph
	case r == '.':
		return periodGlyph
	default:
		return spaceGlyph
	}
}

// Row counts of the two big-digit sizes. The compact size draws a bold
// version of the font, one pixel wider and taller (see bold).
const (
	BigDigitsRows        = glyphHeight           // BigDigits: one row per pixel row
	BigDigitsCompactRows = (glyphHeight + 2) / 2 // BigDigitsCompact: two pixel rows per row
)

// pixelsWide is the font width of s in pixels, with one blank pixel column
// between glyphs; bold glyphs are one pixel wider each.
func pixelsWide(s string, bold bool) int {
	n, glyphs := 0, 0
	for _, r := range s {
		n += glyphOf(r).width
		if bold {
			n++
		}
		glyphs++
	}
	if glyphs == 0 {
		return 0
	}
	return n + glyphs - 1
}

// BigDigitsWidth returns the cell width of BigDigits(s).
func BigDigitsWidth(s string) int { return 2 * pixelsWide(s, false) }

// BigDigitsCompactWidth returns the cell width of BigDigitsCompact(s).
func BigDigitsCompactWidth(s string) int { return pixelsWide(s, true) }

// bold thickens g by smearing every pixel one step right and one step down,
// so 1-pixel strokes become 2×2. Rendered as half blocks, a stroke is then two
// cells wide and a full row tall, which reads well at four rows.
func bold(g glyph) (width int, rows [glyphHeight + 1]uint8) {
	for y := range rows {
		var above, here uint8
		if y > 0 {
			above = g.rows[y-1]
		}
		if y < glyphHeight {
			here = g.rows[y]
		}
		row := uint16(here | above)
		// A pixel x of the old width is bit w-1-x; in the new width w+1 that
		// position is bit w-x (row<<1) and its right neighbour bit w-1-x (row).
		rows[y] = uint8(row<<1 | row)
	}
	return g.width + 1, rows
}

// BigDigits renders digits, percent signs, periods and spaces in a 5×7 pixel
// font, BigDigitsRows rows tall. A pixel is a full block two cells wide, which
// is close to square in a typical terminal font. Unsupported characters are
// drawn as a space. Empty input returns an empty string.
func BigDigits(s string, c color.Color) string { return bigDigits(s, c, false) }

// BigDigitsCompact renders a bold version of the same font (strokes two
// pixels thick) BigDigitsCompactRows rows tall: each cell holds two pixel rows
// as half blocks and a pixel is one cell wide, so pixels stay square.
func BigDigitsCompact(s string, c color.Color) string { return bigDigits(s, c, true) }

func bigDigits(s string, c color.Color, compact bool) string {
	if s == "" {
		return ""
	}
	type cells struct {
		width int
		rows  [glyphHeight + 1]uint8
	}
	glyphs := make([]cells, 0, len(s))
	for _, r := range s {
		g := glyphOf(r)
		if compact {
			w, rows := bold(g)
			glyphs = append(glyphs, cells{w, rows})
			continue
		}
		var rows [glyphHeight + 1]uint8
		copy(rows[:], g.rows[:])
		glyphs = append(glyphs, cells{g.width, rows})
	}

	step, rows := 1, BigDigitsRows
	if compact {
		step, rows = 2, BigDigitsCompactRows
	}
	var sb strings.Builder
	st := sgr{sb: &sb}
	for row := range rows {
		if row > 0 {
			sb.WriteByte('\n')
		}
		y := row * step
		for i, g := range glyphs {
			if i > 0 {
				writePixel(&sb, &st, c, 0, compact)
			}
			top := g.rows[y]
			var bottom uint8
			if compact {
				bottom = g.rows[y+1]
			}
			for shift := g.width - 1; shift >= 0; shift-- {
				p := (top>>shift)&1 | ((bottom>>shift)&1)<<1
				if !compact && p != 0 {
					p = 3
				}
				writePixel(&sb, &st, c, p, compact)
			}
		}
		st.reset()
	}
	return sb.String()
}

// pixelCells is the cell for pixel value top | bottom<<1. The large size only
// uses the empty and full entries, each written twice.
var pixelCells = [...]string{" ", "▀", "▄", "█"}

func writePixel(sb *strings.Builder, st *sgr, c color.Color, p uint8, compact bool) {
	cell := pixelCells[p]
	if p != 0 {
		st.set(c)
	}
	sb.WriteString(cell)
	if !compact {
		sb.WriteString(cell)
	}
}
