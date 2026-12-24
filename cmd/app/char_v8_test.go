package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
)

var v8TreeNow = time.Date(2026, 12, 17, 3, 4, 5, 0, time.UTC)

func v8Str(s string) *string { return &s }

func v8Apps() []model.App {
	return []model.App{
		{Name: "web", AppNamespace: v8Str("team-a"), Namespace: v8Str("web-a"), Project: v8Str("alpha"), Sync: "Synced", Health: "Healthy"},
		{Name: "api", AppNamespace: v8Str("argocd"), Namespace: v8Str("api"), Project: v8Str("beta"), Sync: "OutOfSync", Health: "Degraded"},
		{Name: "web", AppNamespace: v8Str("team-b"), Namespace: v8Str("web-b"), Project: v8Str("beta"), Sync: "OutOfSync", Health: "Healthy"},
	}
}

func v8Model(cols, rows int) *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = cols
	m.state.Terminal.Rows = rows
	m.state.Mode = model.ModeNormal
	m.state.Modals = model.ModalState{}
	m.state.Diff = nil
	m.state.Server = &model.Server{BaseURL: "https://argocd.example.com"}
	m.state.APIVersion = "v2.10.3"
	m.currentContextName = "prod"
	m.now = func() time.Time { return v8TreeNow }
	m.config.Appearance.SeasonalLogo = new(bool)
	m.state.Apps = v8Apps()
	m.state.Navigation.View = model.ViewTree
	m.state.UI.TreeApp = &model.TreeAppInfo{Name: "web", AppNamespace: v8Str("team-a"), DestNamespace: v8Str("web-a"), Project: v8Str("alpha")}
	m.treeView.SetClock(func() time.Time { return v8TreeNow })
	m.treeView.SetAppMeta("web", "Healthy", "Synced")
	tree := v8Tree("web-a", 3)
	m.treeView.SetData(&tree)
	return m
}

func v8Tree(ns string, configMaps int) api.ResourceTree {
	healthy, progressing := "Healthy", "Progressing"
	nodes := []api.ResourceNode{
		{UID: ns + "-d1", Kind: "Deployment", Name: "web", Namespace: v8Str(ns), Health: &api.ResourceHealth{Status: &healthy}},
		{UID: ns + "-s1", Kind: "Service", Name: "web", Namespace: v8Str(ns), Health: &api.ResourceHealth{Status: &progressing}},
	}
	for i := 0; i < configMaps; i++ {
		nodes = append(nodes, api.ResourceNode{UID: fmt.Sprintf("%s-c%02d", ns, i), Kind: "ConfigMap",
			Name: fmt.Sprintf("cfg-%02d", i), Namespace: v8Str(ns), Health: &api.ResourceHealth{Status: &healthy}})
	}
	return api.ResourceTree{Nodes: nodes}
}

func v8Frame(raw string) string {
	var b strings.Builder
	for _, line := range strings.Split(stripANSI(raw), "\n") {
		fmt.Fprintf(&b, "|%s|\n", line)
	}
	return b.String()
}

func v8FrameRaw(raw string) string {
	return v8Frame(raw) + fmt.Sprintf("raw: %q\n", raw)
}

type v8OverlayRow struct {
	name  string
	cols  int
	setup []func(m *Model)
	want  func(m *Model) string
	desat bool
	badge bool
}

func v8Mode(mode model.Mode) func(m *Model) {
	return func(m *Model) { m.state.Mode = mode }
}

func v8TreeLoading(m *Model)        { m.treeLoading = true }
func v8ConfirmSyncLoading(m *Model) { m.state.Modals.ConfirmSyncLoading = true }
func v8ChangelogLoading(m *Model)   { m.state.Modals.ChangelogLoading = true }
func v8UpgradeLoading(m *Model)     { m.state.Modals.UpgradeLoading = true }
func v8DiffLoading(m *Model)        { m.state.Diff = &model.DiffState{Title: "Diff: web", Loading: true} }
func v8DiffIdle(m *Model) {
	m.state.Diff = &model.DiffState{Title: "Diff: web", Content: []string{"+ a"}}
}
func v8NoApps(m *Model)       { m.state.Apps = nil }
func v8AppsView(m *Model)     { m.state.Navigation.View = model.ViewApps }
func v8ContextsView(m *Model) { m.state.Navigation.View = model.ViewContexts }

