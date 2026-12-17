package app

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"
)

const defaultConfigRelPath = "aside/config.yaml"

const (
	flagNameView              = "view"
	flagNameTheme             = "theme"
	flagNameSidebarGradient   = "sidebar-gradient"
	flagNameIntralineStyle    = "intraline-style"
	flagNameLauncher          = "launcher"
	flagNameReuseScope        = "reuse-scope"
	flagNameNerdFonts         = "nerd-fonts"
	flagNameGitStatusInterval = "git-status-interval"
)

type startupConfig struct {
	Sidebar           *bool   `yaml:"sidebar,omitempty"`
	SidebarGradient   *string `yaml:"sidebar-gradient,omitempty"`
	ShowSymbols       *bool   `yaml:"show-symbols,omitempty"`
	Wrap              *bool   `yaml:"wrap,omitempty"`
	IgnoreWhitespace  *bool   `yaml:"ignore-whitespace,omitempty"`
	View              *string `yaml:"view,omitempty"`
	Theme             *string `yaml:"theme,omitempty"`
	IntralineStyle    *string `yaml:"intraline-style,omitempty"`
	NerdFonts         *string `yaml:"nerd-fonts,omitempty"`
	OpenUnread        *bool   `yaml:"open-unread,omitempty"`
	Launcher          *string `yaml:"launcher,omitempty"`
	OpenCommand       *string `yaml:"open-command,omitempty"`
	FocusCommand      *string `yaml:"focus-command,omitempty"`
	SendCommand       *string `yaml:"send-command,omitempty"`
	SiblingsCommand   *string `yaml:"siblings-command,omitempty"`
	ReuseScope        *string `yaml:"reuse-scope,omitempty"`
	AutoApplyUpdates  *bool   `yaml:"auto-apply-updates,omitempty"`
	GitStatusInterval *string `yaml:"git-status-interval,omitempty"`
}

func (c startupConfig) hostConfig() hostConfig {
	var hc hostConfig
	if c.Launcher != nil {
		hc.Launcher = *c.Launcher
	}
	if c.OpenCommand != nil {
		hc.OpenCommand = *c.OpenCommand
	}
	if c.FocusCommand != nil {
		hc.FocusCommand = *c.FocusCommand
	}
	if c.SendCommand != nil {
		hc.SendCommand = *c.SendCommand
	}
	if c.SiblingsCommand != nil {
		hc.SiblingsCommand = *c.SiblingsCommand
	}
	if c.ReuseScope != nil {
		hc.ReuseScope = *c.ReuseScope
	}
	return hc
}

func (c startupConfig) autoApplyUpdatesEnabled() bool {
	if c.AutoApplyUpdates == nil {
		return true
	}
	return *c.AutoApplyUpdates
}

func loadHostConfig(configHome string) hostConfig {
	cfg, err := loadStartupConfig(configHome, "", false)
	if err != nil {
		return hostConfig{}
	}
	return cfg.hostConfig()
}

type startupFlagValues struct {
	SidebarVisible, ShowSymbols, Wrap bool
	IgnoreWhitespace                  bool
	OpenUnread                        bool
	ViewMode                          string
	ThemeName                         string
	SidebarGradient                   string
	IntralineStyle                    string
	NerdFonts                         string
	GitStatusInterval                 string
}

type resolvedConfigPath struct {
	Path     string
	Required bool
	Enabled  bool
}

func resolveStartupConfigPath(configHome string, explicitPath string, noConfig bool) resolvedConfigPath {
	if noConfig {
		return resolvedConfigPath{Enabled: false}
	}
	if explicitPath != "" {
		return resolvedConfigPath{
			Path:     explicitPath,
			Required: true,
			Enabled:  true,
		}
	}
	return resolvedConfigPath{
		Path:     filepath.Join(configHome, defaultConfigRelPath),
		Required: false,
		Enabled:  true,
	}
}

func loadStartupConfig(configHome string, explicitPath string, noConfig bool) (startupConfig, error) {
	path := resolveStartupConfigPath(configHome, explicitPath, noConfig)
	if !path.Enabled {
		return startupConfig{}, nil
	}
	return readStartupConfig(path.Path, path.Required)
}

func readStartupConfig(path string, required bool) (startupConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && !required {
			return startupConfig{}, nil
		}
		return startupConfig{}, fmt.Errorf("read config %q: %w", path, err)
	}

	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)

	var cfg startupConfig
	if err := decoder.Decode(&cfg); err != nil {
		if errors.Is(err, io.EOF) {
			return startupConfig{}, nil
		}
		return startupConfig{}, fmt.Errorf("parse config %q: %w", path, err)
	}

	if err := validateStartupConfig(path, cfg); err != nil {
		return startupConfig{}, err
	}

	return cfg, nil
}

