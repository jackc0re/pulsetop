package widgets

import (
	"math"
	"strconv"
	"strings"
)

// byteUnits and rateUnits are the 1024-based units HumanBytes and HumanRate
// step through, smallest first. Both stop at exa, so a formatted value always
// fits the display budget.
var (
	byteUnits = [...]string{"K", "M", "G", "T", "P", "E"}
	rateUnits = [...]string{"B/s", "KB/s", "MB/s", "GB/s", "TB/s", "PB/s", "EB/s"}
)

// HumanBytes formats a byte count with 1024-based units in at most five
// characters: "0B", "512B", "1.5K", "12.3K", "100K", "7.8G", "1.2T". Values
// below 1 KiB keep their exact byte count.
func HumanBytes(n uint64) string {
	if n < 1024 {
		return strconv.FormatUint(n, 10) + "B"
	}
	v := float64(n) / 1024
	i := 0
	for v >= 1024 && i < len(byteUnits)-1 {
		v /= 1024
		i++
	}
	return shortNumber(v) + byteUnits[i]
}

// HumanRate formats bytes per second for a network counter: "0 B/s",
// "999 B/s", "12.3 KB/s", "1.2 MB/s". Anything below 1 B/s, and NaN, renders as
// "0 B/s".
func HumanRate(bytesPerSec float64) string {
	if math.IsNaN(bytesPerSec) || bytesPerSec < 1 {
		return "0 B/s"
	}
	v := bytesPerSec
	i := 0
	for v >= 1024 && i < len(rateUnits)-1 {
		v /= 1024
		i++
	}
	if i == 0 {
		return strconv.FormatFloat(math.Round(v), 'f', 0, 64) + " " + rateUnits[0]
	}
	return shortNumber(v) + " " + rateUnits[i]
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

// shortNumber formats a scaled value with one decimal below 100 and none
// above, so the result is at most four characters ("1.5", "12.3", "100").
// Rounding up into a five-character value falls back to the integer form.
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
