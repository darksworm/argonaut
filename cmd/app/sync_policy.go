package main

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/model"
)

// handleSyncPolicy opens the sync-policy confirmation for the current app or the selection.
// An ambiguous or missing target stays closed and shows a footer notice.
func (m *Model) handleSyncPolicy() (tea.Model, tea.Cmd) {
	apps, ambiguous := m.appsForSyncPolicy()
	if ambiguous != "" {
		status := "Multiple apps named " + ambiguous + " — clear the selection and edit that row"
		return m, m.syncPolicyNotice(status)
	}
	if len(apps) == 0 {
		return m, m.syncPolicyNotice("No application selected")
	}
	return m.openSyncPolicy(apps)
}

// handleSyncPolicyCommand opens the popup for :syncpolicy [app]
// An empty argument uses the same target as Ctrl+S. One name match opens that
// app. Several matches stay closed and ask for namespace/name or a selection
func (m *Model) handleSyncPolicyCommand(arg string) (tea.Model, tea.Cmd) {
	if arg == "" {
		return m.handleSyncPolicy()
	}
	matches := m.syncPolicyCommandMatches(arg)
	switch len(matches) {
	case 0:
		return m, m.syncPolicyNotice("Unknown app: " + arg)
	case 1:
		return m.openSyncPolicy(matches)
	default:
		status := "Multiple apps named " + matches[0].Name + " — pass namespace/name or select one"
		return m, m.syncPolicyNotice(status)
	}
}

// syncPolicyNotice shows a refusal in the footer and records it as a status
// Status text alone stays in the log. The footer is what the user can act on
func (m *Model) syncPolicyNotice(status string) tea.Cmd {
	return tea.Batch(
		m.showFooterNotice(status),
		func() tea.Msg { return model.StatusChangeMsg{Status: status} },
	)
}

// syncPolicyCommandMatches resolves a :syncpolicy argument against m.state.Apps
// A bare name matches every app with that name. namespace/name matches that pair
func (m *Model) syncPolicyCommandMatches(arg string) []model.App {
	namespace, name, qualified := splitSyncPolicyTarget(arg)
	var matches []model.App
	for i := range m.state.Apps {
		app := m.state.Apps[i]
		if !strings.EqualFold(app.Name, name) {
			continue
		}
		if qualified && !strings.EqualFold(appNamespaceOrEmpty(app.AppNamespace), namespace) {
			continue
		}
		matches = append(matches, app)
	}
	return matches
}

// splitSyncPolicyTarget splits a :syncpolicy argument
// namespace/name is qualified. Any other text is a bare app name
// Returns the namespace, the app name, and whether a namespace was given
func splitSyncPolicyTarget(arg string) (namespace, name string, qualified bool) {
	namespace, name, ok := strings.Cut(arg, "/")
	if !ok || namespace == "" || name == "" || strings.Contains(name, "/") {
		return "", arg, false
	}
	return namespace, name, true
}

