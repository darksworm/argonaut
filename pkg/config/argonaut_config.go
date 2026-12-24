package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
)

const DefaultThemeName = "tokyo-night"

type ArgonautConfig struct {
	Appearance      AppearanceConfig  `toml:"appearance"`
	Sort            SortConfig        `toml:"sort,omitempty"`
	K9s             K9sConfig         `toml:"k9s,omitempty"`
	Diff            DiffConfig        `toml:"diff,omitempty"`
	PortForward     PortForwardConfig `toml:"port_forward,omitempty"`
	Clipboard       ClipboardConfig   `toml:"clipboard,omitempty"`
	HTTPTimeouts    HTTPTimeoutConfig `toml:"http_timeouts,omitempty"`
	Updates         UpdatesConfig     `toml:"updates,omitempty"`
	Events          EventsConfig      `toml:"events,omitempty"`
	DefaultView     string            `toml:"default_view,omitempty"`
	LastSeenVersion string            `toml:"last_seen_version,omitempty"`
}

type AppearanceConfig struct {
	Theme        string            `toml:"theme"`
	SeasonalLogo *bool             `toml:"seasonal_logo,omitempty"`
	Overrides    map[string]string `toml:"overrides,omitempty"`
}

func (c *ArgonautConfig) IsSeasonalLogoEnabled() bool {
	if c == nil || c.Appearance.SeasonalLogo == nil {
		return true
	}
	return *c.Appearance.SeasonalLogo
}

type SortConfig struct {
	Field     string `toml:"field"`
	Direction string `toml:"direction"`
}

type K9sConfig struct {
	Command string `toml:"command,omitempty"`
	Context string `toml:"context,omitempty"`
}

type DiffConfig struct {
	Viewer         string `toml:"viewer,omitempty"`
	Formatter      string `toml:"formatter,omitempty"`
	DeltaHint      *bool  `toml:"delta_hint,omitempty"`
	DeltaHintShown int    `toml:"delta_hint_shown,omitempty"`
}

func (c *ArgonautConfig) IsDeltaHintEnabled() bool {
	if c == nil || c.Diff.DeltaHint == nil {
		return true
	}
	return *c.Diff.DeltaHint
}

type PortForwardConfig struct {
	Namespace string `toml:"namespace,omitempty"`
}

type ClipboardConfig struct {
	CopyCommand  string `toml:"copy_command,omitempty"`
	PasteCommand string `toml:"paste_command,omitempty"`
}

type UpdatesConfig struct {
	CheckEnabled *bool `toml:"check_enabled,omitempty"`
}

func (c *ArgonautConfig) IsUpdateCheckEnabled() bool {
	if c == nil || c.Updates.CheckEnabled == nil {
		return true
	}
	return *c.Updates.CheckEnabled
}

type HTTPTimeoutConfig struct {
	RequestTimeout string `toml:"request_timeout,omitempty"`
}

type EventsConfig struct {
	RefreshInterval string `toml:"refresh_interval,omitempty"`
	AutoOpen        *bool  `toml:"auto_open,omitempty"`
}

func (c *ArgonautConfig) IsEventsAutoOpenEnabled() bool {
	if c == nil || c.Events.AutoOpen == nil {
		return true
	}
	return *c.Events.AutoOpen
}

func (c *ArgonautConfig) GetEventsRefreshInterval() time.Duration {
	const fallback = 10 * time.Second
	if c == nil || c.Events.RefreshInterval == "" {
		return fallback
	}
	if c.Events.RefreshInterval == "0" {
		return 0
	}
	d, err := time.ParseDuration(c.Events.RefreshInterval)
	if err != nil {
		return fallback
	}
	if d <= 0 {
		return 0
	}
	return d
}