func v8ConfirmSync(m *Model) {
	m.state.Mode = model.ModeConfirmSync
	m.state.Modals.ConfirmTarget = v8Str("web")
	m.state.Modals.ConfirmTargetNamespace = v8Str("team-a")
}

func v8K9sContexts(m *Model) {
	m.state.Mode = model.ModeK9sContextSelect
	m.k9sContextOptions = []string{"prod-cluster", "staging-cluster"}
}

func v8UpgradeError(m *Model) {
	m.state.Mode = model.ModeUpgradeError
	m.state.Modals.UpgradeError = v8Str("download failed")
}

func v8AppDelete(m *Model) {
	m.state.Mode = model.ModeConfirmAppDelete
	m.state.Modals.DeleteAppName = v8Str("web")
	m.state.Modals.DeleteAppNamespace = v8Str("team-a")
}

func v8ResourceDelete(m *Model) {
	m.state.Mode = model.ModeConfirmResourceDelete
	m.state.Modals.ResourceDeleteAppName = v8Str("web")
	m.state.Modals.ResourceDeleteAppNamespace = v8Str("team-a")
	m.state.Modals.ResourceDeleteTargets = []model.ResourceDeleteTarget{{AppName: "web", Kind: "ConfigMap", Namespace: "web-a", Name: "cfg-00", Version: "v1"}}
}

func v8ResourceSync(m *Model) {
	m.state.Mode = model.ModeConfirmResourceSync
	m.state.Modals.ResourceSyncAppName = v8Str("web")
	m.state.Modals.ResourceSyncTargets = []model.ResourceSyncTarget{{AppName: "web", Kind: "ConfigMap", Namespace: "web-a", Name: "cfg-00"}}
}

func v8Terminate(m *Model) {
	m.state.Mode = model.ModeConfirmTerminate
	m.state.Modals.Terminate = &model.TerminateState{Targets: []model.AppActionTarget{{AppName: "web", AppNamespace: v8Str("team-a")}}}
}

func v8TerminateLoading(m *Model) { m.state.Modals.Terminate.Loading = true }

func v8Upgrade(mode model.Mode) func(m *Model) {
	return func(m *Model) {
		m.state.Mode = mode
		m.state.UI.UpdateInfo = &model.UpdateInfo{Available: true, CurrentVersion: "2.20.0", LatestVersion: "2.21.0", InstallMethod: model.InstallMethodManual}
	}
}

func v8SyncPolicy(m *Model) {
	m.state.Mode = model.ModeConfirmSyncPolicy
	m.state.Modals.SyncPolicy = &model.SyncPolicyState{Targets: []model.AppActionTarget{{AppName: "web", AppNamespace: v8Str("team-a")}}, Enabled: true}
}

func v8SyncPolicyLoading(m *Model) { m.state.Modals.SyncPolicy.Loading = true }

func v8ResourceAction(st *model.ResourceActionState) func(m *Model) {
	return func(m *Model) {
		m.state.Mode = model.ModeResourceAction
		if st != nil {
			copied := *st
			copied.Target = model.ResourceActionTarget{AppName: "web", AppNamespace: v8Str("team-a"), Group: "argoproj.io", Version: "v1alpha1", Kind: "Rollout", Namespace: "web-a", Name: "web"}
			m.state.Modals.ResourceAction = &copied
		}
	}
}

func v8Warning(field func(m *Model) **string, text string) func(m *Model) {
	return func(m *Model) {
		m.state.Mode = model.ModeDefaultViewWarning
		*field(m) = v8Str(text)
	}
}

func v8DefaultViewField(m *Model) **string { return &m.state.Modals.DefaultViewWarning }
func v8ConfigLoadField(m *Model) **string  { return &m.state.Modals.ConfigLoadWarning }

func v8Fns(fns ...func(m *Model)) []func(m *Model) { return fns }

