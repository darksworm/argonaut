package api

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// why: Argo CD added automated.enabled in 3.1. Older servers drop that field
// and treat any automated object as enabled, so enabled:false would turn
// auto-sync on there. A disable must clear the object on them instead.
func automatedSyncPolicyPatch(serverVersion string, enabled, prune, selfHeal bool) (string, error) {
	major, minor, ok := parseArgoVersion(serverVersion)
	if !ok {
		if !enabled {
			return "", fmt.Errorf("refusing to disable auto-sync: Argo CD version %q is unknown, and servers before 3.1 treat an automated policy object as enabled", serverVersion)
		}
		return marshalAutomatedPatch(map[string]any{
			"enabled":  true,
			"prune":    prune,
			"selfHeal": selfHeal,
		})
	}
	if argoSupportsAutomatedEnabled(major, minor) {
		return marshalAutomatedPatch(map[string]any{
			"enabled":  enabled,
			"prune":    prune,
			"selfHeal": selfHeal,
		})
	}
	if !enabled {
		return `{"spec":{"syncPolicy":{"automated":null}}}`, nil
	}
	return marshalAutomatedPatch(map[string]any{
		"prune":    prune,
		"selfHeal": selfHeal,
	})
}

func storedAutomatedPolicy(serverVersion string, enabled, prune, selfHeal bool) (bool, bool, bool) {
	major, minor, ok := parseArgoVersion(serverVersion)
	if ok && !argoSupportsAutomatedEnabled(major, minor) && !enabled {
		return false, false, false
	}
	return enabled, prune, selfHeal
}

func marshalAutomatedPatch(automated map[string]any) (string, error) {
	body, err := json.Marshal(map[string]any{
		"spec": map[string]any{
			"syncPolicy": map[string]any{
				"automated": automated,
			},
		},
	})
	if err != nil {
		return "", fmt.Errorf("encode automated sync policy patch: %w", err)
	}
	return string(body), nil
}

func argoSupportsAutomatedEnabled(major, minor int) bool {
	return major > 3 || (major == 3 && minor >= 1)
}

func parseArgoVersion(serverVersion string) (major, minor int, ok bool) {
	version := strings.TrimSpace(serverVersion)
	version, _, _ = strings.Cut(version, "+")
	version, _, _ = strings.Cut(version, "-")
	version = strings.TrimPrefix(version, "v")
	version = strings.TrimPrefix(version, "V")
	parts := strings.Split(version, ".")
	if len(parts) < 2 {
		return 0, 0, false
	}
	major, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, 0, false
	}
	minor, err = strconv.Atoi(parts[1])
	if err != nil {
		return 0, 0, false
	}
	return major, minor, true
}
