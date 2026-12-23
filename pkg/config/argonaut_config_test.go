package config

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestGetArgonautConfigPath(t *testing.T) {
	originalConfig := os.Getenv("ARGONAUT_CONFIG")
	originalXDG := os.Getenv("XDG_CONFIG_HOME")
	originalAppData := os.Getenv("APPDATA")

	defer func() {
		os.Setenv("ARGONAUT_CONFIG", originalConfig)
		os.Setenv("XDG_CONFIG_HOME", originalXDG)
		os.Setenv("APPDATA", originalAppData)
	}()

	tests := []struct {
		name     string
		envVars  map[string]string
		expected string
	}{
		{
			name: "ARGONAUT_CONFIG override",
			envVars: map[string]string{
				"ARGONAUT_CONFIG": "/custom/path/config.toml",
			},
			expected: "/custom/path/config.toml",
		},
		{
			name: "XDG_CONFIG_HOME on Unix",
			envVars: map[string]string{
				"ARGONAUT_CONFIG": "",
				"XDG_CONFIG_HOME": "/home/user/.config",
			},
			expected: func() string {
				if runtime.GOOS == "windows" {
					home, _ := os.UserHomeDir()
					return filepath.Join(home, "AppData", "Roaming", "argonaut", "config.toml")
				}
				return "/home/user/.config/argonaut/config.toml"
			}(),
		},
		{
			name: "Default Unix path",
			envVars: map[string]string{
				"ARGONAUT_CONFIG": "",
				"XDG_CONFIG_HOME": "",
			},
			expected: func() string {
				if runtime.GOOS == "windows" {
					home, _ := os.UserHomeDir()
					return filepath.Join(home, "AppData", "Roaming", "argonaut", "config.toml")
				}
				home, _ := os.UserHomeDir()
				return filepath.Join(home, ".config", "argonaut", "config.toml")
			}(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for key, value := range tt.envVars {
				if value == "" {
					os.Unsetenv(key)
				} else {
					os.Setenv(key, value)
				}
			}

			result := GetArgonautConfigPath()
			if result != tt.expected {
				t.Errorf("GetArgonautConfigPath() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestGetDefaultConfig(t *testing.T) {
	config := GetDefaultConfig()

	if config == nil {
		t.Fatal("GetDefaultConfig() returned nil")
	}

	if config.Appearance.Theme != DefaultThemeName {
		t.Errorf("Expected default theme %q, got %q", DefaultThemeName, config.Appearance.Theme)
	}
}

func TestLoadArgonautConfig_NoFile(t *testing.T) {
	tempDir := t.TempDir()

	originalConfig := os.Getenv("ARGONAUT_CONFIG")
	defer os.Setenv("ARGONAUT_CONFIG", originalConfig)

	configPath := filepath.Join(tempDir, "nonexistent", "config.toml")
	os.Setenv("ARGONAUT_CONFIG", configPath)

	config, err := LoadArgonautConfig()
	if err != nil {
		t.Errorf("LoadArgonautConfig() should not error when config file doesn't exist, got: %v", err)
	}

	if config == nil {
		t.Fatal("LoadArgonautConfig() returned nil config")
	}

	if config.Appearance.Theme != DefaultThemeName {
		t.Errorf("Expected default theme %q when no config file exists, got %q", DefaultThemeName, config.Appearance.Theme)
	}
}

func TestSaveAndLoadArgonautConfig(t *testing.T) {
	tempDir := t.TempDir()

	originalConfig := os.Getenv("ARGONAUT_CONFIG")
	defer os.Setenv("ARGONAUT_CONFIG", originalConfig)

	configPath := filepath.Join(tempDir, "test_config.toml")
	os.Setenv("ARGONAUT_CONFIG", configPath)

	testConfig := &ArgonautConfig{
		Appearance: AppearanceConfig{
			Theme: "dracula",
			Overrides: map[string]string{
				"accent": "#ff0000",
			},
		},
	}

	err := SaveArgonautConfig(testConfig)
	if err != nil {
		t.Fatalf("SaveArgonautConfig() failed: %v", err)
	}

	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		t.Fatal("Config file was not created")
	}

	loadedConfig, err := LoadArgonautConfig()
	if err != nil {
		t.Fatalf("LoadArgonautConfig() failed: %v", err)
	}

	if loadedConfig.Appearance.Theme != testConfig.Appearance.Theme {
		t.Errorf("Theme mismatch: expected %q, got %q", testConfig.Appearance.Theme, loadedConfig.Appearance.Theme)
	}

	if loadedConfig.Appearance.Overrides["accent"] != testConfig.Appearance.Overrides["accent"] {
		t.Errorf("Override mismatch: expected %q, got %q",
			testConfig.Appearance.Overrides["accent"],
			loadedConfig.Appearance.Overrides["accent"])
	}
}

func TestLoadArgonautConfig_InvalidTOML(t *testing.T) {
	tempDir := t.TempDir()

	originalConfig := os.Getenv("ARGONAUT_CONFIG")
	defer os.Setenv("ARGONAUT_CONFIG", originalConfig)

	configPath := filepath.Join(tempDir, "invalid_config.toml")
	os.Setenv("ARGONAUT_CONFIG", configPath)

	err := os.WriteFile(configPath, []byte("invalid toml content [[["), 0644)
	if err != nil {
		t.Fatalf("Failed to write test file: %v", err)
	}

	_, err = LoadArgonautConfig()
	if err == nil {
		t.Error("LoadArgonautConfig() should fail with invalid TOML")
	}
}

func TestEnsureArgonautConfigDir(t *testing.T) {
	tempDir := t.TempDir()

	originalConfig := os.Getenv("ARGONAUT_CONFIG")
	defer os.Setenv("ARGONAUT_CONFIG", originalConfig)

	configPath := filepath.Join(tempDir, "nested", "dirs", "config.toml")
	os.Setenv("ARGONAUT_CONFIG", configPath)

	configDir := filepath.Dir(configPath)
	if _, err := os.Stat(configDir); !os.IsNotExist(err) {
		t.Fatal("Config directory should not exist initially")
	}

	err := EnsureArgonautConfigDir()
	if err != nil {
		t.Fatalf("EnsureArgonautConfigDir() failed: %v", err)
	}

	if _, err := os.Stat(configDir); os.IsNotExist(err) {
		t.Fatal("Config directory was not created")
	}

	err = EnsureArgonautConfigDir()
	if err != nil {
		t.Errorf("EnsureArgonautConfigDir() should not error when directory exists: %v", err)
	}
}

func TestK9sConfigGetters(t *testing.T) {
	tests := []struct {
		name          string
		config        *ArgonautConfig
		expectCommand string
		expectContext string
	}{
		{
			name:          "empty config returns defaults",
			config:        &ArgonautConfig{},
			expectCommand: "k9s",
			expectContext: "",
		},
		{
			name: "custom k9s command",
			config: &ArgonautConfig{
				K9s: K9sConfig{
					Command: "/usr/local/bin/k9s",
				},
			},
			expectCommand: "/usr/local/bin/k9s",
			expectContext: "",
		},
		{
			name: "custom k9s context",
			config: &ArgonautConfig{
				K9s: K9sConfig{
					Context: "production-cluster",
				},
			},
			expectCommand: "k9s",
			expectContext: "production-cluster",
		},
		{
			name: "both command and context set",
			config: &ArgonautConfig{
				K9s: K9sConfig{
					Command: "/opt/k9s/bin/k9s",
					Context: "staging",
				},
			},
			expectCommand: "/opt/k9s/bin/k9s",
			expectContext: "staging",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.config.GetK9sCommand(); got != tt.expectCommand {
				t.Errorf("GetK9sCommand() = %q, want %q", got, tt.expectCommand)
			}
			if got := tt.config.GetK9sContext(); got != tt.expectContext {
				t.Errorf("GetK9sContext() = %q, want %q", got, tt.expectContext)
			}
		})
	}
}

func TestDiffConfigGetters(t *testing.T) {
	tests := []struct {
		name            string
		config          *ArgonautConfig
		expectViewer    string
		expectFormatter string
	}{
		{
			name:            "empty config returns empty strings",
			config:          &ArgonautConfig{},
			expectViewer:    "",
			expectFormatter: "",
		},
		{
			name: "custom diff viewer",
			config: &ArgonautConfig{
				Diff: DiffConfig{
					Viewer: "code --diff {left} {right}",
				},
			},
			expectViewer:    "code --diff {left} {right}",
			expectFormatter: "",
		},
		{
			name: "custom diff formatter",
			config: &ArgonautConfig{
				Diff: DiffConfig{
					Formatter: "delta --side-by-side",
				},
			},
			expectViewer:    "",
			expectFormatter: "delta --side-by-side",
		},
		{
			name: "both viewer and formatter set",
			config: &ArgonautConfig{
				Diff: DiffConfig{
					Viewer:    "vimdiff",
					Formatter: "colordiff",
				},
			},
			expectViewer:    "vimdiff",
			expectFormatter: "colordiff",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.config.GetDiffViewer(); got != tt.expectViewer {
				t.Errorf("GetDiffViewer() = %q, want %q", got, tt.expectViewer)
			}
			if got := tt.config.GetDiffFormatter(); got != tt.expectFormatter {
				t.Errorf("GetDiffFormatter() = %q, want %q", got, tt.expectFormatter)
			}
		})
	}
}

func TestSaveAndLoadK9sAndDiffConfig(t *testing.T) {
	tempDir := t.TempDir()

	originalConfig := os.Getenv("ARGONAUT_CONFIG")
	defer os.Setenv("ARGONAUT_CONFIG", originalConfig)

	configPath := filepath.Join(tempDir, "test_k9s_diff_config.toml")
	os.Setenv("ARGONAUT_CONFIG", configPath)

	testConfig := &ArgonautConfig{
		Appearance: AppearanceConfig{
			Theme: "dracula",
		},
		K9s: K9sConfig{
			Command: "/custom/k9s",
			Context: "my-cluster",
		},
		Diff: DiffConfig{
			Viewer:    "meld {left} {right}",
			Formatter: "delta --line-numbers",
		},
	}

	err := SaveArgonautConfig(testConfig)
	if err != nil {
		t.Fatalf("SaveArgonautConfig() failed: %v", err)
	}

	loadedConfig, err := LoadArgonautConfig()
	if err != nil {
		t.Fatalf("LoadArgonautConfig() failed: %v", err)
	}

	if loadedConfig.GetK9sCommand() != testConfig.K9s.Command {
		t.Errorf("K9s Command mismatch: expected %q, got %q",
			testConfig.K9s.Command, loadedConfig.GetK9sCommand())
	}
	if loadedConfig.GetK9sContext() != testConfig.K9s.Context {
		t.Errorf("K9s Context mismatch: expected %q, got %q",
			testConfig.K9s.Context, loadedConfig.GetK9sContext())
	}

	if loadedConfig.GetDiffViewer() != testConfig.Diff.Viewer {
		t.Errorf("Diff Viewer mismatch: expected %q, got %q",
			testConfig.Diff.Viewer, loadedConfig.GetDiffViewer())
	}
	if loadedConfig.GetDiffFormatter() != testConfig.Diff.Formatter {
		t.Errorf("Diff Formatter mismatch: expected %q, got %q",
			testConfig.Diff.Formatter, loadedConfig.GetDiffFormatter())
	}
}

func TestPortForwardConfigGetters(t *testing.T) {
	tests := []struct {
		name            string
		config          *ArgonautConfig
		expectNamespace string
	}{
		{
			name:            "empty config returns default argocd",
			config:          &ArgonautConfig{},
			expectNamespace: "argocd",
		},
		{
			name: "custom namespace from config",
			config: &ArgonautConfig{
				PortForward: PortForwardConfig{
					Namespace: "custom-ns",
				},
			},
			expectNamespace: "custom-ns",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.config.GetPortForwardNamespace(); got != tt.expectNamespace {
				t.Errorf("GetPortForwardNamespace() = %q, want %q", got, tt.expectNamespace)
			}
		})
	}
}

func TestHTTPTimeoutConfigGetters(t *testing.T) {
	tests := []struct {
		name                 string
		config               *ArgonautConfig
		expectRawString      string
		expectParsedDuration string
	}{
		{
			name:                 "empty config returns default 10s",
			config:               &ArgonautConfig{},
			expectRawString:      "10s",
			expectParsedDuration: "10s",
		},
		{
			name: "custom timeout 30s",
			config: &ArgonautConfig{
				HTTPTimeouts: HTTPTimeoutConfig{
					RequestTimeout: "30s",
				},
			},
			expectRawString:      "30s",
			expectParsedDuration: "30s",
		},
		{
			name: "custom timeout 1m",
			config: &ArgonautConfig{
				HTTPTimeouts: HTTPTimeoutConfig{
					RequestTimeout: "1m",
				},
			},
			expectRawString:      "1m",
			expectParsedDuration: "1m0s",
		},
		{
			name: "custom timeout 90s",
			config: &ArgonautConfig{
				HTTPTimeouts: HTTPTimeoutConfig{
					RequestTimeout: "90s",
				},
			},
			expectRawString:      "90s",
			expectParsedDuration: "1m30s",
		},
		{
			name: "invalid timeout returns default",
			config: &ArgonautConfig{
				HTTPTimeouts: HTTPTimeoutConfig{
					RequestTimeout: "invalid",
				},
			},
			expectRawString:      "invalid",
			expectParsedDuration: "10s",
		},
		{
			name: "zero timeout returns default",
			config: &ArgonautConfig{
				HTTPTimeouts: HTTPTimeoutConfig{
					RequestTimeout: "0s",
				},
			},
			expectRawString:      "0s",
			expectParsedDuration: "10s",
		},
		{
			name: "negative timeout returns default",
			config: &ArgonautConfig{
				HTTPTimeouts: HTTPTimeoutConfig{
					RequestTimeout: "-5s",
				},
			},
			expectRawString:      "-5s",
			expectParsedDuration: "10s",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.config.GetRequestTimeoutString(); got != tt.expectRawString {
				t.Errorf("GetRequestTimeoutString() = %q, want %q", got, tt.expectRawString)
			}

			gotDuration := tt.config.GetRequestTimeout()
			if gotDuration.String() != tt.expectParsedDuration {
				t.Errorf("GetRequestTimeout() = %q, want %q", gotDuration.String(), tt.expectParsedDuration)
			}
		})
	}
}

