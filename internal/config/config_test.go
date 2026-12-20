package config_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/badiwidya/mork/internal/config"
)

func writeConfigFile(t *testing.T, xdg, content string) {
	t.Helper()

	dir := filepath.Join(xdg, "mork")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func getenvFor(xdg string) func(string) string {
	return func(key string) string {
		if key == "XDG_CONFIG_HOME" {
			return xdg
		}
		return ""
	}
}

func homeFor(home string) func() (string, error) {
	return func() (string, error) { return home, nil }
}

func TestLoadMissingConfigReturnsDefaultsAndCreatesNothing(t *testing.T) {
	t.Parallel()

	xdg := t.TempDir()
	cfg, err := config.Load(getenvFor(xdg), homeFor(t.TempDir()))
	if err != nil {
		t.Fatalf("Load() error = %v, want nil", err)
	}
	if want := config.Default(); cfg != want {
		t.Errorf("Load() = %+v, want %+v", cfg, want)
	}
	if _, err := os.Stat(filepath.Join(xdg, "mork", "config.toml")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("config file stat error = %v, want not exist (no file or dir created)", err)
	}
	if _, err := os.Stat(filepath.Join(xdg, "mork")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("mork dir stat error = %v, want not exist", err)
	}
}

func TestLoadIgnoresLegacyConfig(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name   string
		useXDG bool
	}{
		{name: "XDG", useXDG: true},
		{name: "home"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			home := t.TempDir()
			root := filepath.Join(home, ".config")
			xdg := ""
			if tt.useXDG {
				xdg = t.TempDir()
				root = xdg
			}

			legacyDir := filepath.Join(root, "mdr")
			if err := os.MkdirAll(legacyDir, 0o755); err != nil {
				t.Fatal(err)
			}
			legacyPath := filepath.Join(legacyDir, "config.toml")
			const legacyContent = "max_width = 60\n"
			if err := os.WriteFile(legacyPath, []byte(legacyContent), 0o644); err != nil {
				t.Fatal(err)
			}

			cfg, err := config.Load(getenvFor(xdg), homeFor(home))
			if err != nil {
				t.Fatalf("Load() error = %v, want nil", err)
			}
			if want := config.Default(); cfg != want {
				t.Errorf("Load() = %+v, want %+v", cfg, want)
			}
			got, err := os.ReadFile(legacyPath)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != legacyContent {
				t.Errorf("legacy config = %q, want %q", got, legacyContent)
			}
			if _, err := os.Stat(filepath.Join(root, "mork", "config.toml")); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("new config file stat error = %v, want not exist", err)
			}
		})
	}
}

func TestLoadNilFuncsReturnsDefaults(t *testing.T) {
	t.Parallel()

	cfg, err := config.Load(nil, nil)
	if err != nil {
		t.Fatalf("Load(nil, nil) error = %v, want nil", err)
	}
	if want := config.Default(); cfg != want {
		t.Errorf("Load(nil, nil) = %+v, want %+v", cfg, want)
	}
}

func TestLoadUsesXDGPrecedenceOverHome(t *testing.T) {
	t.Parallel()

	xdg := t.TempDir()
	home := t.TempDir()
	writeConfigFile(t, xdg, "max_width = 80\n")
	writeConfigFile(t, filepath.Join(home, ".config"), "max_width = 60\n")

	cfg, err := config.Load(getenvFor(xdg), homeFor(home))
	if err != nil {
		t.Fatalf("Load() error = %v, want nil", err)
	}
	if cfg.MaxWidth != 80 {
		t.Errorf("Load() MaxWidth = %d, want 80 from XDG_CONFIG_HOME", cfg.MaxWidth)
	}
}

func TestLoadFallsBackToHomeConfigDir(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	writeConfigFile(t, filepath.Join(home, ".config"), "theme = \"dark\"\n")

	cfg, err := config.Load(getenvFor(""), homeFor(home))
	if err != nil {
		t.Fatalf("Load() error = %v, want nil", err)
	}
	want := config.Default()
	want.Theme = config.ThemeDark
	if cfg != want {
		t.Errorf("Load() = %+v, want %+v", cfg, want)
	}
}

func TestLoadMalformedTOML(t *testing.T) {
	t.Parallel()

	xdg := t.TempDir()
	writeConfigFile(t, xdg, "theme = [\n")

	_, err := config.Load(getenvFor(xdg), homeFor(t.TempDir()))
	if err == nil {
		t.Fatal("Load() error = nil, want parse error")
	}
	msg := strings.ToLower(err.Error())
	if !strings.Contains(msg, "toml") && !strings.Contains(msg, "parse") {
		t.Errorf("Load() error = %q, want mentioning parse/TOML", err.Error())
	}
}