func v8OverlayRowsNone() []v8OverlayRow {
	return []v8OverlayRow{
		{name: "normal_tree", setup: v8Fns()},
		{name: "help", setup: v8Fns(v8Mode(model.ModeHelp))},
		{name: "search", setup: v8Fns(v8Mode(model.ModeSearch))},
		{name: "command", setup: v8Fns(v8Mode(model.ModeCommand))},
		{name: "tree_loading_in_apps_view", setup: v8Fns(v8AppsView, v8TreeLoading)},
		{name: "diff_not_loading", setup: v8Fns(v8DiffIdle)},
		{name: "loading_in_contexts_view", setup: v8Fns(v8Mode(model.ModeLoading), v8ContextsView)},
		{name: "no_apps_in_contexts_view", setup: v8Fns(v8NoApps, v8ContextsView)},
		{name: "no_apps_in_search", setup: v8Fns(v8NoApps, v8Mode(model.ModeSearch))},
		{name: "no_apps_in_help", setup: v8Fns(v8NoApps, v8Mode(model.ModeHelp))},
		{name: "upgrade_loading_flag_in_normal", setup: v8Fns(v8UpgradeLoading)},
		{name: "delete_loading_flag_in_normal", setup: v8Fns(func(m *Model) { m.state.Modals.DeleteLoading = true })},
	}
}

func v8OverlayRowsPlain() []v8OverlayRow {
	return []v8OverlayRow{
		{name: "theme", setup: v8Fns(v8Mode(model.ModeTheme)), want: (*Model).renderThemeSelectionModal},
		{name: "theme_over_tree_loading", setup: v8Fns(v8TreeLoading, v8Mode(model.ModeTheme)), want: (*Model).renderThemeSelectionModal},
		{name: "theme_over_no_apps_and_diff", setup: v8Fns(v8NoApps, v8DiffLoading, v8Mode(model.ModeTheme)), want: (*Model).renderThemeSelectionModal},
		{name: "k9s_context", setup: v8Fns(v8K9sContexts), want: (*Model).renderK9sContextSelectionModal},
		{name: "k9s_context_over_tree_loading", setup: v8Fns(v8TreeLoading, v8K9sContexts), want: (*Model).renderK9sContextSelectionModal},
		{name: "k9s_context_over_sync_loading", setup: v8Fns(v8ConfirmSyncLoading, v8K9sContexts), want: (*Model).renderK9sContextSelectionModal},
	}
}

func v8OverlayRowsFlags() []v8OverlayRow {
	return []v8OverlayRow{
		{name: "tree_loading", setup: v8Fns(v8TreeLoading), want: (*Model).renderTreeLoadingSpinner, desat: true},
		{name: "tree_loading_over_confirm_sync", setup: v8Fns(v8ConfirmSync, v8TreeLoading), want: (*Model).renderTreeLoadingSpinner, desat: true},
		{name: "tree_loading_over_initial_loading", setup: v8Fns(v8Mode(model.ModeLoading), v8TreeLoading), want: (*Model).renderTreeLoadingSpinner, desat: true},
		{name: "confirm_sync", setup: v8Fns(v8ConfirmSync), want: (*Model).renderConfirmSyncModal, desat: true},
		{name: "confirm_sync_loading", setup: v8Fns(v8ConfirmSync, v8ConfirmSyncLoading), want: (*Model).renderSyncLoadingModal, desat: true},
		{name: "sync_loading_in_normal", setup: v8Fns(v8ConfirmSyncLoading), want: (*Model).renderSyncLoadingModal, desat: true},
		{name: "sync_loading_over_app_delete", setup: v8Fns(v8AppDelete, v8ConfirmSyncLoading), want: (*Model).renderSyncLoadingModal, desat: true},
		{name: "confirm_sync_over_changelog", setup: v8Fns(v8ConfirmSync, v8ChangelogLoading), want: (*Model).renderConfirmSyncModal, desat: true},
		{name: "changelog_loading", setup: v8Fns(v8ChangelogLoading), want: (*Model).renderChangelogLoadingModal, desat: true},
		{name: "changelog_over_upgrade", setup: v8Fns(v8Upgrade(model.ModeUpgrade), v8ChangelogLoading), want: (*Model).renderChangelogLoadingModal, desat: true},
		{name: "changelog_over_no_server", setup: v8Fns(v8NoApps, v8ChangelogLoading), want: (*Model).renderChangelogLoadingModal, desat: true},
		{name: "no_server", setup: v8Fns(v8NoApps), want: (*Model).renderNoServerModal, desat: true},
		{name: "no_server_in_apps_view", setup: v8Fns(v8NoApps, v8AppsView), want: (*Model).renderNoServerModal, desat: true},
		{name: "no_server_over_diff_loading", setup: v8Fns(v8NoApps, v8DiffLoading), want: (*Model).renderNoServerModal, desat: true},
		{name: "diff_loading", setup: v8Fns(v8DiffLoading), want: (*Model).renderDiffLoadingSpinner, desat: true},
		{name: "diff_loading_in_help", setup: v8Fns(v8DiffLoading, v8Mode(model.ModeHelp)), want: (*Model).renderDiffLoadingSpinner, desat: true},
		{name: "diff_loading_in_contexts_view", setup: v8Fns(v8DiffLoading, v8ContextsView), want: (*Model).renderDiffLoadingSpinner, desat: true},
	}
}

