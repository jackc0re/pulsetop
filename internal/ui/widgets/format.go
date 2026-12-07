package widgets

import (
	"math"
	"strconv"
	"strings"
)

// byteUnits and rateUnits are the units HumanBytes and HumanRate step through,
// smallest first. Sizes are binary (1 K = 1024 B), network rates are decimal
// (1 KB/s = 1000 B/s, matching the SI-prefixed label). Both stop at exa, so a
// formatted value always fits the display budget.
var (
	byteUnits = []string{"K", "M", "G", "T", "P", "E"}
	rateUnits = []string{"B/s", "KB/s", "MB/s", "GB/s", "TB/s", "PB/s", "EB/s"}

	// byteBase is binary, rateBase decimal: a "KB/s" label means 1000 B/s.
	byteBase = 1024.0
	rateBase = 1000.0
)

// overflow marks a value that does not fit the largest unit. It is short on
// purpose: the display budget matters more than the exact absurd number.
const overflow = ">999"

// HumanBytes formats a byte count with 1024-based units in at most five
// characters: "0B", "512B", "1.5K", "12.3K", "100K", "7.8G", "1.2T". Values
// below 1 KiB keep their exact byte count.
func HumanBytes(n uint64) string {
	if n < 1024 {
		return strconv.FormatUint(n, 10) + "B"
	}
	num, unit := scaled(float64(n)/byteBase, byteBase, byteUnits)
	return num + unit
}

// HumanRate formats bytes per second for a network counter: "0 B/s",
// "999 B/s", "12.3 KB/s", "1.2 MB/s". Rates use decimal units, so the labels
// mean what they say (1 KB/s = 1000 B/s). Anything below 1 B/s, NaN and -Inf
// render as "0 B/s", and values too large for "EB/s" (including +Inf) as
// ">999 EB/s".
func HumanRate(bytesPerSec float64) string {
	if math.IsNaN(bytesPerSec) || bytesPerSec < 1 {
		return "0 B/s"
	}
	num, unit := scaled(bytesPerSec, rateBase, rateUnits)
	return num + " " + unit
}

// Percent formats a 0–100 percentage in exactly four characters ("  7%",
// " 42%", "100%"). NaN counts as 0 and out-of-range values are clamped.
func Percent(pct float64) string {
	switch {
	case math.IsNaN(pct) || pct <= 0:
		pct = 0
	case pct >= 100:
		pct = 100
	}
	s := strconv.FormatFloat(math.Round(pct), 'f', 0, 64)
	for len(s) < 3 {
		s = " " + s
	}
	return s + "%"
}

// scaled picks the unit for v, which is at least 1 and expressed in the
// smallest unit of units, and returns the number and the unit as separate
// strings so the caller decides about the space between them. base is the step
// between units: 1024 for byte sizes, 1000 for decimal rates.
//
// The unit is chosen after rounding, so a value that rounds up to one whole unit
// steps up instead of printing "1024K": 1048525 bytes is "1.0M", not "1024K".
// The number is at most four characters, and anything that does not fit the
// largest unit (+Inf, NaN or an absurd value) is reported as ">999".
func scaled(v, base float64, units []string) (num, unit string) {
	i := 0
	for v >= base && i < len(units)-1 {
		v /= base
		i++
	}
	last := len(units) - 1
	for {
		if i == last && !(v < 1000) {
			return overflow, units[i]
		}
		num = shortNumber(v)
		r, err := strconv.ParseFloat(num, 64)
		if err != nil || r < base || i == last {
			return num, units[i]
		}
		// Rounding carried into the next unit: 1023.7 K is 1.0 M.
		v /= base
		i++
	}
}

// shortNumber formats a scaled value with one decimal below 100 and none above,
// so the result is at most four characters ("1.5", "12.3", "100"). Rounding up
// into a five-character value falls back to the integer form.
func shortNumber(v float64) string {
	s := strconv.FormatFloat(v, 'f', 1, 64)
	if len(s) > 4 {
		s = strconv.FormatFloat(v, 'f', 0, 64)
	}
	return s
}

// fitLine truncates s to at most w display cells (ANSI-aware) and pads it with
// spaces to exactly w cells.
func fitLine(s string, w int) string {
	if w <= 0 {
		return ""
	}
	sw := ansiWidth(s)
	if sw > w {
		s = ansiTruncate(s, w)
		sw = ansiWidth(s)
	}
	if sw < w {
		s += strings.Repeat(" ", w-sw)
	}
	return s
}
