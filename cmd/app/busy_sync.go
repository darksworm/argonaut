package main

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
)

const operationInProgressCode = "OPERATION_IN_PROGRESS"

func (c appSyncCall) refusedAsBusy() model.StructuredErrorMsg {
	app := model.AppActionTarget{AppName: c.appName, AppNamespace: c.appNamespace}
	return model.StructuredErrorMsg{Error: busyAppsError([]model.AppActionTarget{app}, 0), SwitchEpoch: c.epoch}
}

func (m *Model) onMultiSyncWithBusyApps(msg model.MultiSyncCompletedMsg) (tea.Model, tea.Cmd) {
	m.uncheckStartedKeepBusy(msg)
	return m.onStructuredError(model.StructuredErrorMsg{Error: busyAppsError(msg.BusyApps, len(msg.StartedCheckKeys)), SwitchEpoch: msg.SwitchEpoch})
}

func (m *Model) uncheckStartedKeepBusy(msg model.MultiSyncCompletedMsg) {
	checked := m.state.Selections.SelectedApps
	for checkKey := range msg.StartedCheckKeys {
		checked = model.RemoveFromStringSet(checked, checkKey)
	}
	for _, busy := range msg.BusyApps {
		app := model.App{Name: busy.AppName, AppNamespace: busy.AppNamespace}
		checked = model.AddToStringSet(checked, app.CheckKey())
	}
	m.state.Selections.SelectedApps = checked
}

func busyAppsError(busy []model.AppActionTarget, started int) *apperrors.ArgonautError {
	names := make([]string, len(busy))
	for i, app := range busy {
		names[i] = qualifiedAppName(app)
	}
	slices.Sort(names)
	return apperrors.New(apperrors.ErrorAPI, operationInProgressCode, busyAppsMessage(names)+startedSyncsMessage(started)).
		WithUserAction(busyAppsAdvice(names))
}

func busyAppsMessage(names []string) string {
	if len(names) == 1 {
		return names[0] + " already has a running operation, so its sync did not start."
	}
	return "These apps already have a running operation, so their sync did not start: " + strings.Join(names, ", ") + "."
}

func startedSyncsMessage(count int) string {
	switch count {
	case 0:
		return ""
	case 1:
		return " The sync of the other app started."
	default:
		return fmt.Sprintf(" The syncs of the other %d apps started.", count)
	}
}

func busyAppsAdvice(names []string) string {
	if len(names) == 1 {
		return "Wait until the operation ends, then sync again. Or stop it: once its resource tree shows Phase Running, run :terminate on " + names[0] + "."
	}
	return "Wait until the operations end, then sync again. Or stop them: once their resource trees show Phase Running, run :terminate on the apps that are still checked."
}