func v8OverlayRowsModes() []v8OverlayRow {
	return []v8OverlayRow{
		{name: "upgrade", setup: v8Fns(v8Upgrade(model.ModeUpgrade)), want: (*Model).renderUpgradeConfirmModal, desat: true},
		{name: "upgrade_loading", setup: v8Fns(v8Upgrade(model.ModeUpgrade), v8UpgradeLoading), want: (*Model).renderUpgradeLoadingModal, desat: true},
		{name: "upgrade_error", setup: v8Fns(v8UpgradeError), want: (*Model).renderUpgradeErrorModal, desat: true},
		{name: "upgrade_error_while_loading", setup: v8Fns(v8UpgradeError, v8UpgradeLoading), want: (*Model).renderUpgradeErrorModal, desat: true},
		{name: "upgrade_success", setup: v8Fns(v8Upgrade(model.ModeUpgradeSuccess)), want: (*Model).renderUpgradeSuccessModal, desat: true},
		{name: "upgrade_success_while_loading", setup: v8Fns(v8Upgrade(model.ModeUpgradeSuccess), v8UpgradeLoading), want: (*Model).renderUpgradeSuccessModal, desat: true},
		{name: "no_diff", setup: v8Fns(v8Mode(model.ModeNoDiff)), want: (*Model).renderNoDiffModal, desat: true},
		{name: "no_diff_over_diff_loading", setup: v8Fns(v8Mode(model.ModeNoDiff), v8DiffLoading), want: (*Model).renderNoDiffModal, desat: true},
		{name: "k9s_error", setup: v8Fns(v8Mode(model.ModeK9sError), func(m *Model) { m.state.Modals.K9sError = v8Str("k9s not found") }), want: (*Model).renderK9sErrorModal, desat: true},
		{name: "default_view_warning", setup: v8Fns(v8Warning(v8DefaultViewField, "default_view \"nope\" is not a view")), want: (*Model).renderDefaultViewWarningModal, desat: true},
		{name: "startup_config_warning", setup: v8Fns(v8Warning(v8ConfigLoadField, "open config.toml: permission denied")), want: (*Model).renderDefaultViewWarningModal, desat: true},
		{name: "startup_warning_without_text", setup: v8Fns(v8Mode(model.ModeDefaultViewWarning)), want: (*Model).renderDefaultViewWarningModal, desat: true},
		{name: "startup_warning_over_no_server", setup: v8Fns(v8NoApps, v8Warning(v8ConfigLoadField, "bad file")), want: (*Model).renderDefaultViewWarningModal, desat: true},
	}
}

