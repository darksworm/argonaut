package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/api"
	appcontext "github.com/darksworm/argonaut/pkg/context"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/services"
)

// handleSyncPolicy opens the sync-policy confirmation for the current app or selected apps
func (m *Model) handleSyncPolicy(which string) (tea.Model, tea.Cmd) {
	if which != "" && m.state.Navigation.View != model.ViewApps && m.state.Navigation.View != model.ViewTree {
		return m, nil
	}
	apps, ambiguous := m.appsForSyncPolicy()
	if ambiguous != "" {
		status := "Multiple apps named " + ambiguous + " — clear the selection and edit that row"
		return m, m.syncPolicyAmbiguousStatus(status)
	}
	if len(apps) == 0 {
		return m, func() tea.Msg {
			return model.StatusChangeMsg{Status: "No application selected"}
		}
	}
	next, cmd := m.openSyncPolicy(apps)
	if which == "" {
		return next, cmd
	}
	m = next.(*Model)
	st := m.state.Modals.SyncPolicy
	if st == nil {
		return m, cmd
	}
	switch which {
	case "enabled":
		st.Enabled, st.EnabledMixed = toggleSyncPolicyFlag(st.Enabled, st.EnabledMixed)
	case "prune":
		st.Prune, st.PruneMixed = toggleSyncPolicyFlag(st.Prune, st.PruneMixed)
	case "selfHeal":
		st.SelfHeal, st.SelfHealMixed = toggleSyncPolicyFlag(st.SelfHeal, st.SelfHealMixed)
	default:
		m.closeSyncPolicyModal()
		return m, nil
	}
	return m, nil
}

// handleSyncPolicyCommand opens the popup for :syncpolicy [app].
// An empty argument uses the same target as Ctrl+S. One name match opens that
// app. Several matches stay closed and ask for namespace/name or a selection.
func (m *Model) handleSyncPolicyCommand(arg string) (tea.Model, tea.Cmd) {
	if arg == "" {
		return m.handleSyncPolicy("")
	}
	matches := m.syncPolicyCommandMatches(arg)
	switch len(matches) {
	case 0:
		return m, func() tea.Msg {
			return model.StatusChangeMsg{Status: "Unknown app: " + arg}
		}
	case 1:
		return m.openSyncPolicy(matches)
	default:
		status := "Multiple apps named " + matches[0].Name + " — pass namespace/name or select one"
		return m, m.syncPolicyAmbiguousStatus(status)
	}
}

// syncPolicyAmbiguousStatus shows the refusal in the footer and records it as a status.
// Status text alone stays in the log. The footer is what the user can act on.
func (m *Model) syncPolicyAmbiguousStatus(status string) tea.Cmd {
	return tea.Batch(
		m.showFooterNotice(status),
		func() tea.Msg { return model.StatusChangeMsg{Status: status} },
	)
}

// syncPolicyCommandMatches resolves a :syncpolicy argument against m.state.Apps.
// A bare name matches every app with that name. namespace/name matches that pair.
func (m *Model) syncPolicyCommandMatches(arg string) []model.App {
	namespace, name, qualified := splitSyncPolicyTarget(arg)
	var matches []model.App
	for i := range m.state.Apps {
		app := m.state.Apps[i]
		if !strings.EqualFold(app.Name, name) {
			continue
		}
		if qualified {
			ns := ""
			if app.AppNamespace != nil {
				ns = *app.AppNamespace
			}
			if !strings.EqualFold(ns, namespace) {
				continue
			}
		}
		matches = append(matches, app)
	}
	return matches
}

// splitSyncPolicyTarget splits a :syncpolicy argument.
// namespace/name is qualified. Any other text is a bare app name.
// Returns the namespace, the app name, and whether a namespace was given.
func splitSyncPolicyTarget(arg string) (namespace, name string, qualified bool) {
	namespace, name, ok := strings.Cut(arg, "/")
	if !ok || namespace == "" || name == "" || strings.Contains(name, "/") {
		return "", arg, false
	}
	return namespace, name, true
}

