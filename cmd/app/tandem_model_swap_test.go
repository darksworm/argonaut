package main

import (
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/theme"
)

var tandemCarriedAcrossSwitch = []string{
	"program", "ready", "argoConfigPath", "currentContextName", "switchEpoch", "deltaHintOffered",
	"state.Terminal", "state.Server", "state.ContextNames", "state.Modals.ConfigLoadWarning",
}

func tandemCarried(path string) bool {
	for _, p := range tandemCarriedAcrossSwitch {
		if path == p || strings.HasPrefix(path, p+".") || strings.HasPrefix(path, p+"[") {
			return true
		}
	}
	return false
}

func tandemDiffPath(line string) string {
	if strings.HasPrefix(line, "~ ") {
		path, _, _ := strings.Cut(strings.TrimPrefix(line, "~ "), ": ")
		return path
	}
	path, _ := charSplitLine(line[2:])
	return path
}

func tandemRenderedTree(m *Model) string {
	ns := "tandem"
	m.treeView.SetSize(80, 10)
	m.treeView.UpsertAppTree("swap", &api.ResourceTree{Nodes: []api.ResourceNode{
		{Kind: "Deployment", Name: "a", Namespace: &ns, Version: "v1", Group: "apps", UID: "a", Status: "Synced",
			Health: &api.ResourceHealth{Status: charStr("Healthy")}},
		{Kind: "Service", Name: "b", Namespace: &ns, Version: "v1", UID: "b", Status: "OutOfSync",
			Health: &api.ResourceHealth{Status: charStr("Degraded")}},
		{Kind: "Pod", Name: "c", Namespace: &ns, Version: "v1", UID: "c", Health: &api.ResourceHealth{Status: charStr("Progressing")}},
	}})
	return m.treeView.Render()
}

func tandemModelsAfterStartAndSwap() (started, swapped *Model) {
	started = NewModel(nil)
	started.Init()
	old := NewModel(nil)
	old.ready = true
	next, _ := old.handleContextSwitchResult(model.ContextSwitchResultMsg{
		Server: &model.Server{BaseURL: "http://127.0.0.1:1"}, ContextName: "other", ContextNames: []string{"other"},
	})
	return started, next.(*Model)
}

func tandemCompareTreeRenders(t *testing.T, started, swapped *Model) int {
	t.Helper()
	want, got := tandemLines(tandemRenderedTree(started)), tandemLines(tandemRenderedTree(swapped))
	if len(want) != len(got) {
		t.Fatalf("the swapped model renders %d tree rows, the started one %d", len(got), len(want))
	}
	coloured := 0
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("tree row %d: swapped model renders %q, a model that ran Init renders %q", i, got[i], want[i])
		}
		if strings.Contains(want[i], "\x1b[") {
			coloured++
		}
	}
	return coloured
}

func TestTandem_SwappedModelIsInitialised(t *testing.T) {
	tandemKeepTheme(t)
	tandemTempHome(t)
	currentPalette = theme.FromName("dracula")
	started, swapped := tandemModelsAfterStartAndSwap()
	for _, line := range strings.Split(charDiff(charDump(started), charDump(swapped)), "\n") {
		if line != "" && !tandemCarried(tandemDiffPath(line)) {
			t.Errorf("the swapped model differs from one that ran Init: %s", line)
		}
	}
	if coloured := tandemCompareTreeRenders(t, started, swapped); coloured < 3 {
		t.Fatalf("compared %d coloured tree rows, want at least 3", coloured)
	}
}
