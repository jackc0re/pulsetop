// Command pulsetop is a minimal, fast system monitor for the terminal.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jackc0re/pulsetop/internal/collect"
	"github.com/jackc0re/pulsetop/internal/sensors"
	"github.com/jackc0re/pulsetop/internal/ui"
)

// version is what -version prints.
const version = "0.1.0"

// minRefresh is the fastest refresh the collectors and the UI support.
const minRefresh = 250 * time.Millisecond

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
	refresh := flag.Duration("refresh", time.Second, "refresh interval (minimum 250ms)")
	lhmURL := flag.String("lhm-url", sensors.DefaultLHMURL, "LibreHardwareMonitor data.json URL")
	noLHM := flag.Bool("no-lhm", false, "do not read temperatures from LibreHardwareMonitor")
	showVersion := flag.Bool("version", false, "print the version and exit")
	dump := flag.Int("dump", 0, "debug: print N frames at 120x40, one second apart, and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("pulsetop " + version)
		return nil
	}
	if *refresh < minRefresh {
		*refresh = minRefresh
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	collectors := []collect.Collector{
		collect.NewCPU(),
		collect.NewMem(),
		collect.NewDisk(),
		collect.NewNet(),
		collect.NewGPU(),
	}
	if !*noLHM {
		collectors = append(collectors, &collect.Temps{Src: sensors.NewLHM(*lhmURL, time.Second)})
	}
	hub := collect.NewHub(*refresh, collectors...)
	hub.Run(ctx)

	model := ui.New(hub)
	if *dump > 0 {
		return dumpFrames(model, *dump)
	}

	program := tea.NewProgram(model, tea.WithContext(ctx))
	if _, err := program.Run(); err != nil && !errors.Is(err, tea.ErrProgramKilled) {
		return err
	}
	return nil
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
