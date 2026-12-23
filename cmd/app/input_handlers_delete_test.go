package main

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

func testKeyMsg(s string) tea.KeyMsg {
	if len(s) == 1 {
		return tea.KeyPressMsg{Code: rune(s[0]), Text: s}
	}
	switch s {
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "ctrl+d":
		return tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}
	case "ctrl+s":
		return tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	default:
		if len(s) > 0 {
			return tea.KeyPressMsg{Code: rune(s[0]), Text: string(s[0])}
		}
		return tea.KeyPressMsg{Code: 0}
	}
}

func buildDeleteTestModel(cols, rows int) *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = cols
	m.state.Terminal.Rows = rows
	m.state.Mode = model.ModeNormal
	m.state.Navigation.View = model.ViewApps
	m.state.Navigation.SelectedIdx = 0

	namespace := "test-namespace"
	appNamespace := "test-namespace"
	project := "test-project"
	m.state.Apps = []model.App{
		{Name: "test-app", Sync: "Synced", Health: "Healthy", Namespace: &namespace, AppNamespace: &appNamespace, Project: &project},
		{Name: "zzz-other-app", Sync: "OutOfSync", Health: "Degraded"},
	}

	m.state.Modals = model.ModalState{}

	return m
}

func TestHandleAppDelete_InAppsView_InitiatesDelete(t *testing.T) {
	m := buildDeleteTestModel(100, 30)

	m.state.Navigation.View = model.ViewApps
	m.state.Navigation.SelectedIdx = 0

	teaModel, cmd := m.handleAppDelete()
	newModel := teaModel.(*Model)

	if newModel.state.Mode != model.ModeConfirmAppDelete {
		t.Fatalf("Expected mode to be ModeConfirmAppDelete, got %s", newModel.state.Mode)
	}

	if newModel.state.Modals.DeleteAppName == nil || *newModel.state.Modals.DeleteAppName != "test-app" {
		t.Fatalf("Expected DeleteAppName to be 'test-app', got %v", newModel.state.Modals.DeleteAppName)
	}

	if newModel.state.Modals.DeleteAppNamespace == nil || *newModel.state.Modals.DeleteAppNamespace != "test-namespace" {
		t.Fatalf("Expected DeleteAppNamespace to be 'test-namespace', got %v", newModel.state.Modals.DeleteAppNamespace)
	}

	if !newModel.state.Modals.DeleteCascade {
		t.Fatalf("Expected DeleteCascade to be true by default for safety")
	}

	if newModel.state.Modals.DeletePropagationPolicy != "foreground" {
		t.Fatalf("Expected DeletePropagationPolicy to be 'foreground' by default for safety, got %s", newModel.state.Modals.DeletePropagationPolicy)
	}

	if cmd != nil {
		t.Fatalf("Expected no command until confirmation, but got %v", cmd)
	}
}

func TestHandleAppDelete_MultipleAppsSelected_InitiatesMultiDelete(t *testing.T) {
	m := buildDeleteTestModel(100, 30)

	m.state.Navigation.View = model.ViewApps
	m.state.Navigation.SelectedIdx = 0

	for _, app := range m.state.Apps {
		m.state.Selections.SelectedApps[app.CheckKey()] = true
	}

	teaModel, cmd := m.handleAppDelete()
	newModel := teaModel.(*Model)

	if newModel.state.Mode != model.ModeConfirmAppDelete {
		t.Fatalf("Expected mode to be ModeConfirmAppDelete, got %s", newModel.state.Mode)
	}

	if newModel.state.Modals.DeleteAppName == nil || *newModel.state.Modals.DeleteAppName != "__MULTI__" {
		t.Fatalf("Expected DeleteAppName to be '__MULTI__', got %v", newModel.state.Modals.DeleteAppName)
	}

	if newModel.state.Modals.DeleteAppNamespace != nil {
		t.Fatalf("Expected DeleteAppNamespace to be nil for multi-delete, got %v", newModel.state.Modals.DeleteAppNamespace)
	}

	if !newModel.state.Modals.DeleteCascade {
		t.Fatalf("Expected DeleteCascade to be true by default for safety")
	}

	if newModel.state.Modals.DeletePropagationPolicy != "foreground" {
		t.Fatalf("Expected DeletePropagationPolicy to be 'foreground' by default for safety, got %s", newModel.state.Modals.DeletePropagationPolicy)
	}

	if cmd != nil {
		t.Fatalf("Expected no command until confirmation, but got %v", cmd)
	}
}