// openSyncPolicy shows the three controls for the given applications.
func (m *Model) openSyncPolicy(apps []model.App) (tea.Model, tea.Cmd) {
	if len(apps) == 0 {
		return m, func() tea.Msg {
			return model.StatusChangeMsg{Status: "No application selected"}
		}
	}

	flags := syncPolicyFlagsFrom(apps)
	targets := make([]model.AppActionTarget, 0, len(apps))
	for _, app := range apps {
		targets = append(targets, model.AppActionTarget{
			AppName:      app.Name,
			AppNamespace: app.AppNamespace,
		})
	}

	m.state.Mode = model.ModeConfirmSyncPolicy
	m.state.Modals.SyncPolicy = &model.SyncPolicyState{
		Targets:       targets,
		Enabled:       flags.enabled,
		Prune:         flags.prune,
		SelfHeal:      flags.selfHeal,
		EnabledMixed:  flags.enabledMixed,
		PruneMixed:    flags.pruneMixed,
		SelfHealMixed: flags.selfHealMixed,
	}
	cblog.With("component", "sync-policy").Debug("Opening sync policy", "count", len(targets))
	return m, nil
}

// appsForSyncPolicy resolves which applications Ctrl+S refers to.
// The name result is set when a selected name matches more than one app.
func (m *Model) appsForSyncPolicy() ([]model.App, string) {
	if m.state.Navigation.View == model.ViewApps && len(m.state.Selections.SelectedApps) > 0 {
		var apps []model.App
		for i := range m.state.Apps {
			app := m.state.Apps[i]
			if model.HasInStringSet(m.state.Selections.SelectedApps, app.Name) {
				apps = append(apps, app)
			}
		}
		if name := duplicateAppName(apps); name != "" {
			return nil, name
		}
		return apps, ""
	}

	name, appNamespace := m.syncPolicyTargetIdentity()
	if name == "" {
		return nil, ""
	}
	for i := range m.state.Apps {
		app := m.state.Apps[i]
		if app.Name != name || !sameAppNamespace(app.AppNamespace, appNamespace) {
			continue
		}
		return []model.App{app}, ""
	}
	return nil, ""
}

// duplicateAppName returns a name that appears more than once.
// Selection is stored by name, so those apps cannot be told apart.
func duplicateAppName(apps []model.App) string {
	seen := make(map[string]int, len(apps))
	for _, app := range apps {
		seen[app.Name]++
		if seen[app.Name] > 1 {
			return app.Name
		}
	}
	return ""
}

// syncPolicyTargetIdentity is the app under the cursor, or the app the tree shows.
func (m *Model) syncPolicyTargetIdentity() (string, *string) {
	switch m.state.Navigation.View {
	case model.ViewApps:
		visibleItems := m.getVisibleItemsForCurrentView()
		idx := m.state.Navigation.SelectedIdx
		if idx < 0 || idx >= len(visibleItems) {
			return "", nil
		}
		app, ok := visibleItems[idx].(model.App)
		if !ok {
			return "", nil
		}
		return app.Name, app.AppNamespace
	case model.ViewTree:
		if m.state.UI.TreeApp == nil {
			return "", nil
		}
		return m.state.UI.TreeApp.Name, m.state.UI.TreeApp.AppNamespace
	default:
		return "", nil
	}
}

// syncPolicyFlags is the starting state of the three controls.
// A mixed flag means the selected apps do not share that value.
type syncPolicyFlags struct {
	enabled       bool
	prune         bool
	selfHeal      bool
	enabledMixed  bool
	pruneMixed    bool
	selfHealMixed bool
}

// syncPolicyFlagsFrom reads the three controls from every selected app.
// The stored bool is the shared value. It is unused while the matching mixed flag is set.
func syncPolicyFlagsFrom(apps []model.App) syncPolicyFlags {
	if len(apps) == 0 {
		return syncPolicyFlags{}
	}
	flags := syncPolicyFlags{
		enabled:  apps[0].AutoSyncEnabled,
		prune:    apps[0].AutoSyncPrune,
		selfHeal: apps[0].AutoSyncSelfHeal,
	}
	for _, app := range apps[1:] {
		if app.AutoSyncEnabled != flags.enabled {
			flags.enabledMixed = true
		}
		if app.AutoSyncPrune != flags.prune {
			flags.pruneMixed = true
		}
		if app.AutoSyncSelfHeal != flags.selfHeal {
			flags.selfHealMixed = true
		}
	}
	return flags
}

// toggleSyncPolicyFlag turns a mixed control on. A settled control flips.
func toggleSyncPolicyFlag(value, mixed bool) (bool, bool) {
	if mixed {
		return true, false
	}
	return !value, false
}

