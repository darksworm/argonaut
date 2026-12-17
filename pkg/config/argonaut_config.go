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

// Default theme constant - easy to change
const DefaultThemeName = "tokyo-night"

// ArgonautConfig represents the complete Argonaut configuration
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

// AppearanceConfig holds theme and visual settings
type AppearanceConfig struct {
	Theme     string            `toml:"theme"`
	Overrides map[string]string `toml:"overrides,omitempty"`
}

// SortConfig holds sort preferences
type SortConfig struct {
	Field     string `toml:"field"`
	Direction string `toml:"direction"`
}

// K9sConfig holds k9s integration settings
type K9sConfig struct {
	Command string `toml:"command,omitempty"` // Path to k9s executable (default: "k9s")
	Context string `toml:"context,omitempty"` // Override Kubernetes context for k9s
}

// DiffConfig holds diff viewer/formatter settings
type DiffConfig struct {
	Viewer    string `toml:"viewer,omitempty"`    // External diff viewer command (e.g., "code --diff {left} {right}")
	Formatter string `toml:"formatter,omitempty"` // Diff formatter command (e.g., "delta")
	// DeltaHint controls the status-bar tip that suggests installing delta.
	// Pointer so the zero value is "unset" (tip on) rather than "disabled".
	DeltaHint *bool `toml:"delta_hint,omitempty"`
	// DeltaHintShown counts the sessions in which the delta tip has shown.
	DeltaHintShown int `toml:"delta_hint_shown,omitempty"`
}

// IsDeltaHintEnabled reports whether the delta install tip may show.
// Defaults to true when the config key is omitted.
func (c *ArgonautConfig) IsDeltaHintEnabled() bool {
	if c == nil || c.Diff.DeltaHint == nil {
		return true
	}
	return *c.Diff.DeltaHint
}

// PortForwardConfig holds settings for kubectl port-forward mode
type PortForwardConfig struct {
	Namespace string `toml:"namespace,omitempty"` // Kubernetes namespace where ArgoCD is installed (default: "argocd")
}

// ClipboardConfig holds settings for clipboard operations
type ClipboardConfig struct {
	// CopyCommand is the command to copy text to clipboard.
	// Text is passed via stdin. Examples: "pbcopy", "xclip -selection clipboard", "wl-copy"
	CopyCommand string `toml:"copy_command,omitempty"`
	// PasteCommand is the command to paste text from clipboard.
	// Text is read from stdout. Examples: "pbpaste", "xclip -selection clipboard -o", "wl-paste"
	PasteCommand string `toml:"paste_command,omitempty"`
}

// UpdatesConfig holds settings for the GitHub-API update check.
type UpdatesConfig struct {
	// CheckEnabled controls whether the periodic GitHub release check runs
	// (and thus whether the "New version available" status nag can appear).
	// Pointer so the zero value is "unset" rather than "disabled" — when
	// unset, IsUpdateCheckEnabled() returns true. Set to false in config
	// (e.g. for air-gapped environments or e2e tests).
	CheckEnabled *bool `toml:"check_enabled,omitempty"`
}

// IsUpdateCheckEnabled returns true when the update check should run.
// Defaults to true when the config key is omitted.
func (c *ArgonautConfig) IsUpdateCheckEnabled() bool {
	if c == nil || c.Updates.CheckEnabled == nil {
		return true
	}
	return *c.Updates.CheckEnabled
}

// HTTPTimeoutConfig holds HTTP request timeout settings.
// This configuration is essential for large deployments where API operations
// may take longer due to the volume of data being processed.
type HTTPTimeoutConfig struct {
	// RequestTimeout is the timeout for HTTP requests (e.g., "30s", "1m", "90s")
	// Default is "10s". Increase for large deployments with thousands of applications.
	// Zero or negative values are ignored and default timeout is used.
	RequestTimeout string `toml:"request_timeout,omitempty"`
}

// EventsConfig holds settings for the events/details side pane.
type EventsConfig struct {
	// RefreshInterval is how often an open pane refetches its events and
	// sync details (e.g. "10s", "30s", "1m"). "0" disables auto-refresh.
	// Default is "10s".
	RefreshInterval string `toml:"refresh_interval,omitempty"`
	// AutoOpen controls whether the pane opens by itself when the resource
	// tree view opens. Default is true.
	AutoOpen *bool `toml:"auto_open,omitempty"`
}

