package theme

import (
	"image/color"
	"testing"
)

func TestStatusColor(t *testing.T) {
	p := p13Base()
	for status, want := range map[string]color.Color{
		"Healthy":      p.Success,
		"Running":      p.Success,
		"Synced":       p.Success,
		"Succeeded":    p.Success,
		"Progressing":  p.Progress,
		"Pending":      p.Progress,
		"Degraded":     p.Danger,
		"Error":        p.Danger,
		"CrashLoop":    p.Danger,
		"Failed":       p.Danger,
		"SyncFailed":   p.Danger,
		"OutOfSync":    p.Danger,
		"Missing":      p.Unknown,
		"Unknown":      p.Unknown,
		"Suspended":    p.Unknown,
		"Terminating":  p.Unknown,
		"Unrecognised": p.Unknown,
		"oUtOfSyNc":    p.Danger,
	} {
		if got := p.StatusColor(status); got != want {
			t.Errorf("StatusColor(%q) = %v, want %v", status, got, want)
		}
	}
}