// openSyncPolicy shows the three controls for the given applications
func (m *Model) openSyncPolicy(apps []model.App) (tea.Model, tea.Cmd) {
	if len(apps) == 0 {
		return m, m.syncPolicyNotice("No application selected")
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

// appsForSyncPolicy resolves which applications Ctrl+S refers to
// The name result is set when a selected name matches more than one app
func (m *Model) appsForSyncPolicy() ([]model.App, string) {
	if m.state.Navigation.View == model.ViewApps && len(m.state.Selections.SelectedApps) > 0 {
		apps := m.selectedSyncPolicyApps()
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
		if app.Name == name && sameAppNamespace(app.AppNamespace, appNamespace) {
			return []model.App{app}, ""
		}
	}
	return nil, ""
}

// selectedSyncPolicyApps returns the listed apps whose name is selected, in
// list order
func (m *Model) selectedSyncPolicyApps() []model.App {
	var apps []model.App
	for i := range m.state.Apps {
		app := m.state.Apps[i]
		if model.HasInStringSet(m.state.Selections.SelectedApps, app.Name) {
			apps = append(apps, app)
		}
	}
	return apps
}

// duplicateAppName returns a name that appears more than once
// Selection is stored by name, so those apps cannot be told apart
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

// syncPolicyTargetIdentity is the app under the cursor, or the app the tree shows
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

// syncPolicyFlags is the starting state of the three controls
// A mixed flag means the selected apps do not share that value
type syncPolicyFlags struct {
	enabled       bool
	prune         bool
	selfHeal      bool
	enabledMixed  bool
	pruneMixed    bool
	selfHealMixed bool
}

// syncPolicyFlagsFrom reads the three controls from every selected app
// The stored bool is the shared value. It is unused while the matching mixed flag is set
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

// toggleSyncPolicyFlag turns a mixed control on. A settled control flips
func toggleSyncPolicyFlag(value, mixed bool) (bool, bool) {
	if mixed {
		return true, false
	}
	return !value, false
}

// handleConfirmSyncPolicyKeys drives the sync-policy popup
func (m *Model) handleConfirmSyncPolicyKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	st := m.state.Modals.SyncPolicy
	if st == nil {
		m.state.Mode = model.ModeNormal
		return m, nil
	}

	if st.Loading {
		return m, nil
	}

	switch key := msg.String(); key {
	case "q", "esc", "ctrl+c":
		m.closeSyncPolicyModal()
	case "enter":
		if st.ConfirmSelected == 1 {
			m.closeSyncPolicyModal()
			return m, nil
		}
		return m.executeSyncPolicy()
	case "y":
		return m.executeSyncPolicy()
	default:
		editSyncPolicyControl(st, key)
	}
	return m, nil
}

// editSyncPolicyControl moves the button focus (h, l and the arrows) or
// toggles a control (a, p, s). Any other key changes nothing
func editSyncPolicyControl(st *model.SyncPolicyState, key string) {
	switch key {
	case "left", "h":
		st.ConfirmSelected = 0
	case "right", "l":
		st.ConfirmSelected = 1
	case "a":
		st.Enabled, st.EnabledMixed = toggleSyncPolicyFlag(st.Enabled, st.EnabledMixed)
	case "p":
		st.Prune, st.PruneMixed = toggleSyncPolicyFlag(st.Prune, st.PruneMixed)
	case "s":
		st.SelfHeal, st.SelfHealMixed = toggleSyncPolicyFlag(st.SelfHeal, st.SelfHealMixed)
	}
}

// executeSyncPolicy writes the three controls to every confirmed app
func (m *Model) executeSyncPolicy() (tea.Model, tea.Cmd) {
	st := m.state.Modals.SyncPolicy
	if st == nil || st.Loading || len(st.Targets) == 0 {
		return m, nil
	}
	m.syncPolicySaveSeq++
	st.SaveSeq = m.syncPolicySaveSeq
	m.recordSyncPolicyIssue(st.SaveSeq, st.Targets)
	if m.syncPolicyLocks == nil {
		m.syncPolicyLocks = newSyncPolicyTargetLocks()
	}
	st.Loading = true
	st.Error = ""
	return m, m.syncPolicyCmd(m.syncPolicyWrites(st), st.SaveSeq)
}

// syncPolicyWrite is one app's resolved controls at the moment of save
// A control the user left mixed keeps that app's current value
type syncPolicyWrite struct {
	target   model.AppActionTarget
	enabled  bool
	prune    bool
	selfHeal bool
}

// syncPolicyWrites resolves Mixed controls per app. A control the user set
// applies to every app. A control left mixed keeps each app's own value
func (m *Model) syncPolicyWrites(st *model.SyncPolicyState) []syncPolicyWrite {
	writes := make([]syncPolicyWrite, 0, len(st.Targets))
	for _, target := range st.Targets {
		write := syncPolicyWrite{target: target, enabled: st.Enabled, prune: st.Prune, selfHeal: st.SelfHeal}
		if st.EnabledMixed || st.PruneMixed || st.SelfHealMixed {
			write.keepMixedControls(st, m.appByActionTarget(target))
		}
		writes = append(writes, write)
	}
	return writes
}

// keepMixedControls sets each control the user left mixed to the app's own
// value. A target that is no longer listed (app nil) gets false
func (w *syncPolicyWrite) keepMixedControls(st *model.SyncPolicyState, app *model.App) {
	if st.EnabledMixed {
		w.enabled = app != nil && app.AutoSyncEnabled
	}
	if st.PruneMixed {
		w.prune = app != nil && app.AutoSyncPrune
	}
	if st.SelfHealMixed {
		w.selfHeal = app != nil && app.AutoSyncSelfHeal
	}
}

// appByActionTarget finds the watched app for a confirmed target
func (m *Model) appByActionTarget(target model.AppActionTarget) *model.App {
	for i := range m.state.Apps {
		app := &m.state.Apps[i]
		if app.Name == target.AppName && sameAppNamespace(app.AppNamespace, target.AppNamespace) {
			return app
		}
	}
	return nil
}
