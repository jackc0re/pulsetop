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
	"slices"
	"strconv"
	"strings"
	"time"
)

// Config contains the preferences persisted between runs.
type Config struct {
	Theme   string
	Layout  string
	Refresh time.Duration
	// Background is "theme" (paint the terminal with the theme's colors) or
	// "terminal" (keep the terminal's own background and foreground).
	Background string
}

// Defaults returns the preferences used for an empty or missing config.
func Defaults() Config {
	return Config{Theme: "dusk", Layout: "focus", Refresh: 250 * time.Millisecond, Background: "theme"}
}

func validLayout(layout string) bool { return layout == "focus" || layout == "dashboard" }

func validBackground(bg string) bool { return bg == "theme" || bg == "terminal" }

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
		case "background":
			if !validBackground(value) {
				return Config{}, fmt.Errorf("line %d: background must be theme or terminal", line)
			}
			cfg.Background = value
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

// Save writes every preference. It is Update with all keys set.
func Save(cfg Config) error {
	if !validLayout(cfg.Layout) {
		return fmt.Errorf("invalid layout %q: expected focus or dashboard", cfg.Layout)
	}
	if !validBackground(cfg.Background) {
		return fmt.Errorf("invalid background %q: expected theme or terminal", cfg.Background)
	}
	return Update(map[string]string{
		"theme":      cfg.Theme,
		"layout":     cfg.Layout,
		"refresh":    cfg.Refresh.String(),
		"background": cfg.Background,
	})
}

// Update sets the given keys in the config file and keeps everything else in
// it (comments, other keys, unknown keys) as it is; keys not yet in the file
// are appended. An existing file that does not parse is left untouched and
// an error returned, so a hand-written config is never lost. The file is
// replaced atomically: a temporary file beside it is written, synced, closed
// and renamed over it.
func Update(set map[string]string) error {
	if len(set) == 0 {
		return nil
	}
	file, err := path()
	if err != nil {
		return err
	}
	old, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := parse(strings.NewReader(string(old))); err != nil {
		return fmt.Errorf("%s: not overwriting a config that does not parse: %w", file, err)
	}

	var out strings.Builder
	done := map[string]bool{}
	if len(old) > 0 {
		for _, line := range strings.SplitAfter(string(old), "\n") {
			if line == "" {
				continue
			}
			text := strings.TrimSpace(line)
			if m := assignment.FindStringSubmatch(text); m != nil {
				if v, ok := set[m[1]]; ok {
					if !done[m[1]] {
						out.WriteString(m[1] + " = " + quote(v) + "\n")
						done[m[1]] = true
					}
					continue // a duplicate of a key being set is dropped
				}
			}
			out.WriteString(line)
			if !strings.HasSuffix(line, "\n") {
				out.WriteString("\n")
			}
		}
	}
	keys := make([]string, 0, len(set))
	for k := range set {
		if !done[k] {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		out.WriteString(k + " = " + quote(set[k]) + "\n")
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
	_, writeErr := io.WriteString(f, out.String())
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
