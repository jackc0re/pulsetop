// Package config stores pulsetop's user preferences.
package config

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Config contains the preferences persisted between runs.
type Config struct {
	Theme   string
	Layout  string
	Refresh time.Duration
}

// Defaults returns the preferences used for an empty or missing config.
func Defaults() Config {
	return Config{Theme: "dusk", Layout: "focus", Refresh: 250 * time.Millisecond}
}

func validLayout(layout string) bool { return layout == "focus" || layout == "dashboard" }

func path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "pulsetop", "config.toml"), nil
}

// Load reads user preferences, filling in missing values with defaults.
func Load() (Config, error) {
	file, err := path()
	if err != nil {
		return Config{}, err
	}
	f, err := os.Open(file)
	if errors.Is(err, os.ErrNotExist) {
		return Defaults(), nil
	}
	if err != nil {
		return Config{}, err
	}
	defer f.Close()
	cfg, err := parse(f)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", file, err)
	}
	return cfg, nil
}

// The supported TOML subset uses bare keys and single-line basic strings.
var assignment = regexp.MustCompile(`^([A-Za-z0-9_-]+)[ \t]*=[ \t]*("(?:[^"\\\x00-\x1f\x7f]|\\(?:["\\btnfr]|u[0-9a-fA-F]{4}|U[0-9a-fA-F]{8}))*")[ \t]*(?:#.*)?$`)

func parse(r io.Reader) (Config, error) {
	cfg := Defaults()
	scanner := bufio.NewScanner(r)
	line := 0
	for scanner.Scan() {
		line++
		text := strings.TrimSpace(scanner.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		match := assignment.FindStringSubmatch(text)
		if match == nil {
			return Config{}, fmt.Errorf("line %d: expected key = \"string\"", line)
		}
		value, err := strconv.Unquote(match[2])
		if err != nil {
			return Config{}, fmt.Errorf("line %d: invalid string for %s", line, match[1])
		}
		switch match[1] {
		case "theme":
			cfg.Theme = value
		case "layout":
			if !validLayout(value) {
				return Config{}, fmt.Errorf("line %d: layout must be focus or dashboard", line)
			}
			cfg.Layout = value
		case "refresh":
			cfg.Refresh, err = time.ParseDuration(value)
			if err != nil {
				return Config{}, fmt.Errorf("line %d: invalid refresh duration: %w", line, err)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return Config{}, fmt.Errorf("line %d: %w", line+1, err)
	}
	return cfg, nil
}

// Save writes preferences to a temporary file beside the config and replaces
// the config only after the new contents have been written and closed.
func Save(cfg Config) error {
	if !validLayout(cfg.Layout) {
		return fmt.Errorf("invalid layout %q: expected focus or dashboard", cfg.Layout)
	}
	file, err := path()
	if err != nil {
		return err
	}
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".config-*.toml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := fmt.Fprintf(f, "theme = %s\nlayout = %s\nrefresh = %s\n",
		quote(cfg.Theme), quote(cfg.Layout), quote(cfg.Refresh.String()))
	if writeErr == nil {
		writeErr = f.Sync()
	}
	closeErr := f.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	return os.Rename(f.Name(), file)
}

func quote(s string) string {
	// JSON string escapes also work in TOML, which additionally forbids raw DEL.
	quoted, _ := json.Marshal(s)
	return strings.ReplaceAll(string(quoted), "\x7f", `\u007f`)
}
