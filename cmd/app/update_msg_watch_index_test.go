package main

import (
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func s1AppsInOneNamespace(names ...string) []model.App {
	apps := make([]model.App, len(names))
	for i, name := range names {
		apps[i] = model.App{Name: name, AppNamespace: charStr("argocd")}
	}
	return apps
}

func s1DeleteOp(app model.App) model.AppBatchOperation {
	return model.AppBatchOperation{
		Type:   model.AppBatchOperationDelete,
		Delete: &model.AppDeletedMsg{AppName: app.Name, AppNamespace: app.AppNamespace},
	}
}

func TestS1_WatchBatch_IndexGoneStaleWithinTheBatchStillFindsTheRightApp(t *testing.T) {
	m := tandemModel()
	m.state.Apps = s1AppsInOneNamespace("first", "second", "third")
	m.state.Index = model.BuildAppIndex(m.state.Apps)

	next, _ := m.Update(model.AppsBatchUpdateMsg{
		Operations:  []model.AppBatchOperation{s1DeleteOp(m.state.Apps[0]), s1DeleteOp(m.state.Apps[1])},
		SwitchEpoch: m.switchEpoch,
	})

	left := next.(*Model).state.Apps
	if len(left) != 1 || left[0].Name != "third" {
		t.Fatalf("apps left after deleting first and second = %+v, want only third", left)
	}
}
