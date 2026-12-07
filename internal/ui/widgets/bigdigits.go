package widgets

import (
	"image/color"
	"strings"
	"unicode/utf8"
)

// Each glyph row has three bits, from left to right.
var digitRows = [...][5]uint8{
	{0b111, 0b101, 0b101, 0b101, 0b111}, // 0
	{0b110, 0b010, 0b010, 0b010, 0b111}, // 1
	{0b111, 0b001, 0b111, 0b100, 0b111}, // 2
	{0b111, 0b001, 0b111, 0b001, 0b111}, // 3
	{0b101, 0b101, 0b111, 0b001, 0b001}, // 4
	{0b111, 0b100, 0b111, 0b001, 0b111}, // 5
	{0b111, 0b100, 0b111, 0b101, 0b111}, // 6
	{0b111, 0b001, 0b001, 0b001, 0b001}, // 7
	{0b111, 0b101, 0b111, 0b101, 0b111}, // 8
	{0b111, 0b101, 0b111, 0b001, 0b111}, // 9
}

func digitGlyph(r rune) [5]uint8 {
	switch {
	case r >= '0' && r <= '9':
		return digitRows[r-'0']
	case r == '%':
		return [5]uint8{0b101, 0b001, 0b010, 0b100, 0b101}
	case r == '.':
		return [5]uint8{0, 0, 0, 0, 0b010}
	default:
		return [5]uint8{}
	}
}

// BigDigitsWidth returns the cell width of BigDigits and BigDigitsCompact.
func BigDigitsWidth(s string) int {
	return max(0, utf8.RuneCountInString(s)*8-2)
}

// BigDigits renders digits, percent signs, periods and spaces in a 3×5 font,
// with two cells per pixel and one blank pixel between glyphs. Unsupported
// characters occupy a blank glyph. Empty input returns an empty string.
func BigDigits(s string, c color.Color) string { return bigDigits(s, c, 1) }

// BigDigitsCompact packs pairs of pixel rows into half blocks, producing
// three rows at the same width as BigDigits.
func BigDigitsCompact(s string, c color.Color) string { return bigDigits(s, c, 2) }

func bigDigits(s string, c color.Color, rowStep int) string {
	if s == "" {
		return ""
	}
	pixels := [...]string{"  ", "▀▀", "▄▄", "██"}
	var sb strings.Builder
	st := sgr{sb: &sb}
	for y := 0; y < 5; y += rowStep {
		if y > 0 {
			sb.WriteByte('\n')
		}
		for i, r := range s {
			if i > 0 {
				sb.WriteString(pixels[0])
			}
			glyph := digitGlyph(r)
			top, bottom := glyph[y], glyph[y]
			if rowStep == 2 {
				bottom = 0
				if y+1 < len(glyph) {
					bottom = glyph[y+1]
				}
			}
			for shift := 2; shift >= 0; shift-- {
				pixel := (top>>shift)&1 | ((bottom>>shift)&1)<<1
				if pixel != 0 {
					st.set(c)
				}
				sb.WriteString(pixels[pixel])
			}
		}
		st.reset()
	}
	return sb.String()
}
