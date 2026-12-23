package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestValidateCommand_BareEventsIsInvalid(t *testing.T) {
	m := buildSyncTestModel(100, 30)

	if m.validateCommand("events") {
		t.Error("bare :events should be invalid, it needs on|off")
	}
	if !m.validateCommand("events on") {
		t.Error(":events on should be valid")
	}
	if !m.validateCommand("events off always") {
		t.Error(":events off always should be valid")
	}
}

func TestValidateCommand_EventsRejectsUnknownFlags(t *testing.T) {
	m := buildSyncTestModel(100, 30)

	invalid := []string{"events foo", "events on alwayss", "events on always extra"}
	for _, cmd := range invalid {
		if m.validateCommand(cmd) {
			t.Errorf(":%s should be invalid", cmd)
		}
	}
	if !m.validateCommand("events ON") {
		t.Error(":events ON should be valid, flags are case-insensitive")
	}
}

func TestValidateCommand_SingularEventIsUnknown(t *testing.T) {
	m := buildSyncTestModel(100, 30)

	if m.validateCommand("event on") {
		t.Error(":event should not be accepted, only :events")
	}
}

func TestCommandBar_EventsHintsBothFlagOptions(t *testing.T) {
	tests := []struct {
		typed    string
		wantHint string
	}{
		{"ev", "ents on|off"},
		{"events", " on|off"},
		{"events ", "on|off"},
	}

	for _, tc := range tests {
		m := buildSyncTestModel(100, 30)
		m.inputComponents.SetCommandValue(tc.typed)

		rendered := m.renderCommandInputWithAutocomplete(80)

		if !strings.Contains(rendered, tc.wantHint) {
			t.Errorf("typed %q: expected hint %q, got %q", tc.typed, tc.wantHint, rendered)
		}
	}
}

// Enter accepts the autocomplete suggestion only to finish what was typed.
// A plain ":events off" must stay session-only, not run as ":events off always".
func TestEventsCommand_Off_DoesNotWriteConfig(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("ARGONAUT_CONFIG", cfgPath)
	m := openEventsPane(t, buildEventsPaneTestModel())

	m = runCommand(t, m, "events off")

	if m.state.Events != nil {
		t.Error("expected :events off to close the pane")
	}
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Errorf("expected no config file after :events off, Enter must not add the suggested always, stat err = %v", err)
	}
}

// A partly typed flag still completes on Enter, without adding "always".
func TestEventsCommand_PartialFlag_CompletesWithoutPersisting(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("ARGONAUT_CONFIG", cfgPath)
	m := openEventsPane(t, buildEventsPaneTestModel())

	m = runCommand(t, m, "events of")

	if m.state.Events != nil {
		t.Error("expected :events of to complete to :events off and close the pane")
	}
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Errorf("expected no config file after :events of, stat err = %v", err)
	}
}

// ":sort name" is invalid without a direction, so Enter still completes it
// to the suggested ":sort name asc".
func TestSortCommand_FieldOnly_CompletesDirection(t *testing.T) {
	t.Setenv("ARGONAUT_CONFIG", filepath.Join(t.TempDir(), "config.toml"))
	m := buildSyncTestModel(100, 30)
	m.state.UI.Sort = model.SortConfig{Field: model.SortFieldHealth, Direction: model.SortDesc}

	m = runCommand(t, m, "sort name")

	if m.state.UI.Sort.Field != model.SortFieldName || m.state.UI.Sort.Direction != model.SortAsc {
		t.Errorf("sort = %+v, want name asc, :sort name is invalid without a direction", m.state.UI.Sort)
	}
}
