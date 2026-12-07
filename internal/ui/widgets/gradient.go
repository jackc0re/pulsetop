package widgets

import (
	"image/color"
	"math"

	"github.com/charmbracelet/x/ansi"
	"github.com/lucasb-eyer/go-colorful"
)

// Gradient returns the color at position t along stops.
//
// t is clamped to 0..1 (NaN counts as 0) and the color is interpolated in
// CIELAB, which keeps the midpoint of green→red a saturated yellow instead of
// the muddy brown an sRGB interpolation produces. t=0 and t=1 return exactly
// the first and last stop. An empty slice returns nil, which the widgets draw
// as the terminal's default color ("no color"); a nil entry in stops means the
// same and is skipped, and a single stop returns that stop everywhere.
//
// When any stop uses the terminal's ANSI palette, the stops are evenly spaced
// and the nearest one wins, with ties going to the higher stop. The terminal
// controls those colors, so their RGB values are unavailable for blending.
//
// Gradient converts the stops on every call. A widget that colors many cells
// converts them once instead: see palette.
func Gradient(stops []color.Color, t float64) color.Color {
	return paletteOf(stops).at(t)
}

// palette is a gradient whose stops are already converted to the interpolation
// space, so a widget that asks for many colors pays for the conversion once per
// render rather than once per cell.
type palette struct {
	stops []color.Color // stops without the nil entries
	rgbs  []rgb         // preconverted truecolor stops for atRGB
	lab   []lab         // stops converted to CIELAB once
	step  bool          // select a whole stop when the gradient uses ANSI colors
}

// lab is a CIE L*a*b* color. Interpolating here and converting back once per
// lookup is much cheaper than colorful's BlendLab, which converts both stops on
// every call.
type lab struct{ l, a, b float64 }

// paletteOf prepares stops for repeated lookups. Nil entries are dropped, so a
// zero Theme or a partly filled gradient can draw without color.
func paletteOf(stops []color.Color) palette {
	n := 0
	for _, c := range stops {
		if c != nil {
			n++
		}
	}
	if n != len(stops) {
		if n == 0 {
			return palette{}
		}
		kept := make([]color.Color, 0, n)
		for _, c := range stops {
			if c != nil {
				kept = append(kept, c)
			}
		}
		stops = kept
	}
	p := palette{stops: stops}
	if n == 0 {
		return p
	}
	for _, c := range stops {
		if basic, ok := c.(ansi.BasicColor); ok && basic <= ansi.BrightWhite {
			p.step = true
			return p
		}
	}
	p.rgbs = make([]rgb, n)
	for i, c := range stops {
		p.rgbs[i] = rgbOf(c)
	}
	if n == 1 {
		return p
	}
	p.lab = make([]lab, n)
	for i, c := range stops {
		cc, ok := c.(colorful.Color)
		if !ok {
			cc, _ = colorful.MakeColor(c) // out-of-gamut colors clamp to sRGB
		}
		l, a, b := cc.Lab()
		p.lab[i] = lab{l: l, a: a, b: b}
	}
	return p
}

// hasColor reports whether the gradient has any stop to draw with.
func (p palette) hasColor() bool { return len(p.stops) > 0 }

// nearestStop is used only for stepped palettes, which always have a stop.
func (p palette) nearestStop(t float64) int {
	last := len(p.stops) - 1
	if math.IsNaN(t) || t <= 0 {
		return 0
	}
	if t >= 1 {
		return last
	}
	return int(t*float64(last) + 0.5)
}

// at returns the color at t along the gradient. See Gradient.
func (p palette) at(t float64) color.Color {
	if p.step {
		return p.stops[p.nearestStop(t)]
	}
	switch len(p.stops) {
	case 0:
		return nil
	case 1:
		return p.stops[0]
	}
	if math.IsNaN(t) || t <= 0 {
		return p.stops[0]
	}
	if t >= 1 {
		return p.stops[len(p.stops)-1]
	}
	pos := t * float64(len(p.stops)-1)
	i := int(pos)
	frac := pos - float64(i)
	if frac == 0 {
		return p.stops[i]
	}
	from, to := p.lab[i], p.lab[i+1]
	return colorful.Lab(
		from.l+frac*(to.l-from.l),
		from.a+frac*(to.a-from.a),
		from.b+frac*(to.b-from.b),
	).Clamped() // Lab blends can leave the sRGB gamut
}

// atRGB is at in the allocation-free form widgets use per cell. ok is false when
// the gradient has no color, in which case nothing should be emitted.
func (p palette) atRGB(t float64) (c rgb, ok bool) {
	if p.step {
		return rgbOf(p.stops[p.nearestStop(t)]), true
	}
	switch len(p.rgbs) {
	case 0:
		return rgb{}, false
	case 1:
		return p.rgbs[0], true
	}
	if math.IsNaN(t) || t <= 0 {
		return p.rgbs[0], true
	}
	if t >= 1 {
		return p.rgbs[len(p.rgbs)-1], true
	}
	pos := t * float64(len(p.rgbs)-1)
	i := int(pos)
	frac := pos - float64(i)
	if frac == 0 {
		return p.rgbs[i], true
	}
	from, to := p.lab[i], p.lab[i+1]
	r, g, b := colorful.Lab(
		from.l+frac*(to.l-from.l),
		from.a+frac*(to.a-from.a),
		from.b+frac*(to.b-from.b),
	).Clamped().RGB255() // out-of-gamut values would wrap in uint8
	return rgb{r: r, g: g, b: b}, true
}
