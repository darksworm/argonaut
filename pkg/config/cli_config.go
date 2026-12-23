package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/darksworm/argonaut/pkg/model"
	"gopkg.in/yaml.v3"
)

type ArgoContext struct {
	Name   string `yaml:"name"`
	Server string `yaml:"server"`
	User   string `yaml:"user"`
}

type ArgoServer struct {
	Server          string `yaml:"server"`
	Core            bool   `yaml:"core,omitempty"`
	GrpcWeb         bool   `yaml:"grpc-web,omitempty"`
	GrpcWebRootPath string `yaml:"grpc-web-root-path,omitempty"`
	Insecure        bool   `yaml:"insecure,omitempty"`
	PlainText       bool   `yaml:"plain-text,omitempty"`
}

type ArgoUser struct {
	Name      string `yaml:"name"`
	AuthToken string `yaml:"auth-token,omitempty"`

	RefreshToken string `yaml:"refresh-token,omitempty"`
}

type ArgoCLIConfig struct {
	Contexts       []ArgoContext `yaml:"contexts,omitempty"`
	Servers        []ArgoServer  `yaml:"servers,omitempty"`
	Users          []ArgoUser    `yaml:"users,omitempty"`
	CurrentContext string        `yaml:"current-context,omitempty"`
	PromptsEnabled bool          `yaml:"prompts-enabled,omitempty"`
}

func GetConfigPath() string {
	if configPath := os.Getenv("ARGOCD_CONFIG"); configPath != "" {
		return configPath
	}

	if configDir := os.Getenv("ARGOCD_CONFIG_DIR"); configDir != "" {
		return filepath.Join(configDir, "config")
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	legacyConfigPath := filepath.Join(homeDir, ".argocd", "config")
	if _, err := os.Stat(legacyConfigPath); err == nil {
		return legacyConfigPath
	}

	if xdgConfig := os.Getenv("XDG_CONFIG_HOME"); xdgConfig != "" {
		return filepath.Join(xdgConfig, "argocd", "config")
	}

	return filepath.Join(homeDir, ".config", "argocd", "config")
}

func ReadCLIConfig() (*ArgoCLIConfig, error) {
	return ReadCLIConfigFromPath(GetConfigPath())
}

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

func (c *ArgoCLIConfig) contextByName(name string) *ArgoContext {
	for i := range c.Contexts {
		if c.Contexts[i].Name == name {
			return &c.Contexts[i]
		}
	}
	return nil
}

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

func (c *ArgoCLIConfig) IsCurrentServerCore() (bool, error) {
	serverConfig, err := c.GetCurrentServerConfig()
	if err != nil {
		return false, err
	}
	return serverConfig.Core, nil
}

func (c *ArgoCLIConfig) IsPortForwardMode() (bool, error) {
	server, err := c.GetCurrentServer()
	if err != nil {
		return false, err
	}
	return server == "port-forward", nil
}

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

func (c *ArgoCLIConfig) userByName(name string) *ArgoUser {
	for i := range c.Users {
		if c.Users[i].Name == name {
			return &c.Users[i]
		}
	}
	return nil
}

func (c *ArgoCLIConfig) ToServerConfig() (*model.Server, error) {
	serverConfig, err := c.GetCurrentServerConfig()
	if err != nil {
		return nil, err
	}
	return serverConfig.toServer(c.TokenForContext(c.CurrentContext)), nil
}

func (s *ArgoServer) toServer(token string) *model.Server {
	return &model.Server{
		BaseURL:         ensureHTTPS(s.Server, s.PlainText),
		Token:           token,
		Insecure:        s.Insecure,
		GrpcWebRootPath: s.GrpcWebRootPath,
	}
}

func (c *ArgoCLIConfig) TokenForContext(contextName string) string {
	return c.userOfContext(contextName).AuthToken
}

func (c *ArgoCLIConfig) userOfContext(contextName string) ArgoUser {
	ctx := c.contextByName(contextName)
	if ctx == nil || ctx.User == "" {
		return ArgoUser{}
	}
	user := c.userByName(ctx.User)
	if user == nil {
		return ArgoUser{}
	}
	return *user
}

type ContextEntries struct {
	Context ArgoContext
	Server  ArgoServer
	User    ArgoUser
}

func (c *ArgoCLIConfig) EntriesForContext(contextName string) (ContextEntries, bool) {
	ctx := c.contextByName(contextName)
	if contextName == "" || ctx == nil {
		return ContextEntries{}, false
	}
	server := c.serverByURL(ctx.Server)
	if server == nil {
		return ContextEntries{}, false
	}
	return ContextEntries{Context: *ctx, Server: *server, User: c.userOfContext(contextName)}, true
}

func (c *ArgoCLIConfig) GetContextNames() []string {
	names := make([]string, 0, len(c.Contexts))
	for _, ctx := range c.Contexts {
		names = append(names, ctx.Name)
	}
	sort.Strings(names)
	return names
}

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

	return serverConfig.toServer(c.TokenForContext(contextName)), nil
}

func (c *ArgoCLIConfig) serverByURL(serverURL string) *ArgoServer {
	for i := range c.Servers {
		if c.Servers[i].Server == serverURL {
			return &c.Servers[i]
		}
	}
	return nil
}

func (c *ArgoCLIConfig) IsContextPortForward(contextName string) (bool, error) {
	for _, ctx := range c.Contexts {
		if ctx.Name == contextName {
			return ctx.Server == "port-forward", nil
		}
	}
	return false, fmt.Errorf("context %q not found in ArgoCD config", contextName)
}

func (c *ArgoCLIConfig) IsContextCore(contextName string) (bool, error) {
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

	for _, server := range c.Servers {
		if server.Server == serverURL {
			return server.Core, nil
		}
	}
	return false, fmt.Errorf("server configuration not found for %s", serverURL)
}

func ensureHTTPS(baseURL string, plainText bool) string {
	hasScheme := strings.HasPrefix(baseURL, "http://") || strings.HasPrefix(baseURL, "https://")
	if baseURL == "" || hasScheme {
		return baseURL
	}
	if plainText {
		return "http://" + baseURL
	}
	return "https://" + baseURL
}