func GetArgonautConfigPath() string {
	if configPath := os.Getenv("ARGONAUT_CONFIG"); configPath != "" {
		return configPath
	}

	switch runtime.GOOS {
	case "windows":
		appData := os.Getenv("APPDATA")
		if appData == "" {
			home, _ := os.UserHomeDir()
			appData = filepath.Join(home, "AppData", "Roaming")
		}
		return filepath.Join(appData, "argonaut", "config.toml")
	default:
		if xdgConfig := os.Getenv("XDG_CONFIG_HOME"); xdgConfig != "" {
			return filepath.Join(xdgConfig, "argonaut", "config.toml")
		}
		home, _ := os.UserHomeDir()
		return filepath.Join(home, ".config", "argonaut", "config.toml")
	}
}

func EnsureArgonautConfigDir() error {
	configPath := GetArgonautConfigPath()
	configDir := filepath.Dir(configPath)

	if _, err := os.Stat(configDir); os.IsNotExist(err) {
		return os.MkdirAll(configDir, 0755)
	}
	return nil
}

func ConfigFileExists() bool {
	configPath := GetArgonautConfigPath()
	_, err := os.Stat(configPath)
	return err == nil
}

func GetDefaultConfig() *ArgonautConfig {
	return &ArgonautConfig{
		Appearance: AppearanceConfig{
			Theme: DefaultThemeName,
		},
		Sort: SortConfig{
			Field:     "name",
			Direction: "asc",
		},
	}
}

func LoadArgonautConfig() (*ArgonautConfig, error) {
	config, err := readConfigFile(GetArgonautConfigPath())
	if errors.Is(err, fs.ErrNotExist) {
		return GetDefaultConfig(), nil
	}
	if err != nil {
		return nil, err
	}

	if config.Appearance.Theme == "" {
		config.Appearance.Theme = DefaultThemeName
	}
	if config.Sort.Field == "" {
		config.Sort.Field = "name"
	}
	if config.Sort.Direction == "" {
		config.Sort.Direction = "asc"
	}

	return config, nil
}

func readConfigFile(path string) (*ArgonautConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config from %s: %w", path, err)
	}
	var config ArgonautConfig
	if err := toml.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("failed to parse config: %w", err)
	}
	return &config, nil
}

func SaveArgonautConfig(config *ArgonautConfig) error {
	return saveArgonautConfig(config, false)
}

const defaultViewMigrationComment = `# Newer Argonaut versions open the apps view by default. This line was added
# automatically on upgrade to keep the clusters view you were used to.
# Delete the default_view = 'clusters' line to switch to the new default.
`

func SaveArgonautConfigWithDefaultViewComment(config *ArgonautConfig) error {
	return saveArgonautConfig(config, true)
}

func saveArgonautConfig(config *ArgonautConfig, withDefaultViewComment bool) error {
	if err := EnsureArgonautConfigDir(); err != nil {
		return fmt.Errorf("failed to create config directory: %w", err)
	}

	configPath := GetArgonautConfigPath()
	if err := checkOverwritable(configPath); err != nil {
		return err
	}

	data, err := toml.Marshal(config)
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	if withDefaultViewComment {
		data = bytes.Replace(data,
			[]byte("default_view ="),
			[]byte(defaultViewMigrationComment+"default_view ="), 1)
	}

	if err := os.WriteFile(configPath, data, 0644); err != nil {
		return fmt.Errorf("failed to write config to %s: %w", configPath, err)
	}

	return nil
}

func checkOverwritable(path string) error {
	_, err := readConfigFile(path)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrUnreadableConfig, err)
}

func GetConfigPathForHelp() string {
	return GetArgonautConfigPath()
}

func (c *ArgonautConfig) GetK9sCommand() string {
	if envCmd := os.Getenv("ARGONAUT_K9S_COMMAND"); envCmd != "" {
		return envCmd
	}
	if c.K9s.Command != "" {
		return c.K9s.Command
	}
	return "k9s"
}

func (c *ArgonautConfig) GetK9sContext() string {
	return c.K9s.Context
}