// handleConfirmSyncPolicyKeys drives the sync-policy popup.
// a, p and s toggle the three Argo CD controls. h and l move the buttons.
func (m *Model) handleConfirmSyncPolicyKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	st := m.state.Modals.SyncPolicy
	if st == nil {
		m.state.Mode = model.ModeNormal
		return m, nil
	}

	if st.Loading {
		switch msg.String() {
		case "q", "esc", "ctrl+c":
			m.closeSyncPolicyModal()
		}
		return m, nil
	}

	switch msg.String() {
	case "q", "esc", "ctrl+c":
		m.closeSyncPolicyModal()
		return m, nil
	case "left", "h":
		st.ConfirmSelected = 0
		return m, nil
	case "right", "l":
		st.ConfirmSelected = 1
		return m, nil
	case "a":
		st.Enabled, st.EnabledMixed = toggleSyncPolicyFlag(st.Enabled, st.EnabledMixed)
		return m, nil
	case "p":
		st.Prune, st.PruneMixed = toggleSyncPolicyFlag(st.Prune, st.PruneMixed)
		return m, nil
	case "s":
		st.SelfHeal, st.SelfHealMixed = toggleSyncPolicyFlag(st.SelfHeal, st.SelfHealMixed)
		return m, nil
	case "enter":
		if st.ConfirmSelected == 1 {
			m.closeSyncPolicyModal()
			return m, nil
		}
		return m.executeSyncPolicy()
	case "y":
		return m.executeSyncPolicy()
	}
	return m, nil
}

// executeSyncPolicy writes the three controls to every confirmed app.
func (m *Model) executeSyncPolicy() (tea.Model, tea.Cmd) {
	st := m.state.Modals.SyncPolicy
	if st == nil || st.Loading || len(st.Targets) == 0 {
		return m, nil
	}
	st.Loading = true
	st.Error = ""
	return m, m.syncPolicyCmd(m.syncPolicyWrites(st))
}

// syncPolicyWrite is one app's resolved controls at the moment of save.
// A control the user left mixed keeps that app's current value.
type syncPolicyWrite struct {
	target   model.AppActionTarget
	enabled  bool
	prune    bool
	selfHeal bool
}

// syncPolicyWrites resolves Mixed controls per app. A control the user set
// applies to every app. A control left mixed keeps each app's own value.
func (m *Model) syncPolicyWrites(st *model.SyncPolicyState) []syncPolicyWrite {
	writes := make([]syncPolicyWrite, 0, len(st.Targets))
	for _, target := range st.Targets {
		enabled, prune, selfHeal := st.Enabled, st.Prune, st.SelfHeal
		if st.EnabledMixed || st.PruneMixed || st.SelfHealMixed {
			app := m.appByActionTarget(target)
			if st.EnabledMixed {
				enabled = app != nil && app.AutoSyncEnabled
			}
			if st.PruneMixed {
				prune = app != nil && app.AutoSyncPrune
			}
			if st.SelfHealMixed {
				selfHeal = app != nil && app.AutoSyncSelfHeal
			}
		}
		writes = append(writes, syncPolicyWrite{target: target, enabled: enabled, prune: prune, selfHeal: selfHeal})
	}
	return writes
}

// appByActionTarget finds the watched app for a confirmed target.
func (m *Model) appByActionTarget(target model.AppActionTarget) *model.App {
	for i := range m.state.Apps {
		app := &m.state.Apps[i]
		if app.Name == target.AppName && sameAppNamespace(app.AppNamespace, target.AppNamespace) {
			return app
		}
	}
	return nil
}

