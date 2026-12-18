package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/BurntSushi/toml"
)

const DefaultMaxWidth = 100

type Theme uint8

const (
	ThemeUnknown Theme = iota
	ThemeTerminal
	ThemeLight
	ThemeDark
)

type ImageMode uint8

const (
	ImageModeUnknown ImageMode = iota
	ImageModeAuto
	ImageModeNever
	ImageModeSixel
)

type Config struct {
	Theme     Theme
	HotReload bool
	Images    ImageMode
	MaxWidth  int
}

type Overrides struct {
	Theme       *string
	NoHotReload bool
	Images      *string
	MaxWidth    *int
}

func Default() Config {
	return Config{Theme: ThemeTerminal, HotReload: true, Images: ImageModeAuto, MaxWidth: DefaultMaxWidth}
}

func ParseTheme(s string) (Theme, error) {
	switch s {
	case "terminal":
		return ThemeTerminal, nil
	case "light":
		return ThemeLight, nil
	case "dark":
		return ThemeDark, nil
	default:
		return ThemeUnknown, fmt.Errorf("invalid theme %q: must be terminal, light, or dark", s)
	}
}

func ParseImageMode(s string) (ImageMode, error) {
	switch s {
	case "auto":
		return ImageModeAuto, nil
	case "never":
		return ImageModeNever, nil
	case "sixel":
		return ImageModeSixel, nil
	default:
		return ImageModeUnknown, fmt.Errorf("invalid images mode %q: must be auto, never, or sixel", s)
	}
}

func ValidateMaxWidth(n int) error {
	if n < 0 {
		return fmt.Errorf("invalid max_width %d: must be 0 or greater", n)
	}
	return nil
}

func Path(getenv func(string) string, userHomeDir func() (string, error)) (string, error) {
	if getenv != nil {
		if xdg := getenv("XDG_CONFIG_HOME"); xdg != "" {
			return filepath.Join(xdg, "mdr", "config.toml"), nil
		}
	}
	if userHomeDir == nil {
		return "", nil
	}
	home, err := userHomeDir()
	if err == nil && home != "" {
		return filepath.Join(home, ".config", "mdr", "config.toml"), nil
	}
	return "", nil
}

func Load(getenv func(string) string, userHomeDir func() (string, error)) (Config, error) {
	cfgPath, err := Path(getenv, userHomeDir)
	if err != nil {
		return Config{}, err
	}
	if cfgPath == "" {
		return Default(), nil
	}
	data, found, err := readConfigFile(cfgPath)
	if err != nil {
		return Config{}, err
	}
	if !found {
		return Default(), nil
	}
	return decode(data)
}

func readConfigFile(cfgPath string) ([]byte, bool, error) {
	root, err := os.OpenRoot(filepath.Dir(cfgPath))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("read config %q: %w", cfgPath, err)
	}
	defer func() { _ = root.Close() }()

	data, err := root.ReadFile(filepath.Base(cfgPath))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("read config %q: %w", cfgPath, err)
	}
	return data, true, nil
}

type rawConfig struct {
	Theme     *string `toml:"theme"`
	HotReload *bool   `toml:"hot_reload"`
	Images    *string `toml:"images"`
	MaxWidth  *int    `toml:"max_width"`
}

// BurntSushi matches struct keys case-insensitively, so exact key names are
// checked against a decoded map before the struct decode below.
func rejectUnknownKeys(data []byte) error {
	var rawMap map[string]any
	if _, err := toml.Decode(string(data), &rawMap); err != nil {
		return fmt.Errorf("parse config: %w", err)
	}
	var unknown []string
	for key := range rawMap {
		switch key {
		case "theme", "hot_reload", "images", "max_width":
		default:
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return fmt.Errorf("unknown config key %q", unknown[0])
	}
	return nil
}

func decode(data []byte) (Config, error) {
	if err := rejectUnknownKeys(data); err != nil {
		return Config{}, err
	}

	var raw rawConfig
	md, err := toml.Decode(string(data), &raw)
	if err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		return Config{}, fmt.Errorf("unknown config key %q", undecoded[0].String())
	}

	cfg := Default()
	if raw.Theme != nil {
		theme, err := ParseTheme(*raw.Theme)
		if err != nil {
			return Config{}, err
		}
		cfg.Theme = theme
	}
	if raw.HotReload != nil {
		cfg.HotReload = *raw.HotReload
	}
	if raw.Images != nil {
		images, err := ParseImageMode(*raw.Images)
		if err != nil {
			return Config{}, err
		}
		cfg.Images = images
	}
	if raw.MaxWidth != nil {
		if err := ValidateMaxWidth(*raw.MaxWidth); err != nil {
			return Config{}, err
		}
		cfg.MaxWidth = *raw.MaxWidth
	}
	return cfg, nil
}

func ApplyOverrides(base Config, ov Overrides) (Config, error) {
	cfg := base
	if ov.Theme != nil {
		theme, err := ParseTheme(*ov.Theme)
		if err != nil {
			return Config{}, err
		}
		cfg.Theme = theme
	}
	if ov.NoHotReload {
		cfg.HotReload = false
	}
	if ov.Images != nil {
		images, err := ParseImageMode(*ov.Images)
		if err != nil {
			return Config{}, err
		}
		cfg.Images = images
	}
	if ov.MaxWidth != nil {
		if err := ValidateMaxWidth(*ov.MaxWidth); err != nil {
			return Config{}, err
		}
		cfg.MaxWidth = *ov.MaxWidth
	}
	return cfg, nil
}
