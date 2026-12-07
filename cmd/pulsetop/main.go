// Command pulsetop is a minimal, fast system monitor for the terminal.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jackc0re/pulsetop/internal/collect"
	"github.com/jackc0re/pulsetop/internal/config"
	"github.com/jackc0re/pulsetop/internal/sensors"
	"github.com/jackc0re/pulsetop/internal/ui"
	"github.com/jackc0re/pulsetop/internal/ui/widgets"
)

// version is what -version prints.
const version = "0.1.0"

// The refresh interval is clamped to the range the +/- keys walk through, so a
// hand-typed -refresh can never ask for more than the collectors can deliver.
const (
	minRefresh = 250 * time.Millisecond
	maxRefresh = 5 * time.Second
)

// -dump renders at the size the dashboard is designed for.
const (
	dumpWidth  = 120
	dumpHeight = 40
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "pulsetop:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg := loadConfig(os.Stderr)
	registerPreferences(flag.CommandLine, &cfg)
	lhmURL := flag.String("lhm-url", sensors.DefaultLHMURL, "LibreHardwareMonitor data.json URL")
	noLHM := flag.Bool("no-lhm", false, "do not read temperatures from LibreHardwareMonitor")
	showVersion := flag.Bool("version", false, "print the version and exit")
	dump := flag.Int("dump", 0, "debug: print N frames at 120x40, one second apart, and exit")
	flag.Parse()

	theme, err := selectedTheme(cfg.Theme)
	if err != nil {
		return err
	}
	if *showVersion {
		fmt.Println("pulsetop " + version)
		return nil
	}
	cfg.Refresh = clampRefresh(cfg.Refresh)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	collectors := []collect.Collector{
		collect.NewCPU(),
		collect.NewMem(),
		collect.NewDisk(),
		collect.NewNet(),
		collect.NewGPU(),
		collect.NewProcs(),
		collect.NewDiskIO(),
	}
	if !*noLHM {
		collectors = append(collectors, &collect.Temps{Src: sensors.NewLHM(*lhmURL, time.Second)})
	}
	hub := collect.NewHub(cfg.Refresh, collectors...)
	hub.Run(ctx)

	// Only preferences changed live are written back, so a one-off flag such
	// as -theme never overwrites the saved value unless the user changed it.
	start := cfg
	model := ui.NewWithOptions(hub, ui.Options{
		Theme:              theme,
		Layout:             cfg.Layout,
		Version:            version,
		KeepTerminalColors: cfg.Background == "terminal",
		OnChange: func(theme string, refresh time.Duration, layout string) {
			cfg.Theme, cfg.Refresh, cfg.Layout = theme, refresh, layout
		},
	})
	if *dump > 0 {
		return dumpFrames(model, *dump)
	}

	program := tea.NewProgram(model, tea.WithContext(ctx))
	_, err = program.Run()
	if changed := changedPreferences(start, cfg); len(changed) > 0 {
		if saveErr := config.Update(changed); saveErr != nil {
			fmt.Fprintln(os.Stderr, "pulsetop: warning: save config:", saveErr)
		}
	}
	return programError(err)
}

// changedPreferences is the config keys whose live value differs from the one
// pulsetop started with.
func changedPreferences(start, now config.Config) map[string]string {
	changed := map[string]string{}
	if now.Theme != start.Theme {
		changed["theme"] = now.Theme
	}
	if now.Refresh != start.Refresh {
		changed["refresh"] = now.Refresh.String()
	}
	if now.Layout != start.Layout {
		changed["layout"] = now.Layout
	}
	return changed
}

func loadConfig(stderr io.Writer) config.Config {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(stderr, "pulsetop: warning: load config:", err)
		return config.Defaults()
	}
	if _, ok := widgets.ThemeByName(cfg.Theme); !ok {
		fallback := config.Defaults().Theme
		fmt.Fprintf(stderr, "pulsetop: warning: unknown config theme %q, using %s\n", cfg.Theme, fallback)
		cfg.Theme = fallback
	}
	return cfg
}

func registerPreferences(flags *flag.FlagSet, cfg *config.Config) {
	flags.StringVar(&cfg.Theme, "theme", cfg.Theme, "color theme: "+themeNames())
	flags.Func("layout", "screen layout: focus or dashboard (current: "+cfg.Layout+")", func(layout string) error {
		if layout != "focus" && layout != "dashboard" {
			return fmt.Errorf("unknown layout %q (valid layouts: focus, dashboard)", layout)
		}
		cfg.Layout = layout
		return nil
	})
	flags.DurationVar(&cfg.Refresh, "refresh", cfg.Refresh, "refresh interval, clamped to 250ms-5s")
	flags.BoolFunc("term-bg", "keep the terminal's own background and text colors instead of the theme's", func(string) error {
		cfg.Background = "terminal"
		return nil
	})
}

func selectedTheme(name string) (widgets.Theme, error) {
	if theme, ok := widgets.ThemeByName(name); ok {
		return theme, nil
	}
	return widgets.Theme{}, fmt.Errorf("unknown theme %q (valid themes: %s)", name, themeNames())
}

func themeNames() string {
	themes := widgets.Themes()
	names := make([]string, len(themes))
	for i, theme := range themes {
		names[i] = theme.Name
	}
	return strings.Join(names, ", ")
}

// clampRefresh keeps the interval inside the range the interface and the
// collectors can follow.
func clampRefresh(d time.Duration) time.Duration {
	return min(max(d, minRefresh), maxRefresh)
}

// programError turns Bubble Tea's exit status into ours: a clean quit, a ctrl+c
// interrupt and the cancellation of our own context are success. Everything
// else — a killed program (which wraps its cause, e.g. a recovered panic) or any
// other error — is reported and makes the process exit 1.
func programError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, tea.ErrInterrupted), errors.Is(err, context.Canceled):
		return nil
	default:
		return err
	}
}

// dumpFrames prints n rendered frames a second apart with the real collectors,
// so the dashboard can be inspected without an interactive terminal.
func dumpFrames(model *ui.Model, n int) error {
	model.SetSize(dumpWidth, dumpHeight)
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	for i := 1; i <= n; i++ {
		time.Sleep(time.Second)
		model.Refresh()
		fmt.Fprintf(out, "frame %d/%d (%dx%d)\n%s\n\n", i, n, dumpWidth, dumpHeight, model.View().Content)
	}
	return nil
}