// syncPolicyCmd patches the automated sync policy for each confirmed app.
func (m *Model) syncPolicyCmd(writes []syncPolicyWrite) tea.Cmd {
	epoch := m.switchEpoch
	targets := make([]model.AppActionTarget, len(writes))
	for i, write := range writes {
		targets[i] = write.target
	}
	if m.state.Server == nil {
		return func() tea.Msg {
			return model.SyncPolicyErrorMsg{
				Targets:     targets,
				Error:       "No server configured",
				SwitchEpoch: epoch,
			}
		}
	}

	server := m.state.Server
	serverVersion := m.state.APIVersion
	return func() tea.Msg {
		// Startup stores the server before the version request returns.
		if serverVersion == "" {
			ctx, cancel := appcontext.WithAPITimeout(context.Background())
			v, err := services.NewArgoApiService(server).GetAPIVersion(ctx, server)
			cancel()
			if err != nil {
				cblog.With("component", "sync-policy").Warn("Argo CD version lookup failed", "err", err)
			} else {
				serverVersion = v
			}
		}
		cblog.With("component", "sync-policy").Info("Updating sync policy", "count", len(writes), "version", serverVersion)
		appService := api.NewApplicationService(server)

		var failed []string
		successCount := 0
		for _, write := range writes {
			ctx, cancel := appcontext.WithAPITimeout(context.Background())
			err := appService.SetAutomatedSyncPolicy(ctx, write.target.AppName, write.target.AppNamespace, write.enabled, write.prune, write.selfHeal, serverVersion)
			cancel()
			if err != nil {
				errMsg := extractUserFriendlyError(err)
				cblog.With("component", "sync-policy").Error("Sync policy update failed", "app", write.target.AppName, "err", err, "userMsg", errMsg)
				failed = append(failed, fmt.Sprintf("%s: %s", write.target.AppName, errMsg))
				continue
			}
			successCount++
		}

		if len(failed) > 0 {
			cblog.With("component", "sync-policy").Error("Sync policy update partially failed",
				"failed", len(failed), "succeeded", successCount, "total", len(writes))
			return model.SyncPolicyErrorMsg{
				Targets:     targets,
				Error:       fmt.Sprintf("Failed to update %d/%d applications: %s", len(failed), len(writes), strings.Join(failed, "; ")),
				Version:     serverVersion,
				SwitchEpoch: epoch,
			}
		}

		applied := make([]model.SyncPolicyApplied, len(writes))
		for i, write := range writes {
			applied[i] = model.SyncPolicyApplied{
				Target:   write.target,
				Enabled:  write.enabled,
				Prune:    write.prune,
				SelfHeal: write.selfHeal,
			}
		}
		cblog.With("component", "sync-policy").Info("Sync policy update completed", "count", successCount)
		return model.SyncPolicyCompletedMsg{Targets: targets, Applied: applied, Version: serverVersion, SwitchEpoch: epoch}
	}
}

// applySyncPolicyCompleted closes the syncPolicy modal and shows the new values.
func (m *Model) applySyncPolicyCompleted(msg model.SyncPolicyCompletedMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch {
		return m, nil
	}
	if msg.Version != "" {
		m.state.APIVersion = msg.Version
	}
	m.rememberSyncPolicy(msg.Applied)
	status := syncPolicyStatus(msg.Targets)
	m.statusService.Set(status)
	st := m.state.Modals.SyncPolicy
	if st != nil && m.state.Mode == model.ModeConfirmSyncPolicy && slices.Equal(st.Targets, msg.Targets) {
		m.closeSyncPolicyModal()
	}
	return m, m.showFooterNotice(status)
}

// rememberSyncPolicy copies a successful save onto the apps list
func (m *Model) rememberSyncPolicy(applied []model.SyncPolicyApplied) {
	if len(applied) == 0 {
		return
	}
	changed := false
	for i := range m.state.Apps {
		app := &m.state.Apps[i]
		for _, item := range applied {
			if app.Name != item.Target.AppName || !sameAppNamespace(app.AppNamespace, item.Target.AppNamespace) {
				continue
			}
			app.AutoSyncEnabled = item.Enabled
			app.AutoSyncPrune = item.Prune
			app.AutoSyncSelfHeal = item.SelfHeal
			changed = true
		}
	}
	if changed {
		m.state.Index = model.BuildAppIndex(m.state.Apps)
	}
}

// applySyncPolicyError keeps the modal open when it is still the one
// that started this request, so the reason stays readable and the save can
// be retried.
func (m *Model) applySyncPolicyError(msg model.SyncPolicyErrorMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch {
		return m, nil
	}
	if msg.Version != "" {
		m.state.APIVersion = msg.Version
	}
	status := fmt.Sprintf("Sync policy failed: %s", msg.Error)
	m.statusService.Set(status)
	notice := m.showFooterNotice(status)
	st := m.state.Modals.SyncPolicy
	if st == nil || m.state.Mode != model.ModeConfirmSyncPolicy || !slices.Equal(st.Targets, msg.Targets) {
		return m, notice
	}
	st.Error = msg.Error
	st.Loading = false
	return m, notice
}

// closeSyncPolicyModal drops the modal so the next Ctrl+S starts clean.
func (m *Model) closeSyncPolicyModal() {
	m.state.Mode = model.ModeNormal
	m.state.Modals.SyncPolicy = nil
}

// syncPolicyStatus is the status-line text after a successful save.
func syncPolicyStatus(targets []model.AppActionTarget) string {
	if len(targets) == 1 {
		return "Sync policy updated for " + targets[0].AppName
	}
	return fmt.Sprintf("Sync policy updated for %d app(s)", len(targets))
}