func TestParseDefaultView(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantView  string
		wantScope string
		wantValue string
		wantErr   bool
	}{
		{name: "empty string", input: "", wantView: "", wantScope: "", wantValue: ""},

		{name: "apps", input: "apps", wantView: "apps", wantScope: "", wantValue: ""},
		{name: "app", input: "app", wantView: "apps", wantScope: "", wantValue: ""},
		{name: "application", input: "application", wantView: "apps", wantScope: "", wantValue: ""},
		{name: "applications", input: "applications", wantView: "apps", wantScope: "", wantValue: ""},
		{name: "clusters", input: "clusters", wantView: "clusters", wantScope: "", wantValue: ""},
		{name: "cluster", input: "cluster", wantView: "clusters", wantScope: "", wantValue: ""},
		{name: "cls", input: "cls", wantView: "clusters", wantScope: "", wantValue: ""},
		{name: "namespaces", input: "namespaces", wantView: "namespaces", wantScope: "", wantValue: ""},
		{name: "namespace", input: "namespace", wantView: "namespaces", wantScope: "", wantValue: ""},
		{name: "ns", input: "ns", wantView: "namespaces", wantScope: "", wantValue: ""},
		{name: "projects", input: "projects", wantView: "projects", wantScope: "", wantValue: ""},
		{name: "project", input: "project", wantView: "projects", wantScope: "", wantValue: ""},
		{name: "proj", input: "proj", wantView: "projects", wantScope: "", wantValue: ""},
		{name: "appsets", input: "appsets", wantView: "applicationsets", wantScope: "", wantValue: ""},
		{name: "appset", input: "appset", wantView: "applicationsets", wantScope: "", wantValue: ""},
		{name: "applicationsets", input: "applicationsets", wantView: "applicationsets", wantScope: "", wantValue: ""},
		{name: "applicationset", input: "applicationset", wantView: "applicationsets", wantScope: "", wantValue: ""},
		{name: "as", input: "as", wantView: "applicationsets", wantScope: "", wantValue: ""},

		{name: "cluster with arg", input: "cluster production", wantView: "namespaces", wantScope: "cluster", wantValue: "production"},
		{name: "cls with arg", input: "cls production", wantView: "namespaces", wantScope: "cluster", wantValue: "production"},
		{name: "ns with arg", input: "ns my-namespace", wantView: "projects", wantScope: "namespace", wantValue: "my-namespace"},
		{name: "namespace with arg", input: "namespace my-namespace", wantView: "projects", wantScope: "namespace", wantValue: "my-namespace"},
		{name: "project with arg", input: "project myproj", wantView: "apps", wantScope: "project", wantValue: "myproj"},
		{name: "proj with arg", input: "proj myproj", wantView: "apps", wantScope: "project", wantValue: "myproj"},
		{name: "appset with arg", input: "appset myset", wantView: "apps", wantScope: "appset", wantValue: "myset"},
		{name: "as with arg", input: "as myset", wantView: "apps", wantScope: "appset", wantValue: "myset"},
		{name: "apps with arg (no scope)", input: "apps myapp", wantView: "apps", wantScope: "", wantValue: ""},

		{name: "invalid tree", input: "tree", wantView: "", wantScope: "", wantValue: "", wantErr: true},
		{name: "invalid unknown", input: "unknown", wantView: "", wantScope: "", wantValue: "", wantErr: true},
		{name: "invalid sync", input: "sync", wantView: "", wantScope: "", wantValue: "", wantErr: true},

		{name: "leading/trailing whitespace", input: "  apps  ", wantView: "apps", wantScope: "", wantValue: ""},
		{name: "extra whitespace between", input: "ns   my-namespace", wantView: "projects", wantScope: "namespace", wantValue: "my-namespace"},
		{name: "only whitespace", input: "   ", wantView: "", wantScope: "", wantValue: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &ArgonautConfig{DefaultView: tt.input}
			view, scopeType, scopeValue, errMsg := cfg.ParseDefaultView()
			if view != tt.wantView {
				t.Errorf("view = %q, want %q", view, tt.wantView)
			}
			if scopeType != tt.wantScope {
				t.Errorf("scopeType = %q, want %q", scopeType, tt.wantScope)
			}
			if scopeValue != tt.wantValue {
				t.Errorf("scopeValue = %q, want %q", scopeValue, tt.wantValue)
			}
			if tt.wantErr && errMsg == "" {
				t.Error("expected error message, got empty")
			}
			if !tt.wantErr && errMsg != "" {
				t.Errorf("unexpected error message: %q", errMsg)
			}
		})
	}
}

