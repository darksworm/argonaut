package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/darksworm/argonaut/pkg/model"
	"gopkg.in/yaml.v3"
)

// ArgoContext represents an ArgoCD context configuration
type ArgoContext struct {
	Name   string `yaml:"name"`
	Server string `yaml:"server"`
	User   string `yaml:"user"`
}

// ArgoServer represents an ArgoCD server configuration
type ArgoServer struct {
	Server          string `yaml:"server"`
	Core            bool   `yaml:"core,omitempty"`
	GrpcWeb         bool   `yaml:"grpc-web,omitempty"`
	GrpcWebRootPath string `yaml:"grpc-web-root-path,omitempty"`
	Insecure        bool   `yaml:"insecure,omitempty"`
	PlainText       bool   `yaml:"plain-text,omitempty"`
}

// ArgoUser represents an ArgoCD user configuration
type ArgoUser struct {
	Name      string `yaml:"name"`
	AuthToken string `yaml:"auth-token,omitempty"`
}

// ArgoCLIConfig represents the complete ArgoCD CLI configuration
type ArgoCLIConfig struct {
	Contexts       []ArgoContext `yaml:"contexts,omitempty"`
	Servers        []ArgoServer  `yaml:"servers,omitempty"`
	Users          []ArgoUser    `yaml:"users,omitempty"`
	CurrentContext string        `yaml:"current-context,omitempty"`
	PromptsEnabled bool          `yaml:"prompts-enabled,omitempty"`
}

// GetConfigPath returns the path to the ArgoCD CLI configuration file
// This follows the same logic as ArgoCD CLI for locating the config file
func GetConfigPath() string {
	// Check for explicitly set config path (for compatibility)
	if configPath := os.Getenv("ARGOCD_CONFIG"); configPath != "" {
		return configPath
	}

	// Check for manually defined config directory
	if configDir := os.Getenv("ARGOCD_CONFIG_DIR"); configDir != "" {
		return filepath.Join(configDir, "config")
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	// Check legacy config directory (~/.argocd) if it exists
	legacyConfigPath := filepath.Join(homeDir, ".argocd", "config")
	if _, err := os.Stat(legacyConfigPath); err == nil {
		return legacyConfigPath
	}

	// Check XDG_CONFIG_HOME
	if xdgConfig := os.Getenv("XDG_CONFIG_HOME"); xdgConfig != "" {
		return filepath.Join(xdgConfig, "argocd", "config")
	}

	// Default to ~/.config/argocd/config
	return filepath.Join(homeDir, ".config", "argocd", "config")
}

// ReadCLIConfig reads and parses the ArgoCD CLI configuration
func ReadCLIConfig() (*ArgoCLIConfig, error) {
	return ReadCLIConfigFromPath(GetConfigPath())
}

// ReadCLIConfigFromPath reads the ArgoCD CLI configuration from a specific path
func ReadCLIConfigFromPath(configPath string) (*ArgoCLIConfig, error) {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read ArgoCD config from %s: %w", configPath, err)
	}

	var config ArgoCLIConfig
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("failed to parse ArgoCD config: %w", err)
	}

	return &config, nil
}

// GetCurrentServer returns the server URL for the current context
func (c *ArgoCLIConfig) GetCurrentServer() (string, error) {
	if c.CurrentContext == "" {
		return "", fmt.Errorf("no current context set in ArgoCD config")
	}

	ctx := c.contextByName(c.CurrentContext)
	if ctx == nil {
		return "", fmt.Errorf("context %s not found in ArgoCD config", c.CurrentContext)
	}
	if ctx.Server == "" {
		return "", fmt.Errorf("no server specified for context %s", c.CurrentContext)
	}
	return ctx.Server, nil
}

// contextByName returns the first context with the given name, or nil.
func (c *ArgoCLIConfig) contextByName(name string) *ArgoContext {
	for i := range c.Contexts {
		if c.Contexts[i].Name == name {
			return &c.Contexts[i]
		}
	}
	return nil
}

// GetCurrentServerConfig returns the server configuration for the current context
func (c *ArgoCLIConfig) GetCurrentServerConfig() (*ArgoServer, error) {
	serverURL, err := c.GetCurrentServer()
	if err != nil {
		return nil, err
	}

	for _, server := range c.Servers {
		if server.Server == serverURL {
			return &server, nil
		}
	}

	return nil, fmt.Errorf("server configuration not found for %s", serverURL)
}

// IsCurrentServerCore returns true if the current server is running in core mode
func (c *ArgoCLIConfig) IsCurrentServerCore() (bool, error) {
	serverConfig, err := c.GetCurrentServerConfig()
	if err != nil {
		return false, err
	}
	return serverConfig.Core, nil
}

// IsPortForwardMode returns true if the current server is configured for port-forward mode
// This is indicated by the server URL being exactly "port-forward"
func (c *ArgoCLIConfig) IsPortForwardMode() (bool, error) {
	server, err := c.GetCurrentServer()
	if err != nil {
		return false, err
	}
	return server == "port-forward", nil
}

