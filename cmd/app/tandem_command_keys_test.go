package main

import (
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
)

type tandemStart struct {
	name  string
	build func() *Model
}

func tandemSelect(names ...string) func() *Model {
	return func() *Model {
		m := tandemModel()
		for _, n := range names {
			m.state.Selections.SelectedApps[charCheckKey(n)] = true
		}
		return m
	}
}

func tandemTreeModel() *Model {
	m := tandemModel()
	app := m.state.Apps[1]
	m.state.Navigation.View = model.ViewTree
	m.setTreeApp(app)
	m.treeView = m.newTreeView()
	ns := "api"
	m.treeView.SetAppNamespace(app.Name, *app.AppNamespace)
	m.treeView.UpsertAppTree(app.Name, &api.ResourceTree{Nodes: []api.ResourceNode{
		{Kind: "Deployment", Name: "api", Namespace: &ns, Version: "v1", Group: "apps", UID: "dep-1", Status: "Synced",
			Health: &api.ResourceHealth{Status: charStr("Healthy")}},
		{Kind: "Service", Name: "api", Namespace: &ns, Version: "v1", UID: "svc-1", Status: "OutOfSync",
			Health: &api.ResourceHealth{Status: charStr("Healthy")}},
	}})
	m.treeView.SetSelectedIndex(1)
	return m
}

var tandemStarts = []tandemStart{
	{"no selection", tandemModel},
	{"1 app selected", tandemSelect("api")},
	{"3 apps selected", tandemSelect("web", "api", "worker")},
	{"tree view", tandemTreeModel},
}

var tandemCommandBarPaths = []string{"state.UI.Command", "state.UI.CommandInvalid", "inputComponents."}

func tandemInCommandBar(line string) bool {
	path := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(line, "~ "), "+ "), "- ")
	for _, p := range tandemCommandBarPaths {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

func tandemOutsideCommandBar(diff string) string {
	var kept []string
	for _, line := range strings.Split(diff, "\n") {
		if line != "" && !tandemInCommandBar(line) {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

func tandemRunKeys(m *Model, keys []tea.KeyPressMsg) (string, tea.Cmd) {
	before := charDump(m)
	var next tea.Model = m
	var cmd tea.Cmd
	for _, k := range keys {
		next, cmd = next.(*Model).handleKeyMsg(k)
	}
	return tandemOutsideCommandBar(charDiff(before, charDump(next.(*Model)))), cmd
}

func tandemCommandKeys(command string) []tea.KeyPressMsg {
	keys := []tea.KeyPressMsg{charKey(":")}
	for _, r := range command {
		keys = append(keys, charKey(string(r)))
	}
	return append(keys, charKey("enter"))
}

func tandemDiffBlock(diff string) string {
	if diff == "" {
		return "  state unchanged\n"
	}
	return charIndent(diff)
}

func tandemCmdShape(cmd tea.Cmd) string {
	if cmd == nil {
		return "nil"
	}
	return "set"
}

func tandemCmdFunc(cmd tea.Cmd) string {
	if cmd == nil {
		return "nil"
	}
	if fn := runtime.FuncForPC(reflect.ValueOf(cmd).Pointer()); fn != nil {
		return fn.Name()
	}
	return "unknown"
}

func tandemSameFunc(a, b tea.Cmd) string {
	if tandemCmdFunc(a) == tandemCmdFunc(b) {
		return "same function"
	}
	return "different functions"
}

func tandemCompareCommandAndKey(command, key string, s tandemStart) string {
	viaCommand, commandCmd := tandemRunKeys(s.build(), tandemCommandKeys(command))
	viaKey, keyCmd := tandemRunKeys(s.build(), []tea.KeyPressMsg{charKey(key)})
	head := fmt.Sprintf("## :%s vs %s, %s\n", command, key, s.name)
	if viaCommand == viaKey && tandemCmdFunc(commandCmd) == tandemCmdFunc(keyCmd) {
		return head + "same\n"
	}
	return head + fmt.Sprintf("returned commands: %s\ncommand: cmd %s\n%skey: cmd %s\n%s", tandemSameFunc(commandCmd, keyCmd),
		tandemCmdShape(commandCmd), tandemDiffBlock(viaCommand), tandemCmdShape(keyCmd), tandemDiffBlock(viaKey))
}

func TestTandem_CommandMatchesKey(t *testing.T) {
	tandemNoExternalTools(t)
	tandemKeepTheme(t)
	tandemTempHome(t)
	pairs := []struct{ command, key string }{
		{"delete", "ctrl+d"},
		{"rollback", "R"},
		{"resources", "r"},
	}
	var b strings.Builder
	compared := 0
	for _, p := range pairs {
		for _, s := range tandemStarts {
			b.WriteString(tandemCompareCommandAndKey(p.command, p.key, s))
			compared++
		}
	}
	if compared < 12 {
		t.Fatalf("compared %d command and key pairs, want at least 12", compared)
	}
	compareWithGolden(t, "tandem_command_matches_key", b.String())
}