func TestSaveAndLoadHTTPTimeoutConfig(t *testing.T) {
	tempDir := t.TempDir()

	originalConfig := os.Getenv("ARGONAUT_CONFIG")
	defer os.Setenv("ARGONAUT_CONFIG", originalConfig)

	configPath := filepath.Join(tempDir, "test_timeout_config.toml")
	os.Setenv("ARGONAUT_CONFIG", configPath)

	testConfig := &ArgonautConfig{
		Appearance: AppearanceConfig{
			Theme: "dracula",
		},
		HTTPTimeouts: HTTPTimeoutConfig{
			RequestTimeout: "45s",
		},
	}

	err := SaveArgonautConfig(testConfig)
	if err != nil {
		t.Fatalf("SaveArgonautConfig() failed: %v", err)
	}

	loadedConfig, err := LoadArgonautConfig()
	if err != nil {
		t.Fatalf("LoadArgonautConfig() failed: %v", err)
	}

	if loadedConfig.GetRequestTimeoutString() != "45s" {
		t.Errorf("RequestTimeout mismatch: expected %q, got %q",
			"45s", loadedConfig.GetRequestTimeoutString())
	}

	expectedDuration := "45s"
	if loadedConfig.GetRequestTimeout().String() != expectedDuration {
		t.Errorf("Parsed timeout mismatch: expected %q, got %q",
			expectedDuration, loadedConfig.GetRequestTimeout().String())
	}
}