func v8OverlayRowsConfirms() []v8OverlayRow {
	return []v8OverlayRow{
		{name: "app_delete", setup: v8Fns(v8AppDelete), want: (*Model).renderAppDeleteConfirmModal, desat: true},
		{name: "app_delete_loading", setup: v8Fns(v8AppDelete, func(m *Model) { m.state.Modals.DeleteLoading = true }), want: (*Model).renderAppDeleteLoadingModal, desat: true},
		{name: "resource_delete", setup: v8Fns(v8ResourceDelete), want: (*Model).renderResourceDeleteConfirmModal, desat: true},
		{name: "resource_delete_loading", setup: v8Fns(v8ResourceDelete, func(m *Model) { m.state.Modals.ResourceDeleteLoading = true }), want: (*Model).renderResourceDeleteLoadingModal, desat: true},
		{name: "terminate", setup: v8Fns(v8Terminate), want: (*Model).renderTerminateConfirmModal, desat: true},
		{name: "terminate_loading", setup: v8Fns(v8Terminate, v8TerminateLoading), want: (*Model).renderTerminateLoadingModal, desat: true},
		{name: "terminate_without_state", setup: v8Fns(v8Mode(model.ModeConfirmTerminate)), want: (*Model).renderTerminateConfirmModal, desat: true},
		{name: "sync_policy", setup: v8Fns(v8SyncPolicy), want: (*Model).renderSyncPolicyConfirmModal, desat: true},
		{name: "sync_policy_loading", setup: v8Fns(v8SyncPolicy, v8SyncPolicyLoading), want: (*Model).renderSyncPolicyLoadingModal, desat: true},
		{name: "sync_policy_without_state", setup: v8Fns(v8Mode(model.ModeConfirmSyncPolicy)), want: (*Model).renderSyncPolicyConfirmModal, desat: true},
		{name: "resource_sync", setup: v8Fns(v8ResourceSync), want: (*Model).renderResourceSyncConfirmModal, desat: true},
		{name: "resource_sync_loading", setup: v8Fns(v8ResourceSync, func(m *Model) { m.state.Modals.ResourceSyncLoading = true }), want: (*Model).renderResourceSyncLoadingModal, desat: true},
	}
}

func v8OverlayRowsActions() []v8OverlayRow {
	return []v8OverlayRow{
		{name: "action_without_state", setup: v8Fns(v8ResourceAction(nil)), want: (*Model).renderResourceActionLoadingModal, desat: true},
		{name: "action_loading", setup: v8Fns(v8ResourceAction(&model.ResourceActionState{Loading: true, Executing: true, Actions: []string{"promote"}})), want: (*Model).renderResourceActionLoadingModal, desat: true},
		{name: "action_executing", setup: v8Fns(v8ResourceAction(&model.ResourceActionState{Executing: true, Actions: []string{"promote"}})), want: (*Model).renderResourceActionExecutingModal, desat: true},
		{name: "action_executing_without_actions", setup: v8Fns(v8ResourceAction(&model.ResourceActionState{Executing: true})), want: (*Model).renderResourceActionExecutingModal, desat: true},
		{name: "action_none_available", setup: v8Fns(v8ResourceAction(&model.ResourceActionState{})), want: (*Model).renderResourceActionInfoModal, desat: true},
		{name: "action_list", setup: v8Fns(v8ResourceAction(&model.ResourceActionState{Actions: []string{"abort", "promote", "restart"}, SelectedIdx: 1})), want: (*Model).renderResourceActionModal, desat: true},
		{name: "action_over_diff_loading", setup: v8Fns(v8DiffLoading, v8ResourceAction(&model.ResourceActionState{Actions: []string{"promote"}})), want: (*Model).renderResourceActionModal, desat: true},
	}
}

func v8OverlayRowsLoading() []v8OverlayRow {
	return []v8OverlayRow{
		{name: "initial_loading", setup: v8Fns(v8Mode(model.ModeLoading)), want: (*Model).renderInitialLoadingModal, desat: true},
		{name: "initial_loading_in_apps_view", setup: v8Fns(v8AppsView, v8Mode(model.ModeLoading)), want: (*Model).renderInitialLoadingModal, desat: true},
		{name: "initial_loading_without_apps", setup: v8Fns(v8NoApps, v8Mode(model.ModeLoading)), want: (*Model).renderInitialLoadingModal, desat: true},
		{name: "initial_loading_diff_idle", setup: v8Fns(v8DiffIdle, v8Mode(model.ModeLoading)), want: (*Model).renderInitialLoadingModal, desat: true},
		{name: "initial_loading_with_diff_badge", setup: v8Fns(v8DiffLoading, v8Mode(model.ModeLoading)), want: (*Model).renderInitialLoadingModal, desat: true, badge: true},
		{name: "initial_loading_with_diff_badge_72", cols: 72, setup: v8Fns(v8DiffLoading, v8Mode(model.ModeLoading)), want: (*Model).renderInitialLoadingModal, desat: true, badge: true},
		{name: "initial_loading_with_diff_badge_71", cols: 71, setup: v8Fns(v8DiffLoading, v8Mode(model.ModeLoading)), want: (*Model).renderInitialLoadingModal, desat: true, badge: true},
		{name: "loading_contexts_view_diff_loading", setup: v8Fns(v8DiffLoading, v8ContextsView, v8Mode(model.ModeLoading)), want: (*Model).renderDiffLoadingSpinner, desat: true},
	}
}

