package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jackc0re/pulsetop/internal/config"
)

func TestPreferenceFlagsOverrideConfig(t *testing.T) {
	configured := config.Config{Theme: "paper", Layout: "dashboard", Refresh: 2 * time.Second, Background: "theme"}
	cases := []struct {
		name        string
		args        []string
		wantTheme   string
		wantRefresh time.Duration
	}{
		{"configured values", nil, "paper", 2 * time.Second},
		{"theme flag", []string{"--theme", "ember"}, "ember", 2 * time.Second},
		{"terminal theme flag", []string{"--theme", "terminal"}, "terminal", 2 * time.Second},
		{"refresh flag", []string{"-refresh", "250ms"}, "paper", 250 * time.Millisecond},
		{"both flags", []string{"--theme=dusk", "-refresh=500ms"}, "dusk", 500 * time.Millisecond},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := configured
			flags := flag.NewFlagSet("pulsetop", flag.ContinueOnError)
			registerPreferences(flags, &cfg)
			if err := flags.Parse(tc.args); err != nil {
				t.Fatal(err)
			}
			theme, err := selectedTheme(cfg.Theme)
			if err != nil || theme.Name != tc.wantTheme {
				t.Errorf("selected theme = %q, %v, want %q", theme.Name, err, tc.wantTheme)
			}
			if cfg.Refresh != tc.wantRefresh || cfg.Layout != configured.Layout {
				t.Errorf("preferences = %+v, want %s and %s", cfg, tc.wantRefresh, configured.Layout)
			}
		})
	}

	cfg := config.Defaults()
	flags := flag.NewFlagSet("pulsetop", flag.ContinueOnError)
	registerPreferences(flags, &cfg)
	if err := flags.Parse([]string{"--theme=unknown"}); err != nil {
		t.Fatal(err)
	}
	_, err := selectedTheme(cfg.Theme)
	if err == nil || !strings.Contains(err.Error(), `unknown theme "unknown"`) ||
		!strings.Contains(err.Error(), "dusk, ember, glacier, phosphor, sakura, paper, terminal") {
		t.Errorf("unknown theme error = %v, want all valid names", err)
	}
}

func TestLoadConfigWarnings(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("home", dir)

	var stderr bytes.Buffer
	if got := loadConfig(&stderr); got != config.Defaults() || stderr.Len() != 0 {
		t.Fatalf("missing config loaded %+v with warning %q", got, &stderr)
	}
	cfg := config.Config{Theme: "unknown", Layout: "dashboard", Refresh: time.Second, Background: "theme"}
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
	cfg.Theme = "dusk"
	if got := loadConfig(&stderr); got != cfg || !strings.Contains(stderr.String(), "unknown config theme") {
		t.Fatalf("unknown config theme loaded %+v with warning %q", got, &stderr)
	}
	cfg.Theme = "terminal"
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
	stderr.Reset()
	if got := loadConfig(&stderr); got != cfg || stderr.Len() != 0 {
		t.Fatalf("terminal config theme loaded %+v with warning %q", got, &stderr)
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(configDir, "pulsetop", "config.toml")
	if err := os.WriteFile(file, []byte(`theme = "paper"
refresh = 500`), 0o600); err != nil {
		t.Fatal(err)
	}
	stderr.Reset()
	if got := loadConfig(&stderr); got != config.Defaults() || !strings.Contains(stderr.String(), "line 2:") {
		t.Fatalf("malformed config loaded %+v with warning %q", got, &stderr)
	}
}

func TestClampRefresh(t *testing.T) {
	cases := []struct {
		in   time.Duration
		want time.Duration
	}{
		{0, minRefresh},
		{-time.Second, minRefresh},
		{10 * time.Millisecond, minRefresh},
		{250 * time.Millisecond, minRefresh},
		{500 * time.Millisecond, 500 * time.Millisecond},
		{3 * time.Second, 3 * time.Second},
		{5 * time.Second, maxRefresh},
		{time.Minute, maxRefresh},
	}
	for _, c := range cases {
		if got := clampRefresh(c.in); got != c.want {
			t.Errorf("clampRefresh(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestProgramError(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		wantErr bool
	}{
		{"clean quit", nil, false},
		{"interrupted", fmt.Errorf("%w: %w", tea.ErrProgramKilled, tea.ErrInterrupted), false},
		{"context cancel", fmt.Errorf("%w: %w", tea.ErrProgramKilled, context.Canceled), false},
		{"plain cancel", context.Canceled, false},
		{"panic", fmt.Errorf("%w: %w", tea.ErrProgramKilled, tea.ErrProgramPanic), true},
		{"killed", tea.ErrProgramKilled, true},
		{"other", errors.New("renderer exploded"), true},
	}
	for _, c := range cases {
		got := programError(c.err)
		if c.wantErr {
			// The failure is reported as it came (the message is printed and the
			// process exits 1), so it stays identifiable.
			if got == nil {
				t.Errorf("%s: no error, want it reported", c.name)
			} else if !errors.Is(got, c.err) {
				t.Errorf("%s: reported %v, want the original error", c.name, got)
			}
			continue
		}
		if got != nil {
			t.Errorf("%s: got error %v, want a clean exit", c.name, got)
		}
	}
}

func TestChangedPreferencesOnlyLiveChanges(t *testing.T) {
	start := config.Config{Theme: "dusk", Layout: "focus", Refresh: time.Second, Background: "theme"}
	now := start
	now.Refresh = 500 * time.Millisecond
	got := changedPreferences(start, now)
	if len(got) != 1 || got["refresh"] != "500ms" {
		t.Fatalf("changedPreferences = %v, want only refresh", got)
	}
	if got := changedPreferences(start, start); len(got) != 0 {
		t.Fatalf("no change gave %v", got)
	}
}