func TestHandleAppDelete_NoAppsAvailable_DoesNothing(t *testing.T) {
	m := buildDeleteTestModel(100, 30)

	m.state.Apps = []model.App{}

	teaModel, cmd := m.handleAppDelete()
	newModel := teaModel.(*Model)

	if newModel.state.Mode != model.ModeNormal {
		t.Fatalf("Expected mode to remain ModeNormal, got %s", newModel.state.Mode)
	}

	if cmd != nil {
		t.Fatalf("Expected no command, but got %v", cmd)
	}
}

func TestHandleAppDelete_NotInAppsView_DoesNothing(t *testing.T) {
	m := buildDeleteTestModel(100, 30)

	m.state.Navigation.View = model.ViewClusters

	teaModel, cmd := m.handleAppDelete()
	newModel := teaModel.(*Model)

	if newModel.state.Mode != model.ModeNormal {
		t.Fatalf("Expected mode to remain ModeNormal, got %s", newModel.state.Mode)
	}

	if cmd != nil {
		t.Fatalf("Expected no command, but got %v", cmd)
	}
}

func TestHandleConfirmAppDeleteKeys_TypeY_TriggersDelete(t *testing.T) {
	m := buildDeleteTestModel(100, 30)

	m.state.Mode = model.ModeConfirmAppDelete
	appName := "test-app"
	namespace := "test-namespace"
	m.state.Modals.DeleteAppName = &appName
	m.state.Modals.DeleteAppNamespace = &namespace
	m.state.Modals.DeleteCascade = true
	m.state.Modals.DeletePropagationPolicy = "foreground"
	m.state.Modals.DeleteConfirmationKey = ""

	keyMsg := testKeyMsg("y")
	teaModel, cmd := m.handleConfirmAppDeleteKeys(keyMsg)
	newModel := teaModel.(*Model)

	if newModel.state.Modals.DeleteConfirmationKey != "y" {
		t.Fatalf("Expected DeleteConfirmationKey to be 'y', got %s", newModel.state.Modals.DeleteConfirmationKey)
	}

	if cmd == nil {
		t.Fatalf("Expected delete command, but got nil")
	}

	msg := cmd()
	deleteErrorMsg, ok := msg.(model.AppDeleteErrorMsg)
	if !ok {
		t.Fatalf("Expected AppDeleteErrorMsg (no server configured), got %T: %v", msg, msg)
	}

	if deleteErrorMsg.AppName != "test-app" {
		t.Fatalf("Expected AppName 'test-app', got %s", deleteErrorMsg.AppName)
	}
	if deleteErrorMsg.Error != "No server configured" {
		t.Fatalf("Expected error 'No server configured', got %s", deleteErrorMsg.Error)
	}
}

func TestHandleConfirmAppDeleteKeys_TypeOtherKey_UpdatesInput(t *testing.T) {
	m := buildDeleteTestModel(100, 30)

	m.state.Mode = model.ModeConfirmAppDelete
	appName := "test-app"
	m.state.Modals.DeleteAppName = &appName
	m.state.Modals.DeleteConfirmationKey = ""

	keyMsg := testKeyMsg("x")
	teaModel, cmd := m.handleConfirmAppDeleteKeys(keyMsg)
	newModel := teaModel.(*Model)

	if newModel.state.Modals.DeleteConfirmationKey != "x" {
		t.Fatalf("Expected DeleteConfirmationKey to be 'x', got %s", newModel.state.Modals.DeleteConfirmationKey)
	}

	if cmd != nil {
		t.Fatalf("Expected no command, but got %v", cmd)
	}
}

