package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/services"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

// ADR-0004 rule 4: the apps watch must match apps by (Name, AppNamespace).
// Every test here seeds two apps named "payments" in team-a and team-b.

const watchSameName = "payments"

func watchNs(s string) *string { return &s }

func watchSameNameApps() []model.App {
	started := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	return []model.App{
		{Name: watchSameName, AppNamespace: watchNs("team-a"), Sync: "Synced", Health: "Healthy",
			SyncOp: &model.SyncOpSummary{Phase: "Succeeded", StartedAt: started, FinishedAt: started}},
		{Name: watchSameName, AppNamespace: watchNs("team-b"), Sync: "Synced", Health: "Healthy",
			SyncOp: &model.SyncOpSummary{Phase: "Succeeded", StartedAt: started, FinishedAt: started}},
	}
}

func watchFailedUpdate(ns string) model.App {
	started := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)
	return model.App{Name: watchSameName, AppNamespace: watchNs(ns), Sync: "OutOfSync", Health: "Degraded",
		SyncOp: &model.SyncOpSummary{Phase: "Failed", StartedAt: started, FinishedAt: started}}
}

// indexModes covers both lookup paths in the watch handler: the NameToIndex
// hit and the linear-scan fallback used when the index is missing or stale.
var watchIndexModes = []struct {
	name     string
	useIndex bool
}{
	{"with index", true},
	{"without index", false},
}

func buildWatchSameNameModel(useIndex bool) *Model {
	m := buildSyncTestModel(120, 40)
	m.state.Apps = watchSameNameApps()
	if useIndex {
		m.state.Index = model.BuildAppIndex(m.state.Apps)
	} else {
		m.state.Index = nil
	}
	return m
}

func applyWatchOps(t *testing.T, m *Model, ops ...model.AppBatchOperation) *Model {
	t.Helper()
	teaModel, _ := m.Update(model.AppsBatchUpdateMsg{Operations: ops, SwitchEpoch: m.switchEpoch, Generation: m.watchGeneration + 1})
	return teaModel.(*Model)
}

func watchUpdateOp(app model.App) model.AppBatchOperation {
	return model.AppBatchOperation{Type: model.AppBatchOperationUpdate, Update: &model.AppUpdatedMsg{App: app}}
}

func appInNamespace(t *testing.T, apps []model.App, ns string) model.App {
	t.Helper()
	var found []model.App
	for _, a := range apps {
		if a.Name == watchSameName && a.AppNamespace != nil && *a.AppNamespace == ns {
			found = append(found, a)
		}
	}
	if len(found) != 1 {
		t.Fatalf("expected exactly 1 %q app in namespace %q, got %d: %+v", watchSameName, ns, len(found), apps)
	}
	return found[0]
}

func TestWatchUpdate_SameName_ChangesOnlyItsNamespace(t *testing.T) {
	for _, mode := range watchIndexModes {
		for _, target := range []string{"team-a", "team-b"} {
			other := map[string]string{"team-a": "team-b", "team-b": "team-a"}[target]
			t.Run(mode.name+"/"+target, func(t *testing.T) {
				m := buildWatchSameNameModel(mode.useIndex)
				before := appInNamespace(t, m.state.Apps, other)
				upd := watchFailedUpdate(target)

				m = applyWatchOps(t, m, watchUpdateOp(upd))

				if len(m.state.Apps) != 2 {
					t.Fatalf("expected 2 apps after the update, got %d", len(m.state.Apps))
				}
				got := appInNamespace(t, m.state.Apps, target)
				if got.Sync != "OutOfSync" || got.Health != "Degraded" || got.SyncOp == nil || got.SyncOp.Phase != "Failed" {
					t.Errorf("%s row did not get its update: sync=%q health=%q syncOp=%+v", target, got.Sync, got.Health, got.SyncOp)
				}
				if after := appInNamespace(t, m.state.Apps, other); !reflect.DeepEqual(after, before) {
					t.Errorf("%s row changed by a %s watch update:\nbefore %+v\nafter  %+v", other, target, before, after)
				}
			})
		}
	}
}