// IsEventsAutoOpenEnabled reports whether the events pane opens by itself in
// the tree view. Defaults to true when unset.
func (c *ArgonautConfig) IsEventsAutoOpenEnabled() bool {
	if c == nil || c.Events.AutoOpen == nil {
		return true
	}
	return *c.Events.AutoOpen
}

// GetEventsRefreshInterval returns the parsed pane auto-refresh interval.
// Defaults to 10s when unset or unparseable; zero or negative disables.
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

// GetArgonautConfigPath returns the path to the Argonaut configuration file
func GetArgonautConfigPath() string {
	if configPath := os.Getenv("ARGONAUT_CONFIG"); configPath != "" {
		return configPath
	}

	switch runtime.GOOS {
	case "windows":
		appData := os.Getenv("APPDATA")
		if appData == "" {
			// Fallback for Windows
			home, _ := os.UserHomeDir()
			appData = filepath.Join(home, "AppData", "Roaming")
		}
		return filepath.Join(appData, "argonaut", "config.toml")
	default:
		// Unix-like systems (Linux, macOS, BSD)
		if xdgConfig := os.Getenv("XDG_CONFIG_HOME"); xdgConfig != "" {
			return filepath.Join(xdgConfig, "argonaut", "config.toml")
		}
		home, _ := os.UserHomeDir()
		return filepath.Join(home, ".config", "argonaut", "config.toml")
	}
}

// EnsureArgonautConfigDir creates the config directory if it doesn't exist
func EnsureArgonautConfigDir() error {
	configPath := GetArgonautConfigPath()
	configDir := filepath.Dir(configPath)

	if _, err := os.Stat(configDir); os.IsNotExist(err) {
		return os.MkdirAll(configDir, 0755)
	}
	return nil
}

// ConfigFileExists returns true if the config file exists on disk
func ConfigFileExists() bool {
	configPath := GetArgonautConfigPath()
	_, err := os.Stat(configPath)
	return err == nil
}

// GetDefaultConfig returns a config with sensible defaults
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

// LoadArgonautConfig loads the Argonaut configuration with fallback to defaults
func LoadArgonautConfig() (*ArgonautConfig, error) {
	config, err := readConfigFile(GetArgonautConfigPath())
	if errors.Is(err, fs.ErrNotExist) {
		return GetDefaultConfig(), nil
	}
	if err != nil {
		return nil, err
	}

	// Apply defaults for missing fields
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

// readConfigFile reads and parses the config file at path. The error wraps
// fs.ErrNotExist when there is no file.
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

// SaveArgonautConfig saves the configuration to the config file. It returns
// an ErrUnreadableConfig error and writes nothing when the existing file
// cannot be read or parsed.
func SaveArgonautConfig(config *ArgonautConfig) error {
	return saveArgonautConfig(config, false)
}

// defaultViewMigrationComment explains a default_view that Argonaut wrote by
// itself when pinning the pre-2.18 clusters default during an upgrade.
const defaultViewMigrationComment = `# Newer Argonaut versions open the apps view by default. This line was added
# automatically on upgrade to keep the clusters view you were used to.
# Delete the default_view = 'clusters' line to switch to the new default.
`

// SaveArgonautConfigWithDefaultViewComment saves like SaveArgonautConfig but
// puts an explanatory comment above the default_view key. Note that comments
// don't survive later full saves (marshalling drops them), so this is a
// one-time explanation, not a permanent annotation.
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

	// Marshal to TOML with nice formatting
	data, err := toml.Marshal(config)
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	if withDefaultViewComment {
		data = bytes.Replace(data,
			[]byte("default_view ="),
			[]byte(defaultViewMigrationComment+"default_view ="), 1)
	}

	// Write to file
	if err := os.WriteFile(configPath, data, 0644); err != nil {
		return fmt.Errorf("failed to write config to %s: %w", configPath, err)
	}

	return nil
}

// checkOverwritable refuses to replace a config file that exists but cannot
// be read or parsed: the caller's config then holds defaults, and writing it
// would destroy the user's settings.
func checkOverwritable(path string) error {
	_, err := readConfigFile(path)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrUnreadableConfig, err)
}

// GetConfigPathForHelp returns the config path for display in help text
func GetConfigPathForHelp() string {
	return GetArgonautConfigPath()
}

