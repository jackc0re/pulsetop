package widgets

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

// checkGolden compares the ANSI-stripped form of got against
// testdata/name.golden. Colors are not part of the golden files: they are
// asserted separately, and the structure is what a reader has to be able to see
// in a diff.
func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	plain := ansi.Strip(got)
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatalf("create testdata: %v", err)
		}
		if err := os.WriteFile(path, []byte(plain), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v (run go test -update)", path, err)
	}
	if w := strings.ReplaceAll(string(want), "\r\n", "\n"); w != plain {
		t.Errorf("%s does not match\n--- want ---\n%s\n--- got ---\n%s", path, w, plain)
	}
}

// checkWidth asserts that out holds exactly rows lines of exactly width cells.
func checkWidth(t *testing.T, what, out string, width, rows int) {
	t.Helper()
	lines := strings.Split(out, "\n")
	if len(lines) != rows {
		t.Fatalf("%s has %d lines, want %d", what, len(lines), rows)
	}
	for i, line := range lines {
		if w := ansi.StringWidth(line); w != width {
			t.Errorf("%s line %d is %d cells wide, want %d: %q", what, i, w, width, ansi.Strip(line))
		}
	}
}

// ramp returns n evenly rising values between 0 and top.
func ramp(n int, top float64) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = top * float64(i) / float64(n-1)
	}
	return out
}

func TestGolden(t *testing.T) {
	th := DefaultTheme()
	long := "volume C: NTFS 931.5G, 412.9G free\n" +
		strings.Repeat("a line of content that does not fit the box ", 2) +
		"\nlast line"
	ansiContent := "\x1b[38;2;46;227;107m 12.3%\x1b[39m cpu\n" +
		"\x1b[1mbold\x1b[0m and plain"

	cases := []struct {
		name          string
		out           string
		width, height int // 0: not a rectangular widget
	}{
		{"meter-0", Meter(40, 0, th.CPU, th), 40, 1},
		{"meter-37", Meter(40, 37, th.CPU, th), 40, 1},
		{"meter-100", Meter(40, 100, th.CPU, th), 40, 1},
		{"graph-ramp", Graph(ramp(40, 100), 20, 6, 100, th.CPU), 20, 6},
		{"graph-few", Graph([]float64{10, 40, 90, 20, 60, 30, 75}, 20, 4, 100, th.NetDown), 20, 4},
		{"graph-auto", Graph([]float64{3, 7, 1, 9, 4, 8, 2, 6, 5, 5}, 10, 3, 0, th.Mem), 10, 3},
		{"graph-inverted", GraphInverted(ramp(40, 100), 20, 6, 100, th.NetUp), 20, 6},
		{"box-long", Box("disks", long, 24, 6, th), 24, 6},
		{"box-short", Box("mem", "used  12.3G\nfree   3.4G", 24, 5, th), 24, 5},
		{"box-ansi", Box("cpu", ansiContent, 24, 5, th), 24, 5},
		{"box-info", BoxWithInfo("cpu", "42%", "total   42%\nload     1.8", 24, 5, th), 24, 5},
		{"box-narrow", Box("a rather long panel title", "x", 12, 3, th), 12, 3},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			checkGolden(t, c.name, c.out)
			checkWidth(t, c.name, c.out, c.width, c.height)
		})
	}
}

// sgrRe matches the foreground color sequences the widgets emit, capturing the
// 24-bit channels, and the reset.
var sgrRe = regexp.MustCompile(`\[38;2;(\d+);(\d+);(\d+)m|\[39m`)

// colorRuns summarizes out as "color*cells" runs. A stripped meter is 40
// identical blocks whatever it is filled to, so the runs file is what actually
// pins its gradient down.
func colorRuns(out string) string {
	var runs []string
	add := func(c string, n int) {
		if n <= 0 {
			return
		}
		if c == "" {
			c = "default"
		}
		if len(runs) > 0 && strings.HasPrefix(runs[len(runs)-1], c+"*") {
			// merge with the previous run of the same color
			var prev int
			if _, err := fmt.Sscanf(runs[len(runs)-1], c+"*%d", &prev); err == nil {
				runs[len(runs)-1] = fmt.Sprintf("%s*%d", c, prev+n)
				return
			}
		}
		runs = append(runs, fmt.Sprintf("%s*%d", c, n))
	}
	locs := sgrRe.FindAllStringSubmatchIndex(out, -1)
	cur, pos := "", 0
	for _, m := range locs {
		add(cur, ansi.StringWidth(out[pos:m[0]]))
		if m[2] >= 0 {
			r, g, b := out[m[2]:m[3]], out[m[4]:m[5]], out[m[6]:m[7]]
			cur = "#" + hexPair(r) + hexPair(g) + hexPair(b)
		} else {
			cur = ""
		}
		pos = m[1]
	}
	add(cur, ansi.StringWidth(out[pos:]))
	return strings.Join(runs, " ")
}

// hexPair left-pads a decimal channel value to two hex digits.
func hexPair(dec string) string {
	n, err := strconv.Atoi(dec)
	if err != nil {
		n = 0
	}
	s := strconv.FormatInt(int64(n), 16)
	if len(s) < 2 {
		s = "0" + s
	}
	return s
}

func TestGoldenColorRuns(t *testing.T) {
	th := DefaultTheme()
	for _, c := range []struct {
		name string
		out  string
	}{
		{"meter-0", Meter(40, 0, th.CPU, th)},
		{"meter-37", Meter(40, 37, th.CPU, th)},
		{"meter-100", Meter(40, 100, th.CPU, th)},
	} {
		t.Run(c.name, func(t *testing.T) {
			checkGolden(t, c.name+".runs", colorRuns(c.out))
		})
	}
}