func TestWatchUpdate_SameNameFromNewNamespace_IsAppended(t *testing.T) {
	for _, mode := range watchIndexModes {
		t.Run(mode.name, func(t *testing.T) {
			m := buildWatchSameNameModel(mode.useIndex)
			before := append([]model.App(nil), m.state.Apps...)

			m = applyWatchOps(t, m, watchUpdateOp(watchFailedUpdate("team-c")))

			if len(m.state.Apps) != 3 {
				t.Fatalf("expected the team-c app to be appended (3 apps), got %d: %+v", len(m.state.Apps), m.state.Apps)
			}
			if !reflect.DeepEqual(m.state.Apps[:2], before) {
				t.Errorf("existing same-name rows changed by a new-namespace app:\nbefore %+v\nafter  %+v", before, m.state.Apps[:2])
			}
			if got := appInNamespace(t, m.state.Apps, "team-c"); got.Sync != "OutOfSync" {
				t.Errorf("team-c app not stored as sent: %+v", got)
			}
		})
	}
}

// --- tree view: the watch must only write into the tree of the app it shows ---

const watchTreeJSON = `{"nodes":[{"kind":"Deployment","name":"payments-api","namespace":"payments","version":"v1","group":"apps","uid":"dep-1","status":"Synced","health":{"status":"Healthy"}}]}`

