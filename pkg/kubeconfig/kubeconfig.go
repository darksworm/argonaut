package kubeconfig

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type Kubeconfig struct {
	CurrentContext string `yaml:"current-context"`
	Contexts       []struct {
		Name    string `yaml:"name"`
		Context struct {
			Cluster string `yaml:"cluster"`
		} `yaml:"context"`
	} `yaml:"contexts"`
	Clusters []struct {
		Name    string `yaml:"name"`
		Cluster struct {
			Server string `yaml:"server"`
		} `yaml:"cluster"`
	} `yaml:"clusters"`
}

func Load() (*Kubeconfig, error) {
	path := os.Getenv("KUBECONFIG")
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("failed to get home directory: %w", err)
		}
		path = filepath.Join(home, ".kube", "config")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read kubeconfig at %s: %w", path, err)
	}

	var kc Kubeconfig
	if err := yaml.Unmarshal(data, &kc); err != nil {
		return nil, fmt.Errorf("failed to parse kubeconfig: %w", err)
	}

	return &kc, nil
}

func normalizeServerURL(url string) string {
	return strings.TrimRight(url, "/")
}

func FindContextByServerURL(serverURL string) (string, error) {
	kc, err := Load()
	if err != nil {
		return "", err
	}

	return kc.FindContextByServerURL(serverURL)
}

func (kc *Kubeconfig) FindContextByServerURL(serverURL string) (string, error) {
	if serverURL == "https://kubernetes.default.svc" || serverURL == "https://kubernetes.default.svc/" {
		if kc.CurrentContext != "" {
			return kc.CurrentContext, nil
		}
		return "", fmt.Errorf("in-cluster detected but no current context set")
	}

	normalizedTarget := normalizeServerURL(serverURL)

	clusterServers := make(map[string]string)
	for _, cluster := range kc.Clusters {
		clusterServers[cluster.Name] = normalizeServerURL(cluster.Cluster.Server)
	}

	for _, ctx := range kc.Contexts {
		clusterServer, ok := clusterServers[ctx.Context.Cluster]
		if !ok {
			continue
		}
		if clusterServer == normalizedTarget {
			return ctx.Name, nil
		}
	}

	return "", fmt.Errorf("no context found for server URL: %s", serverURL)
}

func (kc *Kubeconfig) FindContextByName(name string) (string, bool) {
	for _, ctx := range kc.Contexts {
		if ctx.Name == name {
			return ctx.Name, true
		}
	}
	return "", false
}

func (kc *Kubeconfig) GetCurrentContext() string {
	return kc.CurrentContext
}

func (kc *Kubeconfig) ListContexts() []string {
	contexts := make([]string, 0, len(kc.Contexts))
	for _, ctx := range kc.Contexts {
		contexts = append(contexts, ctx.Name)
	}
	return contexts
}

func ListContextNames() ([]string, error) {
	kc, err := Load()
	if err != nil {
		return nil, err
	}
	return kc.ListContexts(), nil
}
