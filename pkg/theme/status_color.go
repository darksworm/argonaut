package theme

import (
	"image/color"
	"strings"
)

func (p Palette) StatusColor(status string) color.Color {
	switch strings.ToLower(status) {
	case "healthy", "running", "synced", "succeeded":
		return p.Success
	case "progressing", "pending":
		return p.Progress
	case "degraded", "error", "crashloop", "outofsync", "failed", "syncfailed":
		return p.Danger
	default:
		return p.Unknown
	}
}