func (c *ArgonautConfig) GetDiffViewer() string {
	return c.Diff.Viewer
}

func (c *ArgonautConfig) GetDiffFormatter() string {
	return c.Diff.Formatter
}

func (c *ArgonautConfig) GetPortForwardNamespace() string {
	if c.PortForward.Namespace != "" {
		return c.PortForward.Namespace
	}
	return "argocd"
}

func (c *ArgonautConfig) GetClipboardCopyCommand() string {
	return c.Clipboard.CopyCommand
}

func (c *ArgonautConfig) GetClipboardPasteCommand() string {
	return c.Clipboard.PasteCommand
}

func (c *ArgonautConfig) GetRequestTimeoutString() string {
	if c.HTTPTimeouts.RequestTimeout != "" {
		return c.HTTPTimeouts.RequestTimeout
	}
	return "10s"
}

func (c *ArgonautConfig) ParseDefaultView() (view string, scopeType string, scopeValue string, errMsg string) {
	input := strings.TrimSpace(c.DefaultView)
	if input == "" {
		return "", "", "", ""
	}

	parts := strings.Fields(input)
	cmd := parts[0]
	var arg string
	if len(parts) > 1 {
		arg = parts[1]
	}

	def, ok := defaultViewAliases[cmd]
	if !ok {
		return "", "", "", fmt.Sprintf("Malformed default_view in config: %q\nValid options: apps, clusters, ns, proj, appset\nExample: default_view = \"cluster production\"", input)
	}

	if arg == "" || def.drillView == "" {
		return def.view, "", "", ""
	}

	return def.drillView, def.scopeType, arg, ""
}

type defaultViewDef struct {
	view      string
	drillView string
	scopeType string
}

var defaultViewAliases = map[string]defaultViewDef{
	"app":             {view: "apps"},
	"apps":            {view: "apps"},
	"application":     {view: "apps"},
	"applications":    {view: "apps"},
	"cluster":         {view: "clusters", drillView: "namespaces", scopeType: "cluster"},
	"clusters":        {view: "clusters", drillView: "namespaces", scopeType: "cluster"},
	"cls":             {view: "clusters", drillView: "namespaces", scopeType: "cluster"},
	"namespace":       {view: "namespaces", drillView: "projects", scopeType: "namespace"},
	"namespaces":      {view: "namespaces", drillView: "projects", scopeType: "namespace"},
	"ns":              {view: "namespaces", drillView: "projects", scopeType: "namespace"},
	"project":         {view: "projects", drillView: "apps", scopeType: "project"},
	"projects":        {view: "projects", drillView: "apps", scopeType: "project"},
	"proj":            {view: "projects", drillView: "apps", scopeType: "project"},
	"appset":          {view: "applicationsets", drillView: "apps", scopeType: "appset"},
	"appsets":         {view: "applicationsets", drillView: "apps", scopeType: "appset"},
	"applicationset":  {view: "applicationsets", drillView: "apps", scopeType: "appset"},
	"applicationsets": {view: "applicationsets", drillView: "apps", scopeType: "appset"},
	"as":              {view: "applicationsets", drillView: "apps", scopeType: "appset"},
}

func (c *ArgonautConfig) GetRequestTimeout() time.Duration {
	if c.HTTPTimeouts.RequestTimeout == "" {
		return 10 * time.Second
	}

	duration, err := time.ParseDuration(c.HTTPTimeouts.RequestTimeout)
	if err != nil {
		return 10 * time.Second
	}

	if duration <= 0 {
		return 10 * time.Second
	}

	return duration
}

var ErrUnreadableConfig = errors.New("could not read config")

func UpdateArgonautConfig(mutate func(*ArgonautConfig)) error {
	cfg, err := LoadArgonautConfig()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnreadableConfig, err)
	}
	mutate(cfg)
	return SaveArgonautConfig(cfg)
}