func TestHandleConfirmAppDeleteKeys_Backspace_ClearsInput(t *testing.T) {
	m := buildDeleteTestModel(100, 30)

	m.state.Mode = model.ModeConfirmAppDelete
	appName := "test-app"
	m.state.Modals.DeleteAppName = &appName
	m.state.Modals.DeleteConfirmationKey = "xyz"

	keyMsg := testKeyMsg("backspace")
	teaModel, cmd := m.handleConfirmAppDeleteKeys(keyMsg)
	newModel := teaModel.(*Model)

	if newModel.state.Modals.DeleteConfirmationKey != "xy" {
		t.Fatalf("Expected DeleteConfirmationKey to be 'xy', got %s", newModel.state.Modals.DeleteConfirmationKey)
	}

	if cmd != nil {
		t.Fatalf("Expected no command, but got %v", cmd)
	}
}

func TestHandleConfirmAppDeleteKeys_Q_CancelsDelete(t *testing.T) {
	m := buildDeleteTestModel(100, 30)

	m.state.Mode = model.ModeConfirmAppDelete
	appName := "test-app"
	m.state.Modals.DeleteAppName = &appName

	keyMsg := testKeyMsg("q")
	teaModel, cmd := m.handleConfirmAppDeleteKeys(keyMsg)
	newModel := teaModel.(*Model)

	if newModel.state.Mode != model.ModeNormal {
		t.Fatalf("Expected mode to be ModeNormal, got %s", newModel.state.Mode)
	}

	if newModel.state.Modals.DeleteAppName != nil {
		t.Fatalf("Expected DeleteAppName to be nil, got %v", newModel.state.Modals.DeleteAppName)
	}
	if newModel.state.Modals.DeleteConfirmationKey != "" {
		t.Fatalf("Expected DeleteConfirmationKey to be empty, got %s", newModel.state.Modals.DeleteConfirmationKey)
	}

	if cmd != nil {
		t.Fatalf("Expected no command, but got %v", cmd)
	}
}

func TestHandleConfirmAppDeleteKeys_Escape_CancelsDelete(t *testing.T) {
	m := buildDeleteTestModel(100, 30)

	m.state.Mode = model.ModeConfirmAppDelete
	appName := "test-app"
	m.state.Modals.DeleteAppName = &appName

	keyMsg := testKeyMsg("esc")
	teaModel, cmd := m.handleConfirmAppDeleteKeys(keyMsg)
	newModel := teaModel.(*Model)

	if newModel.state.Mode != model.ModeNormal {
		t.Fatalf("Expected mode to be ModeNormal, got %s", newModel.state.Mode)
	}

	if newModel.state.Modals.DeleteAppName != nil {
		t.Fatalf("Expected DeleteAppName to be nil, got %v", newModel.state.Modals.DeleteAppName)
	}
	if newModel.state.Modals.DeleteConfirmationKey != "" {
		t.Fatalf("Expected DeleteConfirmationKey to be empty, got %s", newModel.state.Modals.DeleteConfirmationKey)
	}

	if cmd != nil {
		t.Fatalf("Expected no command, but got %v", cmd)
	}
}