func TestIsUpdateCheckEnabled(t *testing.T) {
	tt := false
	tr := true

	tests := []struct {
		name string
		cfg  *ArgonautConfig
		want bool
	}{
		{"nil config defaults to enabled", nil, true},
		{"unset key defaults to enabled", &ArgonautConfig{}, true},
		{"explicit true", &ArgonautConfig{Updates: UpdatesConfig{CheckEnabled: &tr}}, true},
		{"explicit false", &ArgonautConfig{Updates: UpdatesConfig{CheckEnabled: &tt}}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.cfg.IsUpdateCheckEnabled(); got != tc.want {
				t.Errorf("IsUpdateCheckEnabled() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSaveAndLoadUpdatesConfig(t *testing.T) {
	tests := []struct {
		name              string
		toml              string
		wantEnabled       bool
		wantExplicitlySet bool
	}{
		{"absent section → default-true", ``, true, false},
		{"explicit true", "[updates]\ncheck_enabled = true\n", true, true},
		{"explicit false", "[updates]\ncheck_enabled = false\n", false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tempDir := t.TempDir()
			originalConfig := os.Getenv("ARGONAUT_CONFIG")
			defer os.Setenv("ARGONAUT_CONFIG", originalConfig)

			configPath := filepath.Join(tempDir, "test_config.toml")
			os.Setenv("ARGONAUT_CONFIG", configPath)
			if err := os.WriteFile(configPath, []byte(tc.toml), 0o644); err != nil {
				t.Fatalf("write config: %v", err)
			}

			loaded, err := LoadArgonautConfig()
			if err != nil {
				t.Fatalf("LoadArgonautConfig: %v", err)
			}
			if got := loaded.IsUpdateCheckEnabled(); got != tc.wantEnabled {
				t.Errorf("IsUpdateCheckEnabled() = %v, want %v", got, tc.wantEnabled)
			}
			set := loaded.Updates.CheckEnabled != nil
			if set != tc.wantExplicitlySet {
				t.Errorf("CheckEnabled pointer set = %v, want %v", set, tc.wantExplicitlySet)
			}
		})
	}
}

func TestIsEventsAutoOpenEnabled(t *testing.T) {
	tr, fa := true, false

	tests := []struct {
		name string
		cfg  *ArgonautConfig
		want bool
	}{
		{"nil config defaults to enabled", nil, true},
		{"unset key defaults to enabled", &ArgonautConfig{}, true},
		{"explicit true", &ArgonautConfig{Events: EventsConfig{AutoOpen: &tr}}, true},
		{"explicit false", &ArgonautConfig{Events: EventsConfig{AutoOpen: &fa}}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.cfg.IsEventsAutoOpenEnabled(); got != tc.want {
				t.Errorf("IsEventsAutoOpenEnabled() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestLoadEventsAutoOpenFromToml(t *testing.T) {
	tests := []struct {
		name string
		toml string
		want bool
	}{
		{"absent section → default-true", ``, true},
		{"explicit false", "[events]\nauto_open = false\n", false},
		{"explicit true", "[events]\nauto_open = true\n", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tempDir := t.TempDir()
			originalConfig := os.Getenv("ARGONAUT_CONFIG")
			defer os.Setenv("ARGONAUT_CONFIG", originalConfig)

			configPath := filepath.Join(tempDir, "test_config.toml")
			os.Setenv("ARGONAUT_CONFIG", configPath)
			if err := os.WriteFile(configPath, []byte(tc.toml), 0o644); err != nil {
				t.Fatalf("write config: %v", err)
			}

			loaded, err := LoadArgonautConfig()
			if err != nil {
				t.Fatalf("LoadArgonautConfig: %v", err)
			}
			if got := loaded.IsEventsAutoOpenEnabled(); got != tc.want {
				t.Errorf("IsEventsAutoOpenEnabled() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestGetEventsRefreshInterval(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want time.Duration
	}{
		{"default when unset", "", 10 * time.Second},
		{"custom interval", "30s", 30 * time.Second},
		{"zero disables", "0", 0},
		{"negative disables", "-5s", 0},
		{"garbage falls back to default", "soon", 10 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &ArgonautConfig{Events: EventsConfig{RefreshInterval: tt.raw}}
			if got := c.GetEventsRefreshInterval(); got != tt.want {
				t.Errorf("GetEventsRefreshInterval(%q) = %v, want %v", tt.raw, got, tt.want)
			}
		})
	}
}

func TestSaveArgonautConfigWithDefaultViewComment(t *testing.T) {
	tempDir := t.TempDir()
	t.Setenv("ARGONAUT_CONFIG", filepath.Join(tempDir, "config.toml"))

	cfg := GetDefaultConfig()
	cfg.DefaultView = "clusters"

	if err := SaveArgonautConfigWithDefaultViewComment(cfg); err != nil {
		t.Fatalf("SaveArgonautConfigWithDefaultViewComment() failed: %v", err)
	}

	data, err := os.ReadFile(GetArgonautConfigPath())
	if err != nil {
		t.Fatalf("reading saved config: %v", err)
	}
	content := string(data)

	idx := strings.Index(content, "default_view =")
	if idx == -1 {
		t.Fatalf("saved config is missing default_view:\n%s", content)
	}
	before := content[:idx]
	if !strings.Contains(before, "# ") {
		t.Errorf("expected explanatory comment above default_view, got:\n%s", content)
	}
	if !strings.Contains(before, "apps view by default") {
		t.Errorf("comment should explain the new apps default, got:\n%s", content)
	}

	loaded, err := LoadArgonautConfig()
	if err != nil {
		t.Fatalf("LoadArgonautConfig() failed on commented file: %v", err)
	}
	if loaded.DefaultView != "clusters" {
		t.Errorf("expected default_view to round-trip as clusters, got %q", loaded.DefaultView)
	}
}

func TestIsDeltaHintEnabled(t *testing.T) {
	tr, fa := true, false

	tests := []struct {
		name string
		cfg  *ArgonautConfig
		want bool
	}{
		{"nil config defaults to enabled", nil, true},
		{"unset key defaults to enabled", &ArgonautConfig{}, true},
		{"explicit true", &ArgonautConfig{Diff: DiffConfig{DeltaHint: &tr}}, true},
		{"explicit false", &ArgonautConfig{Diff: DiffConfig{DeltaHint: &fa}}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.cfg.IsDeltaHintEnabled(); got != tc.want {
				t.Errorf("IsDeltaHintEnabled() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestLoadDeltaHintSettingsFromToml(t *testing.T) {
	tempDir := t.TempDir()
	originalConfig := os.Getenv("ARGONAUT_CONFIG")
	defer os.Setenv("ARGONAUT_CONFIG", originalConfig)

	configPath := filepath.Join(tempDir, "test_config.toml")
	os.Setenv("ARGONAUT_CONFIG", configPath)
	toml := "[diff]\ndelta_hint = false\ndelta_hint_shown = 2\n"
	if err := os.WriteFile(configPath, []byte(toml), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	loaded, err := LoadArgonautConfig()
	if err != nil {
		t.Fatalf("LoadArgonautConfig: %v", err)
	}
	if loaded.IsDeltaHintEnabled() {
		t.Error("delta_hint = false should disable the hint")
	}
	if loaded.Diff.DeltaHintShown != 2 {
		t.Errorf("DeltaHintShown = %d, want 2", loaded.Diff.DeltaHintShown)
	}
}

func TestUpdateArgonautConfig_LeavesAnUnparsableFileUntouched(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("ARGONAUT_CONFIG", configPath)
	broken := "# my settings\n[diff\nviewer = \"meld {left} {right}\"\n"
	if err := os.WriteFile(configPath, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}

	err := UpdateArgonautConfig(func(c *ArgonautConfig) { c.Appearance.Theme = "dracula" })

	if !errors.Is(err, ErrUnreadableConfig) {
		t.Errorf("expected ErrUnreadableConfig, got %v", err)
	}
	if got, _ := os.ReadFile(configPath); string(got) != broken {
		t.Errorf("config file changed:\n%s", got)
	}
}

func TestUpdateArgonautConfig_KeepsOtherSettings(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("ARGONAUT_CONFIG", configPath)
	if err := os.WriteFile(configPath, []byte("[diff]\nviewer = \"meld {left} {right}\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := UpdateArgonautConfig(func(c *ArgonautConfig) { c.Appearance.Theme = "dracula" }); err != nil {
		t.Fatal(err)
	}

	loaded, err := LoadArgonautConfig()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Appearance.Theme != "dracula" || loaded.Diff.Viewer != "meld {left} {right}" {
		t.Errorf("got theme %q viewer %q", loaded.Appearance.Theme, loaded.Diff.Viewer)
	}
}

func TestUpdateArgonautConfig_CreatesAMissingFileFromDefaults(t *testing.T) {
	t.Setenv("ARGONAUT_CONFIG", filepath.Join(t.TempDir(), "config.toml"))

	if err := UpdateArgonautConfig(func(c *ArgonautConfig) { c.Diff.DeltaHintShown = 1 }); err != nil {
		t.Fatal(err)
	}

	loaded, _ := LoadArgonautConfig()
	if loaded.Diff.DeltaHintShown != 1 || loaded.Appearance.Theme != DefaultThemeName {
		t.Errorf("got shown=%d theme=%q", loaded.Diff.DeltaHintShown, loaded.Appearance.Theme)
	}
}

func writeBrokenConfig(t *testing.T) (string, string) {
	t.Helper()
	configPath := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("ARGONAUT_CONFIG", configPath)
	broken := "# my settings\n[diff\nviewer = \"meld {left} {right}\"\n"
	if err := os.WriteFile(configPath, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	return configPath, broken
}

func TestSaveArgonautConfig_LeavesAnUnparsableFileUntouched(t *testing.T) {
	configPath, broken := writeBrokenConfig(t)

	err := SaveArgonautConfig(GetDefaultConfig())

	if !errors.Is(err, ErrUnreadableConfig) {
		t.Errorf("expected ErrUnreadableConfig, got %v", err)
	}
	if got, _ := os.ReadFile(configPath); string(got) != broken {
		t.Errorf("config file changed:\n%s", got)
	}
}

func TestSaveArgonautConfigWithDefaultViewComment_LeavesAnUnparsableFileUntouched(t *testing.T) {
	configPath, broken := writeBrokenConfig(t)
	cfg := GetDefaultConfig()
	cfg.DefaultView = "clusters"

	err := SaveArgonautConfigWithDefaultViewComment(cfg)

	if !errors.Is(err, ErrUnreadableConfig) {
		t.Errorf("expected ErrUnreadableConfig, got %v", err)
	}
	if got, _ := os.ReadFile(configPath); string(got) != broken {
		t.Errorf("config file changed:\n%s", got)
	}
}

func TestSaveArgonautConfig_LeavesAnUnreadableFileUntouched(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions and a non-root user")
	}
	configPath := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("ARGONAUT_CONFIG", configPath)
	const writableButNotReadable = 0o200
	if err := os.WriteFile(configPath, []byte("[diff]\nviewer = \"meld\"\n"), writableButNotReadable); err != nil {
		t.Fatal(err)
	}

	err := SaveArgonautConfig(GetDefaultConfig())

	if !errors.Is(err, ErrUnreadableConfig) {
		t.Errorf("expected ErrUnreadableConfig, got %v", err)
	}
	if err := os.Chmod(configPath, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(configPath); string(got) != "[diff]\nviewer = \"meld\"\n" {
		t.Errorf("config file changed:\n%s", got)
	}
}

func TestSaveArgonautConfig_ReplacesAParsableFile(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("ARGONAUT_CONFIG", configPath)
	if err := os.WriteFile(configPath, []byte("[appearance]\ntheme = \"nord\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := GetDefaultConfig()
	cfg.Appearance.Theme = "dracula"

	if err := SaveArgonautConfig(cfg); err != nil {
		t.Fatal(err)
	}

	loaded, err := LoadArgonautConfig()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Appearance.Theme != "dracula" {
		t.Errorf("theme = %q, want dracula", loaded.Appearance.Theme)
	}
}