func TestLoadUnknownConfigKey(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content string
		want    string
	}{
		{name: "unknown key", content: "maxwidth = 80\n", want: `unknown config key "maxwidth"`},
		{name: "nested table", content: "[extra.nested]\nfoo = 1\n", want: `unknown config key "extra"`},
		{name: "quoted dotted key", content: `"extra.key" = 1`, want: `unknown config key "extra.key"`},
		{
			name:    "first sorted unknown key before type error",
			content: "theme = false\nzeta = 1\nalpha = 2\n",
			want:    `unknown config key "alpha"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			xdg := t.TempDir()
			writeConfigFile(t, xdg, tt.content)

			_, err := config.Load(getenvFor(xdg), homeFor(t.TempDir()))
			if err == nil {
				t.Fatal("Load() error = nil, want unknown key error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Load() error = %q, want %s", err.Error(), tt.want)
			}
		})
	}
}

func TestLoadCaseVariantKeyIsUnknown(t *testing.T) {
	t.Parallel()

	xdg := t.TempDir()
	writeConfigFile(t, xdg, "Theme = \"dark\"\n")

	_, err := config.Load(getenvFor(xdg), homeFor(t.TempDir()))
	if err == nil {
		t.Fatal("Load() error = nil, want unknown config key error for case-variant key")
	}
	if !strings.Contains(err.Error(), `unknown config key "Theme"`) {
		t.Errorf("Load() error = %q, want unknown config key \"Theme\"", err.Error())
	}
}

func TestLoadInvalidFieldValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content string
	}{
		{name: "invalid theme", content: "theme = \"sepia\"\n"},
		{name: "case-variant theme", content: "theme = \"Dark\"\n"},
		{name: "padded theme", content: "theme = \" dark \"\n"},
		{name: "case-variant images", content: "images = \"Auto\"\n"},
		{name: "invalid images", content: "images = \"kitty\"\n"},
		{name: "negative max_width", content: "max_width = -5\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			xdg := t.TempDir()
			writeConfigFile(t, xdg, tt.content)

			if _, err := config.Load(getenvFor(xdg), homeFor(t.TempDir())); err == nil {
				t.Errorf("Load() error = nil, want validation error for %q", tt.content)
			}
		})
	}
}

func TestApplyOverridesPartialKeepsSavedValues(t *testing.T) {
	t.Parallel()

	xdg := t.TempDir()
	writeConfigFile(t, xdg, "theme = \"dark\"\nhot_reload = false\nimages = \"never\"\nmax_width = 80\n")
	base, err := config.Load(getenvFor(xdg), homeFor(t.TempDir()))
	if err != nil {
		t.Fatalf("Load() error = %v, want nil", err)
	}

	theme := "light"
	got, err := config.ApplyOverrides(base, config.Overrides{Theme: &theme})
	if err != nil {
		t.Fatalf("ApplyOverrides() error = %v, want nil", err)
	}
	want := config.Config{Theme: config.ThemeLight, HotReload: false, Images: config.ImageModeNever, MaxWidth: 80}
	if got != want {
		t.Errorf("ApplyOverrides() = %+v, want %+v", got, want)
	}
}

func TestApplyOverridesExplicitWidthZero(t *testing.T) {
	t.Parallel()

	zero := 0
	base := config.Default()
	base.MaxWidth = 80
	got, err := config.ApplyOverrides(base, config.Overrides{MaxWidth: &zero})
	if err != nil {
		t.Fatalf("ApplyOverrides() error = %v, want nil", err)
	}
	if got.MaxWidth != 0 {
		t.Errorf("ApplyOverrides() MaxWidth = %d, want 0", got.MaxWidth)
	}
}

func TestApplyOverridesNegativeWidthFails(t *testing.T) {
	t.Parallel()

	neg := -1
	_, err := config.ApplyOverrides(config.Default(), config.Overrides{MaxWidth: &neg})
	if err == nil {
		t.Fatal("ApplyOverrides() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "must be 0 or greater") {
		t.Errorf("ApplyOverrides() error = %q, want must be 0 or greater", err.Error())
	}
}

func TestApplyOverridesNoHotReload(t *testing.T) {
	t.Parallel()

	got, err := config.ApplyOverrides(config.Default(), config.Overrides{NoHotReload: true})
	if err != nil {
		t.Fatalf("ApplyOverrides() error = %v, want nil", err)
	}
	if got.HotReload {
		t.Errorf("ApplyOverrides() HotReload = true, want false")
	}
}
