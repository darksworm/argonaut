package main

import (
	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

// syncStatusPhase returns the last operation phase
func syncStatusPhase(app model.App) string {
	if app.SyncOp == nil {
		return ""
	}
	return app.SyncOp.Phase
}

func syncStatusIcon(phase string) string {
	switch phase {
	case "Succeeded":
		return checkIcon
	case "Failed", "Error":
		return warnIcon
	case "Running", "Terminating":
		return dotIcon
	default:
		return ""
	}
}

func syncStatusColumnText(phase string, width int) string {
	if phase == "" {
		return "-"
	}
	icon := syncStatusIcon(phase)
	if icon == "" {
		return phase
	}
	if width < len(icon)+1+len(phase) {
		if width < len(icon)+2 {
			return icon
		}
		return phase
	}
	return icon + " " + phase
}

func syncStatusColumnStyle(phase string) lipgloss.Style {
	switch phase {
	case "Succeeded":
		return lipgloss.NewStyle().Foreground(syncedColor)
	case "Failed", "Error":
		return lipgloss.NewStyle().Foreground(outOfSyncColor)
	case "Running", "Terminating":
		return lipgloss.NewStyle().Foreground(progressColor)
	default:
		return lipgloss.NewStyle().Foreground(unknownColor)
	}
}