func watchTeamBResources(t *testing.T) []byte {
	t.Helper()
	data, err := json.Marshal([]api.ResourceStatus{
		{Group: "apps", Kind: "Deployment", Namespace: "payments", Name: "payments-api", Status: "OutOfSync"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// buildWatchTreeModel opens the tree of one "payments" app the way the app
// does: a fresh TreeView filled by ResourceTreeLoadedMsg. singleApp false
// builds a multi-app tree, which has no UI.TreeApp.
func buildWatchTreeModel(t *testing.T, loadNs string, singleApp bool) *Model {
	t.Helper()
	m := buildWatchSameNameModel(true)
	m.state.Navigation.View = model.ViewTree
	m.treeView = treeview.NewTreeView(100, 30)
	m.clearTreeApp()
	if singleApp {
		m.setTreeApp(appInNamespace(t, m.state.Apps, loadNs))
	}
	teaModel, _ := m.Update(model.ResourceTreeLoadedMsg{
		AppName:      watchSameName,
		AppNamespace: loadNs,
		Health:       "Healthy",
		Sync:         "Synced",
		TreeJSON:     []byte(watchTreeJSON),
		SwitchEpoch:  m.switchEpoch,
	})
	return teaModel.(*Model)
}

func TestWatchUpdate_OtherNamespace_DoesNotTouchTree(t *testing.T) {
	for _, tc := range []struct {
		name      string
		singleApp bool
	}{
		{"single-app tree", true},
		{"multi-app tree", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := buildWatchTreeModel(t, "team-a", tc.singleApp)
			if r := stripANSI(m.treeView.Render()); !strings.Contains(r, "· ✔ synced") {
				t.Fatalf("setup: team-a tree should show its Succeeded operation:\n%s", r)
			}

			upd := watchFailedUpdate("team-b")
			m = applyWatchOps(t, m, model.AppBatchOperation{
				Type:   model.AppBatchOperationUpdate,
				Update: &model.AppUpdatedMsg{App: upd, ResourcesJSON: watchTeamBResources(t)},
			})

			r := stripANSI(m.treeView.Render())
			if strings.Contains(r, "sync failed") {
				t.Errorf("team-a tree shows team-b's failed sync:\n%s", r)
			}
			if strings.Contains(r, "OutOfSync") {
				t.Errorf("team-a tree took team-b's resource statuses:\n%s", r)
			}
		})
	}
}

func TestWatchUpdate_TreeApp_StillUpdatesTree(t *testing.T) {
	for _, tc := range []struct {
		name      string
		singleApp bool
	}{
		{"single-app tree", true},
		{"multi-app tree", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := buildWatchTreeModel(t, "team-a", tc.singleApp)

			upd := watchFailedUpdate("team-a")
			m = applyWatchOps(t, m, model.AppBatchOperation{
				Type:   model.AppBatchOperationUpdate,
				Update: &model.AppUpdatedMsg{App: upd, ResourcesJSON: watchTeamBResources(t)},
			})

			r := stripANSI(m.treeView.Render())
			if !strings.Contains(r, "· ✖ sync failed") {
				t.Errorf("team-a tree did not show its own failed sync:\n%s", r)
			}
			if !strings.Contains(r, "OutOfSync") {
				t.Errorf("team-a tree did not take its own resource statuses:\n%s", r)
			}
		})
	}
}

// A multi-app tree has no UI.TreeApp, so the loaded message's namespace is
// the only thing that says which same-name app the tree shows.
func TestResourceTreeLoaded_MultiAppTree_UsesLoadedNamespaceForSyncSummary(t *testing.T) {
	m := buildWatchSameNameModel(true)
	appInNamespaceIdx := func(ns string) int {
		for i := range m.state.Apps {
			if *m.state.Apps[i].AppNamespace == ns {
				return i
			}
		}
		t.Fatalf("no app in %s", ns)
		return -1
	}
	m.state.Apps[appInNamespaceIdx("team-b")].SyncOp.Phase = "Failed"
	m.state.Index = model.BuildAppIndex(m.state.Apps)

	m.state.Navigation.View = model.ViewTree
	m.treeView = treeview.NewTreeView(100, 30)
	m.clearTreeApp()
	teaModel, _ := m.Update(model.ResourceTreeLoadedMsg{
		AppName:      watchSameName,
		AppNamespace: "team-b",
		TreeJSON:     []byte(watchTreeJSON),
		SwitchEpoch:  m.switchEpoch,
	})
	m = teaModel.(*Model)

	if r := stripANSI(m.treeView.Render()); !strings.Contains(r, "· ✖ sync failed") {
		t.Errorf("team-b tree should show team-b's failed sync, not team-a's:\n%s", r)
	}
}

// A tree stream can install a multi-app root before the REST load of that
// app finishes. The root must still take its own app's watch updates.
func TestWatchUpdate_MultiAppRootFromStream_UpdatesTree(t *testing.T) {
	m := buildWatchSameNameModel(true)
	m.state.Navigation.View = model.ViewTree
	m.treeView = treeview.NewTreeView(100, 30)
	m.clearTreeApp()
	teaModel, _ := m.Update(model.ResourceTreeStreamMsg{
		AppName:      watchSameName,
		AppNamespace: "team-a",
		TreeJSON:     []byte(watchTreeJSON),
	})
	m = teaModel.(*Model)

	m = applyWatchOps(t, m, model.AppBatchOperation{
		Type:   model.AppBatchOperationUpdate,
		Update: &model.AppUpdatedMsg{App: watchFailedUpdate("team-a"), ResourcesJSON: watchTeamBResources(t)},
	})

	r := stripANSI(m.treeView.Render())
	if !strings.Contains(r, "· ✖ sync failed") {
		t.Errorf("stream-installed team-a root did not show its own failed sync:\n%s", r)
	}
	if !strings.Contains(r, "OutOfSync") {
		t.Errorf("stream-installed team-a root did not take its own resource statuses:\n%s", r)
	}
}

// The reverse order: a watch update reaches the list before the stream
// installs the root. The installed root must still show that summary.
func TestTreeStream_InstallsRootWithStoredSyncSummary(t *testing.T) {
	m := buildWatchSameNameModel(true)
	m.state.Navigation.View = model.ViewTree
	m.treeView = treeview.NewTreeView(100, 30)
	m.clearTreeApp()
	m = applyWatchOps(t, m, watchUpdateOp(watchFailedUpdate("team-a")))

	teaModel, _ := m.Update(model.ResourceTreeStreamMsg{
		AppName:      watchSameName,
		AppNamespace: "team-a",
		TreeJSON:     []byte(watchTreeJSON),
	})
	m = teaModel.(*Model)

	if r := stripANSI(m.treeView.Render()); !strings.Contains(r, "· ✖ sync failed") {
		t.Errorf("stream-installed team-a root did not show the stored failed sync:\n%s", r)
	}
}

// --- watch deletes ---

func watchDeleteOp(ns string) model.AppBatchOperation {
	return model.AppBatchOperation{Type: model.AppBatchOperationDelete, Delete: &model.AppDeletedMsg{AppName: watchSameName, AppNamespace: watchNs(ns)}}
}

func TestWatchDelete_SameName_RemovesOnlyItsNamespace(t *testing.T) {
	for _, mode := range watchIndexModes {
		for _, target := range []string{"team-a", "team-b"} {
			other := map[string]string{"team-a": "team-b", "team-b": "team-a"}[target]
			t.Run(mode.name+"/ordered/"+target, func(t *testing.T) {
				m := buildWatchSameNameModel(mode.useIndex)
				before := appInNamespace(t, m.state.Apps, other)

				m = applyWatchOps(t, m, watchDeleteOp(target))

				if len(m.state.Apps) != 1 {
					t.Fatalf("expected 1 app left, got %d", len(m.state.Apps))
				}
				if !reflect.DeepEqual(m.state.Apps[0], before) {
					t.Errorf("deleting %s removed the wrong app: left %+v", target, m.state.Apps[0])
				}
			})
			t.Run(mode.name+"/legacy/"+target, func(t *testing.T) {
				m := buildWatchSameNameModel(mode.useIndex)
				before := appInNamespace(t, m.state.Apps, other)

				teaModel, _ := m.Update(model.AppsBatchUpdateMsg{
					Deletes:     []model.AppDeletedMsg{{AppName: watchSameName, AppNamespace: watchNs(target)}},
					SwitchEpoch: m.switchEpoch,
					Generation:  m.watchGeneration + 1,
				})
				m = teaModel.(*Model)

				if len(m.state.Apps) != 1 || !reflect.DeepEqual(m.state.Apps[0], before) {
					t.Errorf("deleting %s must leave only %s, got %+v", target, other, m.state.Apps)
				}
			})
		}
	}
}

func TestWatchDelete_UnknownNamespace_RemovesNothing(t *testing.T) {
	for _, mode := range watchIndexModes {
		t.Run(mode.name, func(t *testing.T) {
			m := buildWatchSameNameModel(mode.useIndex)
			before := append([]model.App(nil), m.state.Apps...)

			m = applyWatchOps(t, m, watchDeleteOp("team-c"))

			if !reflect.DeepEqual(m.state.Apps, before) {
				t.Errorf("deleting team-c must not remove a same-name app elsewhere: %+v", m.state.Apps)
			}
		})
	}
}

func TestClassifyWatchEvent_AppDeleted_CarriesAppNamespace(t *testing.T) {
	ev := services.ArgoApiEvent{Type: "app-deleted", AppName: watchSameName, AppNamespace: watchNs("team-b")}

	result := classifyWatchEvent(ev, 0)

	if result.delete == nil {
		t.Fatal("expected a delete result")
	}
	if result.delete.AppName != watchSameName || result.delete.AppNamespace == nil || *result.delete.AppNamespace != "team-b" {
		t.Errorf("expected delete of %s in team-b, got %+v", watchSameName, result.delete)
	}
	op, ok := result.toBatchOperation()
	if !ok || op.Type != model.AppBatchOperationDelete || op.Delete == nil || *op.Delete.AppNamespace != "team-b" {
		t.Errorf("expected the batch operation to carry the namespace, got %+v", op)
	}
}