func validateStartupConfig(path string, cfg startupConfig) error {
	if cfg.GitStatusInterval != nil {
		if _, err := parseGitStatusInterval(*cfg.GitStatusInterval); err != nil {
			return fmt.Errorf("invalid config value for key %q in %q: %w", flagNameGitStatusInterval, path, err)
		}
	}

	if cfg.View != nil {
		if _, err := parseDiffLayoutMode(*cfg.View); err != nil {
			return fmt.Errorf("invalid config value for key %q in %q: %w", flagNameView, path, err)
		}
	}

	if cfg.Theme != nil {
		if _, err := parseThemeName(*cfg.Theme); err != nil {
			return fmt.Errorf("invalid config value for key %q in %q: %w", flagNameTheme, path, err)
		}
	}

	if cfg.SidebarGradient != nil {
		if _, err := parseSidebarGradient(*cfg.SidebarGradient); err != nil {
			return fmt.Errorf("invalid config value for key %q in %q: %w", flagNameSidebarGradient, path, err)
		}
	}

	if cfg.IntralineStyle != nil {
		if _, err := parseIntralineStyleMode(*cfg.IntralineStyle); err != nil {
			return fmt.Errorf("invalid config value for key %q in %q: %w", flagNameIntralineStyle, path, err)
		}
	}

	if cfg.NerdFonts != nil {
		if _, err := parseNerdFontsMode(*cfg.NerdFonts); err != nil {
			return fmt.Errorf("invalid config value for key %q in %q: %w", flagNameNerdFonts, path, err)
		}
	}

	if cfg.Launcher != nil {
		switch normalizeCLIValue(*cfg.Launcher) {
		case "", "auto", "hc", "custom", "none":
		default:
			return fmt.Errorf("invalid config value for key %q in %q: must be auto, hc, custom, or none", flagNameLauncher, path)
		}
	}

	if cfg.ReuseScope != nil {
		switch normalizeCLIValue(*cfg.ReuseScope) {
		case "", "tab", "global":
		default:
			return fmt.Errorf("invalid config value for key %q in %q: must be tab or global", flagNameReuseScope, path)
		}
	}

	return nil
}

func parseGitStatusInterval(value string) (time.Duration, error) {
	interval, err := time.ParseDuration(value)
	if err != nil || interval < 0 {
		return 0, fmt.Errorf("git-status-interval must be a duration such as 30s or 2m, or 0 to disable polling")
	}
	return interval, nil
}

func applyStartupConfig(values startupFlagValues, cfg startupConfig, explicitlySet map[string]bool) startupFlagValues {
	if cfg.GitStatusInterval != nil && !explicitlySet[flagNameGitStatusInterval] {
		values.GitStatusInterval = *cfg.GitStatusInterval
	}
	if cfg.Sidebar != nil && !explicitlySet["sidebar"] {
		values.SidebarVisible = *cfg.Sidebar
	}
	if cfg.ShowSymbols != nil && !explicitlySet["show-symbols"] {
		values.ShowSymbols = *cfg.ShowSymbols
	}
	if cfg.Wrap != nil && !explicitlySet["wrap"] {
		values.Wrap = *cfg.Wrap
	}
	if cfg.IgnoreWhitespace != nil && !explicitlySet["w"] && !explicitlySet["ignore-whitespace"] {
		values.IgnoreWhitespace = *cfg.IgnoreWhitespace
	}
	if cfg.OpenUnread != nil && !explicitlySet["open-unread"] {
		values.OpenUnread = *cfg.OpenUnread
	}
	if cfg.View != nil && !explicitlySet[flagNameView] {
		values.ViewMode = *cfg.View
	}

	if cfg.Theme != nil && !explicitlySet[flagNameTheme] {
		values.ThemeName = *cfg.Theme
	}
	if cfg.SidebarGradient != nil && !explicitlySet[flagNameSidebarGradient] {
		values.SidebarGradient = *cfg.SidebarGradient
	}
	if cfg.IntralineStyle != nil && !explicitlySet[flagNameIntralineStyle] {
		values.IntralineStyle = *cfg.IntralineStyle
	}
	if cfg.NerdFonts != nil && !explicitlySet[flagNameNerdFonts] {
		values.NerdFonts = *cfg.NerdFonts
	}

	return values
}