func v8OverlayRows() []v8OverlayRow {
	var rows []v8OverlayRow
	for _, group := range [][]v8OverlayRow{v8OverlayRowsNone(), v8OverlayRowsPlain(), v8OverlayRowsFlags(),
		v8OverlayRowsModes(), v8OverlayRowsConfirms(), v8OverlayRowsActions(), v8OverlayRowsLoading()} {
		rows = append(rows, group...)
	}
	return rows
}

func v8OverlayModel(r v8OverlayRow) *Model {
	cols := r.cols
	if cols == 0 {
		cols = 100
	}
	m := v8Model(cols, 30)
	for _, fn := range r.setup {
		fn(m)
	}
	return m
}

func TestChar_V8_ActiveOverlay(t *testing.T) {
	v5PinTheme(t)
	var b strings.Builder
	for _, r := range v8OverlayRows() {
		ov := v8OverlayModel(r).activeOverlay()
		desat := v8OverlayModel(r).willDesaturateBase()
		fmt.Fprintf(&b, "== %s\n", r.name)
		if r.want == nil {
			v8CheckNoOverlay(t, r, ov, desat)
			b.WriteString("nil\n")
			continue
		}
		v8CheckOverlay(t, r, ov, desat)
		v8WriteOverlay(&b, ov)
	}
	compareWithGolden(t, "char_v8_active_overlay", b.String())
}

func v8CheckNoOverlay(t *testing.T, r v8OverlayRow, ov *overlaySpec, desat bool) {
	t.Helper()
	if ov != nil || desat {
		t.Errorf("%s: overlay %v desaturate %v, want none", r.name, ov != nil, desat)
	}
}

func v8CheckOverlay(t *testing.T, r v8OverlayRow, ov *overlaySpec, desat bool) {
	t.Helper()
	if ov == nil {
		t.Fatalf("%s: no overlay", r.name)
	}
	if want := r.want(v8OverlayModel(r)); ov.modal != want {
		t.Errorf("%s: modal differs from its renderer\n got %q\nwant %q", r.name, ov.modal, want)
	}
	if ov.desaturate != r.desat || desat != r.desat {
		t.Errorf("%s: desaturate %v, willDesaturateBase %v, want %v", r.name, ov.desaturate, desat, r.desat)
	}
	v8CheckBadge(t, r, ov)
}

func v8CheckBadge(t *testing.T, r v8OverlayRow, ov *overlaySpec) {
	t.Helper()
	if !r.badge {
		if ov.extraLayers != nil {
			t.Errorf("%s: extra layers %d, want nil", r.name, len(ov.extraLayers))
		}
		return
	}
	m := v8OverlayModel(r)
	want := m.renderSmallBadge(true, m.state.Terminal.Cols >= 72)
	if len(ov.extraLayers) != 1 {
		t.Fatalf("%s: extra layers %d, want 1", r.name, len(ov.extraLayers))
	}
	l := ov.extraLayers[0]
	if l.GetContent() != want || l.GetX() != 1 || l.GetY() != 1 || l.GetZ() != 1 {
		t.Errorf("%s: badge layer %q at %d,%d,%d", r.name, l.GetContent(), l.GetX(), l.GetY(), l.GetZ())
	}
}