// GetK9sCommand returns the k9s command path, defaulting to "k9s" if not configured.
// Priority: ARGONAUT_K9S_COMMAND env var > config file > default "k9s"
func (c *ArgonautConfig) GetK9sCommand() string {
	if envCmd := os.Getenv("ARGONAUT_K9S_COMMAND"); envCmd != "" {
		return envCmd
	}
	if c.K9s.Command != "" {
		return c.K9s.Command
	}
	return "k9s"
}

// GetK9sContext returns the k9s context override, or empty string if not configured
func (c *ArgonautConfig) GetK9sContext() string {
	return c.K9s.Context
}

// GetDiffViewer returns the external diff viewer command, or empty string if not configured
func (c *ArgonautConfig) GetDiffViewer() string {
	return c.Diff.Viewer
}

// GetDiffFormatter returns the diff formatter command, or empty string if not configured
func (c *ArgonautConfig) GetDiffFormatter() string {
	return c.Diff.Formatter
}

// GetPortForwardNamespace returns the namespace for kubectl port-forward, defaulting to "argocd"
func (c *ArgonautConfig) GetPortForwardNamespace() string {
	if c.PortForward.Namespace != "" {
		return c.PortForward.Namespace
	}
	return "argocd"
}

// GetClipboardCopyCommand returns the configured clipboard copy command, or empty for auto-detect
func (c *ArgonautConfig) GetClipboardCopyCommand() string {
	return c.Clipboard.CopyCommand
}

// GetClipboardPasteCommand returns the configured clipboard paste command, or empty for auto-detect
func (c *ArgonautConfig) GetClipboardPasteCommand() string {
	return c.Clipboard.PasteCommand
}

// GetRequestTimeoutString returns the raw string value of the request timeout configuration.
// If no timeout is configured, returns the default value of "10s".
// This method returns the raw string without validation.
func (c *ArgonautConfig) GetRequestTimeoutString() string {
	if c.HTTPTimeouts.RequestTimeout != "" {
		return c.HTTPTimeouts.RequestTimeout
	}
	return "10s"
}

// ParseDefaultView parses the default_view config value into a view, scope type, and scope value.
// Returns zero values if the input is empty. Returns an error message if the input is invalid.
// The view is returned as a string matching model.View constants (e.g. "apps", "clusters").
// When an argument is provided, drill-down logic applies:
//   - cluster+arg → namespaces view scoped to cluster
//   - namespace+arg → projects view scoped to namespace
//   - project+arg → apps view scoped to project
//   - appset+arg → apps view scoped to appset
//   - app+arg → apps view (no scope)
func (c *ArgonautConfig) ParseDefaultView() (view string, scopeType string, scopeValue string, errMsg string) {
	input := strings.TrimSpace(c.DefaultView)
	if input == "" {
		return "", "", "", ""
	}

	// Split on whitespace: command + optional arg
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

// defaultViewDef is what a default_view command opens.
type defaultViewDef struct {
	view      string // view to show (without arg)
	drillView string // view to show when arg is provided
	scopeType string // scope type when arg is provided
}

// defaultViewAliases maps all aliases to a canonical command name.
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

// GetRequestTimeout returns the parsed duration for request timeout, defaulting to 10s
// Validates that the timeout is positive and returns default if invalid
func (c *ArgonautConfig) GetRequestTimeout() time.Duration {
	if c.HTTPTimeouts.RequestTimeout == "" {
		return 10 * time.Second
	}

	duration, err := time.ParseDuration(c.HTTPTimeouts.RequestTimeout)
	if err != nil {
		// If parsing fails, return default
		return 10 * time.Second
	}

	// Validate that timeout is positive
	if duration <= 0 {
		// Log warning and return default for zero or negative durations
		return 10 * time.Second
	}

	return duration
}

// ErrUnreadableConfig marks a failure to read or parse the existing config
// file (as opposed to a failure to write it). Saves refuse to overwrite such
// a file.
var ErrUnreadableConfig = errors.New("could not read config")

// UpdateArgonautConfig loads the config file, applies mutate and saves it.
// When the file exists but cannot be read or parsed, it returns an
// ErrUnreadableConfig error and does not save, so a typo never replaces the
// user's file with defaults.
func UpdateArgonautConfig(mutate func(*ArgonautConfig)) error {
	cfg, err := LoadArgonautConfig()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnreadableConfig, err)
	}
	mutate(cfg)
	return SaveArgonautConfig(cfg)
}