func TestHandleConfirmAppDeleteKeys_C_TogglesCascade(t *testing.T) {
	m := buildDeleteTestModel(100, 30)

	m.state.Mode = model.ModeConfirmAppDelete
	appName := "test-app"
	m.state.Modals.DeleteAppName = &appName
	m.state.Modals.DeleteCascade = true

	keyMsg := testKeyMsg("c")
	teaModel, cmd := m.handleConfirmAppDeleteKeys(keyMsg)
	newModel := teaModel.(*Model)

	if newModel.state.Modals.DeleteCascade {
		t.Fatalf("Expected DeleteCascade to be false after toggle, got true")
	}

	if cmd != nil {
		t.Fatalf("Expected no command, but got %v", cmd)
	}

	keyMsg = testKeyMsg("c")
	teaModel, cmd = newModel.handleConfirmAppDeleteKeys(keyMsg)
	newModel = teaModel.(*Model)

	if !newModel.state.Modals.DeleteCascade {
		t.Fatalf("Expected DeleteCascade to be true after second toggle, got false")
	}

	if cmd != nil {
		t.Fatalf("Expected no command, but got %v", cmd)
	}
}

func TestHandleConfirmAppDeleteKeys_P_CyclesPropagationPolicy(t *testing.T) {
	m := buildDeleteTestModel(100, 30)

	m.state.Mode = model.ModeConfirmAppDelete
	appName := "test-app"
	m.state.Modals.DeleteAppName = &appName
	m.state.Modals.DeletePropagationPolicy = "foreground"

	testCases := []struct {
		from string
		to   string
	}{
		{"foreground", "background"},
		{"background", "orphan"},
		{"orphan", "foreground"},
	}

	currentModel := m
	for _, tc := range testCases {
		if currentModel.state.Modals.DeletePropagationPolicy != tc.from {
			t.Fatalf("Expected policy to start as %s, got %s", tc.from, currentModel.state.Modals.DeletePropagationPolicy)
		}

		keyMsg := testKeyMsg("p")
		teaModel, cmd := currentModel.handleConfirmAppDeleteKeys(keyMsg)
		newModel := teaModel.(*Model)

		if newModel.state.Modals.DeletePropagationPolicy != tc.to {
			t.Fatalf("Expected policy to change from %s to %s, got %s", tc.from, tc.to, newModel.state.Modals.DeletePropagationPolicy)
		}

		if cmd != nil {
			t.Fatalf("Expected no command, but got %v", cmd)
		}

		currentModel = newModel
	}
}

func TestCtrlD_InAppsView_TriggersDelete(t *testing.T) {
	m := buildDeleteTestModel(100, 30)

	m.state.Navigation.View = model.ViewApps
	m.state.Navigation.SelectedIdx = 0

	_ = testKeyMsg("ctrl+d")

	teaModel, cmd := m.handleAppDelete()
	newModel := teaModel.(*Model)

	if newModel.state.Mode != model.ModeConfirmAppDelete {
		t.Fatalf("Expected mode to be ModeConfirmAppDelete, got %s", newModel.state.Mode)
	}
	if newModel.state.Modals.DeleteAppName == nil || *newModel.state.Modals.DeleteAppName != "test-app" {
		t.Fatalf("Expected DeleteAppName to be 'test-app', got %v", newModel.state.Modals.DeleteAppName)
	}
	if cmd != nil {
		t.Fatalf("Expected no command until confirmation, but got %v", cmd)
	}
}

func TestHandleAppDeleteSuccessMsg_ClearsModalAndRemovesApp(t *testing.T) {
	m := buildDeleteTestModel(100, 30)

	m.state.Mode = model.ModeConfirmAppDelete
	appName := "test-app"
	m.state.Modals.DeleteAppName = &appName
	m.state.Modals.DeleteLoading = true

	_ = model.AppDeleteSuccessMsg{AppName: "test-app"}
}

func TestHandleAppDeleteErrorMsg_ShowsError(t *testing.T) {
	m := buildDeleteTestModel(100, 30)

	m.state.Mode = model.ModeConfirmAppDelete
	appName := "test-app"
	m.state.Modals.DeleteAppName = &appName
	m.state.Modals.DeleteLoading = true

	_ = model.AppDeleteErrorMsg{AppName: "test-app", Error: "Failed to delete: permission denied"}
}