func v8WriteOverlay(b *strings.Builder, ov *overlaySpec) {
	fmt.Fprintf(b, "desaturate=%v layers=%d\n", ov.desaturate, len(ov.extraLayers))
	for _, l := range ov.extraLayers {
		fmt.Fprintf(b, "layer x=%d y=%d z=%d %q\n", l.GetX(), l.GetY(), l.GetZ(), stripANSI(l.GetContent()))
	}
	b.WriteString(v8Frame(ov.modal))
}

type v8PanelCase struct {
	name  string
	rows  int
	width int
	setup []func(m *Model)
}

func v8NoTree(m *Model) { m.treeView = nil }

func v8LongTree(m *Model) {
	tree := v8Tree("web-a", 12)
	m.treeView.SetData(&tree)
}

func v8TwoApps(m *Model) {
	tree := v8Tree("api", 2)
	m.treeView.SetAppMeta("api", "Degraded", "OutOfSync")
	m.treeView.UpsertAppTree("api", &tree)
}

func v8Select(i int) func(m *Model) {
	return func(m *Model) { m.treeView.SetSelectedIndex(i) }
}

func v8NavAt(items, height, cursor int) func(m *Model) {
	return func(m *Model) {
		m.treeNav.SetItemCount(items)
		m.treeNav.SetViewportHeight(height)
		m.treeNav.SetCursor(cursor)
	}
}

func v8PaneOpen(m *Model) {
	m.state.Events = &model.EventsState{
		Target: model.EventsTarget{AppName: "web", AppNamespace: "team-a"},
		Notice: "No events recorded for this application",
	}
}

func v8PanelCases() []v8PanelCase {
	return []v8PanelCase{
		{name: "no_tree", rows: 5, width: 100, setup: v8Fns(v8NoTree)},
		{name: "fits", rows: 10, width: 100, setup: v8Fns()},
		{name: "exact_fit", rows: 6, width: 100, setup: v8Fns(v8Select(5))},
		{name: "cursor_last_visible", rows: 5, width: 100, setup: v8Fns(v8LongTree, v8Select(4))},
		{name: "cursor_one_below", rows: 5, width: 100, setup: v8Fns(v8LongTree, v8Select(5))},
		{name: "cursor_far_below", rows: 5, width: 100, setup: v8Fns(v8LongTree, v8Select(11))},
		{name: "cursor_above_offset", rows: 5, width: 100, setup: v8Fns(v8LongTree, v8NavAt(30, 5, 12), v8Select(2))},
		{name: "cursor_at_offset", rows: 5, width: 100, setup: v8Fns(v8LongTree, v8NavAt(30, 5, 12), v8Select(8))},
		{name: "offset_past_end", rows: 5, width: 100, setup: v8Fns(v8LongTree, v8NavAt(30, 5, 29), v8Select(14))},
		{name: "two_apps_cursor_in_second", rows: 4, width: 100, setup: v8Fns(v8TwoApps, v8Select(7))},
		{name: "pane_open", rows: 6, width: 60, setup: v8Fns(v8PaneOpen)},
		{name: "zero_rows", rows: 0, width: 100, setup: v8Fns(v8LongTree, v8Select(3))},
		{name: "narrow", rows: 4, width: 4, setup: v8Fns()},
	}
}

func TestChar_V8_TreePanel(t *testing.T) {
	v5PinTheme(t)
	for _, c := range v8PanelCases() {
		t.Run(c.name, func(t *testing.T) {
			m := v8Model(100, 30)
			for _, fn := range c.setup {
				fn(m)
			}
			out := m.renderTreePanel(c.rows, c.width)
			got := fmt.Sprintf("rows=%d width=%d\n%s%s", c.rows, c.width, v8FrameRaw(out), charDumpValue("treeNav", m.treeNav))
			compareWithGolden(t, "char_v8_tree_panel_"+c.name, got)
		})
	}
}

type v8LayoutCase struct {
	name  string
	setup []func(m *Model)
}

