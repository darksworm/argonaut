package main

import (
	"fmt"
	"slices"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

const (
	appListRebuildApps  = 500
	appListRebuildBatch = 50
)

func appListRebuildModel() (*Model, []model.App) {
	apps := make([]model.App, appListRebuildApps)
	for i := range apps {
		apps[i] = tandemApp(fmt.Sprintf("app-%03d", i), fmt.Sprintf("cluster-%03d", i), fmt.Sprintf("project-%03d", i))
	}
	m := tandemModel()
	m.state.Navigation.View = model.ViewContexts
	return m, apps
}

func appListRebuildMessages(apps []model.App) map[string]model.AppsBatchUpdateMsg {
	var updates, deletes model.AppsBatchUpdateMsg
	var updateOps, deleteOps model.AppsBatchUpdateMsg
	for _, app := range apps[:appListRebuildBatch] {
		update := model.AppUpdatedMsg{App: app}
		remove := model.AppDeletedMsg{AppName: app.Name, AppNamespace: app.AppNamespace}
		updates.Updates = append(updates.Updates, update)
		deletes.Deletes = append(deletes.Deletes, remove)
		updateOps.Operations = append(updateOps.Operations, model.AppBatchOperation{Type: model.AppBatchOperationUpdate, Update: &update})
		deleteOps.Operations = append(deleteOps.Operations, model.AppBatchOperation{Type: model.AppBatchOperationDelete, Delete: &remove})
	}
	return map[string]model.AppsBatchUpdateMsg{
		"updates": updates, "deletes": deletes, "update operations": updateOps, "delete operations": deleteOps,
	}
}

func TestAppsBatch_RebuildsTheIndexOncePerMessage(t *testing.T) {
	m, apps := appListRebuildModel()
	m.state.Index = model.BuildAppIndex(apps)
	for name, msg := range appListRebuildMessages(apps) {
		t.Run(name, func(t *testing.T) {
			msg.SwitchEpoch, msg.Generation = m.switchEpoch, m.watchGeneration+1
			batch := testing.AllocsPerRun(5, func() {
				m.state.Apps = slices.Clone(apps)
				m.Update(msg)
			})
			rebuild := testing.AllocsPerRun(5, func() { model.BuildAppIndex(m.state.Apps) })
			t.Logf("batch of %d: %.0f allocations, 1 rebuild: %.0f", appListRebuildBatch, batch, rebuild)
			if batch < rebuild || batch >= 2*rebuild {
				t.Errorf("a batch of %d made %.0f allocations, want the %.0f of 1 index rebuild and less than those of 2", appListRebuildBatch, batch, rebuild)
			}
		})
	}
}
