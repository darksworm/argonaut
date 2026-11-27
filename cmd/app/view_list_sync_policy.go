// File: view_list_sync_policy.go
// Description: Formats the SyncPolicy column in the applications list.
// The column shows whether automated sync is enabled for that app.
// Dependencies: charm.land/lipgloss/v2.

package main

import "charm.land/lipgloss/v2"

// syncPolicyColumnText is the cell label for the sync policy.
// A wide column shows Enabled or Off. A narrow column keeps the icon only.
func syncPolicyColumnText(enabled bool, wide bool) string {
	if !wide {
		if enabled {
			return checkIcon
		}
		return "-"
	}
	if enabled {
		return checkIcon + " Enabled"
	}
	return "Off"
}

// syncPolicyColumnStyle colors an inactive row's sync-policy cell.
// Enabled uses the same green as Synced and Healthy. Off stays dim.
func syncPolicyColumnStyle(enabled bool) lipgloss.Style {
	if enabled {
		return lipgloss.NewStyle().Foreground(syncedColor)
	}
	return lipgloss.NewStyle().Foreground(unknownColor)
}
