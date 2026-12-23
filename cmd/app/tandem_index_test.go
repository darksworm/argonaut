package main

import (
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

func tandemApp(name, cluster, project string) model.App {
	return model.App{Name: name, Sync: "Synced", Health: "Healthy", Project: charStr(project), ClusterID: charStr(cluster),
		ClusterLabel: charStr(cluster), Namespace: charStr(name), AppNamespace: charStr("argocd")}
}

func tandemAppsChangingMessages() []tea.Msg {
	update := func(app model.App) model.AppBatchOperation {
		return model.AppBatchOperation{Type: model.AppBatchOperationUpdate, Update: &model.AppUpdatedMsg{App: app}}
	}
	remove := func(name, appNamespace string) model.AppBatchOperation {
		return model.AppBatchOperation{Type: model.AppBatchOperationDelete,
			Delete: &model.AppDeletedMsg{AppName: name, AppNamespace: charStr(appNamespace)}}
	}
	return []tea.Msg{
		model.AppsLoadedMsg{Apps: charApps()[:3]},
		model.SetAppsMsg{Apps: charApps()},
		model.AppsBatchUpdateMsg{Operations: []model.AppBatchOperation{
			update(tandemApp("cache", "edge", "infra")),
			remove("api", "argocd"),
		}},
		model.AppsBatchUpdateMsg{
			Updates: []model.AppUpdatedMsg{{App: tandemApp("queue", "edge", "ops")}},
			Deletes: []model.AppDeletedMsg{{AppName: "worker", AppNamespace: charStr("argocd")}},
		},
		model.AppDeleteSuccessMsg{AppName: "cache", AppNamespace: charStr("argocd")},
		model.SyncPolicyCompletedMsg{Applied: []model.SyncPolicyApplied{
			{Target: model.AppActionTarget{AppName: "queue", AppNamespace: charStr("argocd")}, Enabled: true, Prune: true},
		}, SaveSeq: 1},
	}
}

func TestTandem_IndexFollowsApps(t *testing.T) {
	m := tandemModel()
	changed := 0
	for _, msg := range tandemAppsChangingMessages() {
		before := charDumpValue("apps", m.state.Apps)
		next, _ := m.Update(msg)
		m = next.(*Model)
		if charDumpValue("apps", m.state.Apps) == before {
			t.Errorf("%T did not change state.Apps; the scenario no longer covers it", msg)
			continue
		}
		changed++
		if want := model.BuildAppIndex(m.state.Apps); !reflect.DeepEqual(m.state.Index, want) {
			t.Errorf("after %T state.Index does not match state.Apps:\n%s", msg, charDiff(charDumpValue("index", want), charDumpValue("index", m.state.Index)))
		}
	}
	if changed < 6 {
		t.Fatalf("%d messages changed state.Apps, want at least 6", changed)
	}
}
