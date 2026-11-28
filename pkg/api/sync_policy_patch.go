// File: sync_policy_patch.go
// Description: Builds the merge patch for spec.syncPolicy.automated
// Argo CD 3.1 added automated.enabled. Older servers treat any automated
// object as enabled and drop the unknown field, so enabled:false would turn
// auto-sync on. Dependencies: none beyond the standard library

package api

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// automatedSyncPolicyPatch builds the merge patch for one sync-policy save
// 3.1 and newer can store enabled:false. Older servers treat any automated
// object as on, so a disable clears it. An unknown version refuses that write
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

// storedAutomatedPolicy is the enabled, prune, and self heal the server keeps
// after this save. A pre-3.1 disable clears the automated object, so all three are off
func storedAutomatedPolicy(serverVersion string, enabled, prune, selfHeal bool) (bool, bool, bool) {
	major, minor, ok := parseArgoVersion(serverVersion)
	if ok && !argoSupportsAutomatedEnabled(major, minor) && !enabled {
		return false, false, false
	}
	return enabled, prune, selfHeal
}

// marshalAutomatedPatch wraps the automated object in the spec.syncPolicy patch
// automated must already contain every field that should be written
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

// argoSupportsAutomatedEnabled reports whether this release understands
// spec.syncPolicy.automated.enabled. That field shipped in Argo CD 3.1
func argoSupportsAutomatedEnabled(major, minor int) bool {
	return major > 3 || (major == 3 && minor >= 1)
}

// parseArgoVersion reads the numeric major and minor from an Argo CD version
// Accepts forms such as v3.1.0, v3.1.0+git, and v3.1.0-rc1
// Returns ok false when the string has no major.minor prefix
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
