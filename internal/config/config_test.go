package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadMissingConfig(t *testing.T) {
	setConfigDir(t)
	got, err := Load()
	if err != nil || got != Defaults() {
		t.Fatalf("Load() = %+v, %v, want %+v", got, err, Defaults())
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	setConfigDir(t)
	for _, want := range []Config{
		{Theme: "paper", Layout: "dashboard", Refresh: 500 * time.Millisecond},
		{Theme: "sakura", Layout: "focus", Refresh: 1500 * time.Millisecond},
		{Theme: "name with \"quotes\" and \x7f", Layout: "focus", Refresh: time.Second},
	} {
		if err := Save(want); err != nil {
			t.Fatalf("Save(%+v): %v", want, err)
		}
		got, err := Load()
		if err != nil || got != want {
			t.Fatalf("Load() = %+v, %v, want %+v", got, err, want)
		}
	}
	file, err := path()
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Dir(file))
	if err != nil || len(entries) != 1 || entries[0].Name() != "config.toml" {
		t.Fatalf("config directory entries = %v, %v, want config.toml only", entries, err)
	}
}

func TestParseTOMLSubset(t *testing.T) {
	const input = `# comment
theme = "ember" # preferred theme

future-option = "text with a # and a \"quote\" inside"
refresh = "2s"
`
	want := Config{Theme: "ember", Layout: "focus", Refresh: 2 * time.Second}
	got, err := parse(strings.NewReader(input))
	if err != nil || got != want {
		t.Fatalf("parse() = %+v, %v, want %+v", got, err, want)
	}
}

func TestMalformedLine(t *testing.T) {
	for _, line := range []string{
		`refresh = 250`,
		`refresh = "fast"`,
		`layout = "wide"`,
		`theme = "paper" extra`,
		`unknown = "bad\q"`,
	} {
		t.Run(line, func(t *testing.T) {
			_, err := parse(strings.NewReader("# preferences\n\n" + line + "\n"))
			if err == nil || !strings.Contains(err.Error(), "line 3:") {
				t.Fatalf("parse() error = %v, want error on line 3", err)
			}
		})
	}
}

func setConfigDir(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("home", dir)
}
