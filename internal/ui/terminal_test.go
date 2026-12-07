package ui

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc0re/pulsetop/internal/ui/widgets"
)

func TestTerminalThemeView(t *testing.T) {
	th, ok := widgets.ThemeByName("terminal")
	if !ok {
		t.Fatal("terminal theme is missing")
	}
	sgr := regexp.MustCompile("\x1b\\[([0-9;]*)m")
	palette := regexp.MustCompile(`^(?:0|1|22|3[0-79]|4[0-79]|9[0-7]|10[0-7])$`)
	for _, mode := range []layoutMode{focusMode, dashboardMode} {
		for _, size := range [][2]int{{80, 24}, {160, 50}} {
			for _, keep := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%dx%d/keep=%t", mode, size[0], size[1], keep), func(t *testing.T) {
					src := &fakeSource{snap: testSnapshot(), interval: time.Second}
					m := NewWithOptions(src, Options{Theme: th, Layout: string(mode), KeepTerminalColors: keep})
					m.SetSize(size[0], size[1])
					src.snap.Time = src.snap.Time.Add(src.interval)
					m.Refresh()

					for _, help := range []bool{false, true} {
						if help {
							pressKey(m, "h")
						}
						view := m.View()
						if view.BackgroundColor != nil || view.ForegroundColor != nil {
							t.Fatalf("view sets terminal defaults: %v, %v", view.BackgroundColor, view.ForegroundColor)
						}
						rows := strings.Split(view.Content, "\n")
						if len(rows) != size[1] {
							t.Fatalf("got %d rows, want %d", len(rows), size[1])
						}
						for i, row := range rows {
							if w := width(row); w != size[0] {
								t.Errorf("row %d is %d cells wide, want %d", i, w, size[0])
							}
						}
						codes := sgr.FindAllStringSubmatch(view.Content, -1)
						if len(codes) == 0 || !strings.Contains(view.Content, "\x1b[90m") {
							t.Fatal("view has no ANSI palette styling")
						}
						for _, code := range codes {
							for _, param := range strings.Split(code[1], ";") {
								if !palette.MatchString(param) {
									t.Fatalf("unexpected SGR sequence %q", code[0])
								}
							}
						}
						if help && !strings.Contains(plain(view.Content), "theme terminal") {
							t.Error("help overlay is missing the current theme")
						}
					}
				})
			}
		}
	}
}

func TestTerminalCoreTilesAndOverlay(t *testing.T) {
	th, _ := widgets.ThemeByName("terminal")
	m := NewWithOptions(&fakeSource{snap: testSnapshot(), interval: time.Second}, Options{Theme: th})
	got := m.coreTiles([]float64{10, 50, 90}, 3, 1)[0]
	want := "\x1b[30;102m 10%\x1b[0m \x1b[30;103m 50%\x1b[0m \x1b[97;41m 90%\x1b[0m"
	if got != want {
		t.Errorf("tiles = %q, want %q", got, want)
	}
	tile := m.coreTiles([]float64{90}, 1, 1)[0]
	row := overlayBox([]string{"  " + tile + "  "}, []string{"[]"}, 1, 0)[0]
	if !strings.Contains(row, "[]\x1b[0m\x1b[97;41m90%") {
		t.Errorf("overlay did not reopen both tile colors: %q", row)
	}
}

func TestActiveTerminalColor(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"\x1b[34mtext", "\x1b[34m"},
		{"\x1b[94m\x1b[1mtext", "\x1b[94;1m"},
		{"\x1b[94m\x1b[1mtext\x1b[22m", "\x1b[94m"},
		{"\x1b[30;103mtext\x1b[39m", "\x1b[103m"},
		{"\x1b[97;41mtext\x1b[49m", "\x1b[97m"},
		{"\x1b[30;103mtext\x1b[0m", ""},
		{"\x1b[90mtext\x1b[39m", ""},
		{"\x1b[1m\x1b[0;30;102m\x1b[31mtext", "\x1b[31;102m"},
		{"\x1b[38;2;1;2;3mtext", "\x1b[38;2;1;2;3m"},
		{"\x1b[30;48;2;9;8;7m 50%", "\x1b[30;48;2;9;8;7m"},
		{"\x1b[1;38;2;1;2;3mA\x1b[22mB", "\x1b[38;2;1;2;3m"},
		{"\x1b[38;5;208mA\x1b[44mB", "\x1b[38;5;208;44m"},
		{"\x1b[38;2;1;2;3mA\x1b[mB", ""},
	} {
		if got := activeColor(tc.input); got != tc.want {
			t.Errorf("activeColor(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestActiveColorDoesNotAllocateForOneColor(t *testing.T) {
	row := "\x1b[38;2;10;20;30m███\x1b[39m \x1b[38;2;40;50;60m██"
	if n := testing.AllocsPerRun(100, func() { _ = activeColor(row) }); n != 0 {
		t.Errorf("activeColor allocated %v times per call", n)
	}
	if got := activeColor(row); got != "\x1b[38;2;40;50;60m" {
		t.Errorf("activeColor = %q", got)
	}
}