// GetCurrentToken returns the auth token for the current context
func (c *ArgoCLIConfig) GetCurrentToken() (string, error) {
	if c.CurrentContext == "" {
		return "", fmt.Errorf("no current context set in ArgoCD config")
	}

	var currentUser string
	if ctx := c.contextByName(c.CurrentContext); ctx != nil {
		currentUser = ctx.User
	}

	if currentUser == "" {
		return "", fmt.Errorf("no user specified for context %s", c.CurrentContext)
	}

	user := c.userByName(currentUser)
	if user == nil {
		return "", fmt.Errorf("user %s not found in ArgoCD config", currentUser)
	}
	if user.AuthToken == "" {
		return "", fmt.Errorf("no auth token found for user %s. Please run 'argocd login' to authenticate", currentUser)
	}
	return user.AuthToken, nil
}

// userByName returns the first user with the given name, or nil.
func (c *ArgoCLIConfig) userByName(name string) *ArgoUser {
	for i := range c.Users {
		if c.Users[i].Name == name {
			return &c.Users[i]
		}
	}
	return nil
}

// ToServerConfig converts the ArgoCD CLI config to our internal Server model
func (c *ArgoCLIConfig) ToServerConfig() (*model.Server, error) {
	serverConfig, err := c.GetCurrentServerConfig()
	if err != nil {
		return nil, err
	}

	token, err := c.GetCurrentToken()
	if err != nil {
		return nil, err
	}

	baseURL := ensureHTTPS(serverConfig.Server, serverConfig.PlainText)

	return &model.Server{
		BaseURL:         baseURL,
		Token:           token,
		Insecure:        serverConfig.Insecure,
		GrpcWebRootPath: serverConfig.GrpcWebRootPath,
	}, nil
}

// GetContextNames returns a sorted list of all context names
func (c *ArgoCLIConfig) GetContextNames() []string {
	names := make([]string, 0, len(c.Contexts))
	for _, ctx := range c.Contexts {
		names = append(names, ctx.Name)
	}
	sort.Strings(names)
	return names
}

// ToServerConfigForContext converts a named context to a Server model
func (c *ArgoCLIConfig) ToServerConfigForContext(contextName string) (*model.Server, error) {
	ctx := c.contextByName(contextName)
	if ctx == nil {
		return nil, fmt.Errorf("context %q not found in ArgoCD config", contextName)
	}

	if ctx.Server == "" {
		return nil, fmt.Errorf("no server specified for context %q", contextName)
	}

	serverConfig := c.serverByURL(ctx.Server)
	if serverConfig == nil {
		return nil, fmt.Errorf("server configuration not found for %s", ctx.Server)
	}

	token, err := c.contextToken(ctx, contextName)
	if err != nil {
		return nil, err
	}

	baseURL := ensureHTTPS(serverConfig.Server, serverConfig.PlainText)

	return &model.Server{
		BaseURL:         baseURL,
		Token:           token,
		Insecure:        serverConfig.Insecure,
		GrpcWebRootPath: serverConfig.GrpcWebRootPath,
	}, nil
}

// serverByURL returns the first server config with the given URL, or nil.
func (c *ArgoCLIConfig) serverByURL(serverURL string) *ArgoServer {
	for i := range c.Servers {
		if c.Servers[i].Server == serverURL {
			return &c.Servers[i]
		}
	}
	return nil
}

// contextToken returns the auth token of the context's user.
func (c *ArgoCLIConfig) contextToken(ctx *ArgoContext, contextName string) (string, error) {
	if ctx.User == "" {
		return "", fmt.Errorf("no user specified for context %q", contextName)
	}
	var token string
	if user := c.userByName(ctx.User); user != nil {
		token = user.AuthToken
	}
	if token == "" {
		return "", fmt.Errorf("no auth token found for user %s in context %q", ctx.User, contextName)
	}
	return token, nil
}

// IsContextPortForward returns true if the named context uses port-forward mode
func (c *ArgoCLIConfig) IsContextPortForward(contextName string) (bool, error) {
	for _, ctx := range c.Contexts {
		if ctx.Name == contextName {
			return ctx.Server == "port-forward", nil
		}
	}
	return false, fmt.Errorf("context %q not found in ArgoCD config", contextName)
}

// IsContextCore returns true if the named context's server is running in core mode
func (c *ArgoCLIConfig) IsContextCore(contextName string) (bool, error) {
	// Find context
	var serverURL string
	found := false
	for _, ctx := range c.Contexts {
		if ctx.Name == contextName {
			serverURL = ctx.Server
			found = true
			break
		}
	}
	if !found {
		return false, fmt.Errorf("context %q not found in ArgoCD config", contextName)
	}
	if serverURL == "" {
		return false, nil
	}

	// Find server config
	for _, server := range c.Servers {
		if server.Server == serverURL {
			return server.Core, nil
		}
	}
	return false, fmt.Errorf("server configuration not found for %s", serverURL)
}

// ensureHTTPS ensures the URL has the correct protocol
func ensureHTTPS(baseURL string, plainText bool) string {
	if len(baseURL) == 0 {
		return baseURL
	}

	// If already has protocol, return as-is
	if len(baseURL) >= 7 && (baseURL[:7] == "http://" || baseURL[:8] == "https://") {
		return baseURL
	}

	// Add appropriate protocol
	if plainText {
		return "http://" + baseURL
	}
	return "https://" + baseURL
}
