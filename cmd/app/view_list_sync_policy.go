package main

import "charm.land/lipgloss/v2"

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

func syncPolicyColumnStyle(enabled bool) lipgloss.Style {
	if enabled {
		return lipgloss.NewStyle().Foreground(syncedColor)
	}
	return lipgloss.NewStyle().Foreground(unknownColor)
}
