package main

import (
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

func TestResourceStatusBodyOutOfSyncUsesDanger(t *testing.T) {
	tandemKeepTheme(t)
	currentPalette = tandemOwnColourPalette()
	status := &model.ResourceStatusSummary{Sync: "OutOfSync"}
	lines := renderResourceStatusBody(status, nil, model.EventsResource{}, 50, time.Time{})
	want := lipgloss.NewStyle().Foreground(currentPalette.Danger).Render("OutOfSync")
	if len(lines) != 1 || !strings.Contains(lines[0], want) {
		t.Errorf("resource sync row = %q, want it to contain %q", lines, want)
	}
}
