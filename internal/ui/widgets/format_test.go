package widgets

import (
	"image/color"
	"math"
	"testing"
)

func TestPercent(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0, "  0%"},
		{7, "  7%"},
		{7.4, "  7%"},
		{7.6, "  8%"},
		{42, " 42%"},
		{99.6, "100%"},
		{100, "100%"},
		{120, "100%"},
		{-3, "  0%"},
		{math.NaN(), "  0%"},
	}
	for _, c := range cases {
		got := Percent(c.in)
		if got != c.want {
			t.Errorf("Percent(%v) = %q, want %q", c.in, got, c.want)
		}
		if len(got) != 4 {
			t.Errorf("Percent(%v) = %q, want 4 bytes", c.in, got)
		}
	}
}

func TestHumanBytes(t *testing.T) {
	const (
		kib = 1024
		mib = kib * 1024
		gib = mib * 1024
		tib = gib * 1024
	)
	cases := []struct {
		in   uint64
		want string
	}{
		{0, "0B"},
		{1, "1B"},
		{512, "512B"},
		{1023, "1023B"},
		{kib, "1.0K"},
		{1536, "1.5K"},
		{10 * kib, "10.0K"},
		{102399, "100K"},
		{mib, "1.0M"},
		{12345678, "11.8M"},
		{3 * gib / 2, "1.5G"},
		{8 * gib, "8.0G"},
		{tib, "1.0T"},
		{12 * tib / 10, "1.2T"},
	}
	for _, c := range cases {
		got := HumanBytes(c.in)
		if got != c.want {
			t.Errorf("HumanBytes(%d) = %q, want %q", c.in, got, c.want)
		}
		if n := len(got); n > 5 {
			t.Errorf("HumanBytes(%d) = %q, %d chars > 5", c.in, got, n)
		}
	}
	if got := HumanBytes(math.MaxUint64); len(got) > 5 {
		t.Errorf("HumanBytes(MaxUint64) = %q, too long", got)
	}
}

func TestHumanRate(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0, "0 B/s"},
		{-5, "0 B/s"},
		{0.4, "0 B/s"},
		{math.NaN(), "0 B/s"},
		{999, "999 B/s"},
		// Rates are decimal: 1 KB/s is exactly 1000 B/s.
		{1000, "1.0 KB/s"},
		{1024, "1.0 KB/s"},
		{12615, "12.6 KB/s"},
		{1e6, "1.0 MB/s"},
		{1258291.2, "1.3 MB/s"},
		{1.5e9, "1.5 GB/s"},
	}
	for _, c := range cases {
		if got := HumanRate(c.in); got != c.want {
			t.Errorf("HumanRate(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestShortNumberKeepsBudget(t *testing.T) {
	for _, v := range []float64{0, 1, 9.94, 9.96, 10, 99.94, 99.96, 100, 999.9} {
		s := shortNumber(v)
		if len(s) > 4 {
			t.Errorf("shortNumber(%v) = %q (%d chars), want at most 4", v, s, len(s))
		}
	}
}

func TestDefaultTheme(t *testing.T) {
	th := DefaultTheme()
	singles := map[string]color.Color{
		"Border": th.Border,
		"Title":  th.Title,
		"Text":   th.Text,
		"Muted":  th.Muted,
	}
	for name, c := range singles {
		if c == nil {
			t.Errorf("DefaultTheme().%s is nil", name)
		}
	}
	grads := map[string][]color.Color{
		"CPU":     th.CPU,
		"GPU":     th.GPU,
		"Mem":     th.Mem,
		"NetDown": th.NetDown,
		"NetUp":   th.NetUp,
		"Temp":    th.Temp,
		"Disk":    th.Disk,
	}
	for name, g := range grads {
		if len(g) < 2 {
			t.Errorf("DefaultTheme().%s has %d stops, want at least 2", name, len(g))
		}
		for i, c := range g {
			if c == nil {
				t.Errorf("DefaultTheme().%s[%d] is nil", name, i)
			}
		}
	}
}

// TestHumanBytesCarriesOver checks that the unit is chosen after rounding: a
// value that rounds up into the next unit must not print as "1024K".
func TestHumanBytesCarriesOver(t *testing.T) {
	cases := []struct {
		in   uint64
		want string
	}{
		{1048525, "1.0M"},    // 1023.95 KiB
		{1048575, "1.0M"},    // 1023.999 KiB
		{1073741823, "1.0G"}, // 1023.999 MiB
		{1073741824, "1.0G"},
		{1048575 * 1024, "1.0G"},
	}
	for _, c := range cases {
		if got := HumanBytes(c.in); got != c.want {
			t.Errorf("HumanBytes(%d) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestHumanRateCarriesOver is the same for rates, where the smallest unit is
// "B/s" and a value below 1000 is printed without decimals.
func TestHumanRateCarriesOver(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{999.4, "999 B/s"},
		{999.5, "1.0 KB/s"}, // rounds up to 1000 B/s: carry into KB/s
		{1023.4, "1.0 KB/s"},
		{999999, "1.0 MB/s"}, // 999.999 KB/s rounds up
		{1499999, "1.5 MB/s"},
		{999999999, "1.0 GB/s"},
	}
	for _, c := range cases {
		if got := HumanRate(c.in); got != c.want {
			t.Errorf("HumanRate(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestHumanFormatAbsurdInput keeps the output short and finite for values no
// terminal should ever have to spell out.
func TestHumanFormatAbsurdInput(t *testing.T) {
	for _, v := range []float64{math.MaxFloat64, math.Inf(1), 1e300, 1e40} {
		got := HumanRate(v)
		if got != ">999 EB/s" {
			t.Errorf("HumanRate(%v) = %q, want %q", v, got, ">999 EB/s")
		}
		if len(got) > 10 {
			t.Errorf("HumanRate(%v) = %q is %d chars, want at most 10", v, got, len(got))
		}
	}
	for _, v := range []float64{math.Inf(-1), math.NaN(), -1, 0} {
		if got := HumanRate(v); got != "0 B/s" {
			t.Errorf("HumanRate(%v) = %q, want %q", v, got, "0 B/s")
		}
	}
	// uint64 cannot leave the exa range, but it must still stay within budget.
	if got := HumanBytes(math.MaxUint64); got != "16.0E" {
		t.Errorf("HumanBytes(MaxUint64) = %q, want %q", got, "16.0E")
	}
	for _, pct := range []float64{0, 42, 100} {
		if got := Percent(pct); len(got) != 4 {
			t.Errorf("Percent(%v) = %q, want 4 chars", pct, got)
		}
	}
}