func v8LayoutCases() []v8LayoutCase {
	return []v8LayoutCase{
		{name: "tree", setup: v8Fns(v8Select(2))},
		{name: "tree_long", setup: v8Fns(v8LongTree, v8Select(13))},
		{name: "tree_pane", setup: v8Fns(v8Select(1), v8PaneOpen)},
		{name: "tree_loading", setup: v8Fns(v8Select(2), v8TreeLoading)},
		{name: "loading_diff_badge", setup: v8Fns(v8Select(2), v8DiffLoading, v8Mode(model.ModeLoading))},
		{name: "theme", setup: v8Fns(v8Select(2), v8Mode(model.ModeTheme))},
		{name: "confirm_sync_pane", setup: v8Fns(v8Select(1), v8PaneOpen, v8ConfirmSync)},
		{name: "search", setup: v8Fns(v8Select(2), v8Mode(model.ModeSearch))},
		{name: "command", setup: v8Fns(v8Select(2), v8Mode(model.ModeCommand))},
	}
}

func v8Layout(c v8LayoutCase, cols, rows int) string {
	m := v8Model(cols, rows)
	for _, fn := range c.setup {
		fn(m)
	}
	return m.renderMainLayout()
}

func TestChar_V8_MainLayout_Frames(t *testing.T) {
	v5PinTheme(t)
	for _, c := range v8LayoutCases() {
		t.Run(c.name, func(t *testing.T) {
			got := "100x30\n" + v8FrameRaw(v8Layout(c, 100, 30)) + "40x24\n" + v8Frame(v8Layout(c, 40, 24))
			compareWithGolden(t, "char_v8_layout_"+c.name, got)
		})
	}
}

func TestChar_V8_MainLayout_WideGap(t *testing.T) {
	v5PinTheme(t)
	for _, c := range []struct {
		cols, lines int
		after       string
	}{{100, 29, "╭"}, {101, 30, ""}, {120, 30, ""}} {
		m := v8Model(c.cols, 30)
		lines := strings.Split(stripANSI(m.renderMainLayout()), "\n")
		after := strings.TrimSpace(lines[countLines(m.renderBanner())])
		if !strings.HasPrefix(after, c.after) || (c.after == "") != (after == "") || len(lines) != c.lines {
			t.Errorf("%d cols: line after banner %q, %d lines", c.cols, after, len(lines))
		}
	}
}

func TestChar_V8_MainLayout_NilTree(t *testing.T) {
	m := v8Model(100, 30)
	m.treeView = nil
	m.treeLoading = true
	out := stripANSI(m.renderMainLayout())
	if !strings.Contains(out, "(no data)") || !strings.Contains(out, "Loading resources") {
		t.Errorf("nil tree frame:\n%s", out)
	}
}

func TestChar_V8_MainLayout_TreeDesaturateMode(t *testing.T) {
	for _, c := range []struct {
		name  string
		setup []func(m *Model)
		want  string
	}{
		{name: "tree_no_overlay", setup: v8Fns(), want: "false"},
		{name: "tree_overlay", setup: v8Fns(v8TreeLoading), want: "true"},
		{name: "tree_plain_overlay", setup: v8Fns(v8Mode(model.ModeTheme)), want: "false"},
		{name: "apps_view_keeps_mode", setup: v8Fns(v8AppsView), want: "true"},
	} {
		m := v8Model(100, 30)
		m.treeView.SetDesaturateMode(true)
		for _, fn := range c.setup {
			fn(m)
		}
		m.renderMainLayout()
		if got := v8DesaturateMode(m); got != c.want {
			t.Errorf("%s: tree desaturate mode %s, want %s", c.name, got, c.want)
		}
	}
}

func v8DesaturateMode(m *Model) string {
	for _, line := range strings.Split(charDumpValue("tv", m.treeView), "\n") {
		if strings.HasPrefix(line, "tv.desaturateMode") {
			return strings.TrimSpace(line[strings.LastIndex(line, " ")+1:])
		}
	}
	return "missing"
}

func TestChar_V8_MainLayout_ModalOverBadge(t *testing.T) {
	v5PinTheme(t)
	m := v8Model(40, 7)
	v8DiffLoading(m)
	m.state.Mode = model.ModeLoading
	lines := strings.Split(stripANSI(m.renderMainLayout()), "\n")
	if len(lines) < 2 || strings.Contains(lines[1], "Argonaut") {
		t.Errorf("badge drawn over the modal:\n%s", strings.Join(lines, "\n"))
	}
}
