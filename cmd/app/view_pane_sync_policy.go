package main

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

// renderAppSyncPolicyLines formats AutoSync, Prune, and Self heal as pane fields.
func renderAppSyncPolicyLines(app *model.App, width int) []string {
	if app == nil {
		return nil
	}
	const labelWidth = 14
	dim := lipgloss.NewStyle().Foreground(currentPalette.Dim)
	enabledStyle := lipgloss.NewStyle().Foreground(currentPalette.Success)

	var lines []string
	field := func(name string, enabled bool) {
		value := "Off"
		style := dim
		if enabled {
			value = "Enabled"
			style = enabledStyle
		}
		for i, part := range wrapAnsiToWidth(value, max(1, width-labelWidth)) {
			if i == 0 {
				lines = append(lines, dim.Render(fmt.Sprintf("%-*s", labelWidth, name))+style.Render(part))
			} else {
				lines = append(lines, strings.Repeat(" ", labelWidth)+style.Render(part))
			}
		}
	}
	field("Auto-Sync", app.AutoSyncEnabled)
	field("Prune", app.AutoSyncPrune)
	field("Self heal", app.AutoSyncSelfHeal)
	return lines
}
