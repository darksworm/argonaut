package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func terminateTestApp(name, namespace, phase string) model.App {
	app := model.App{Name: name, Sync: "OutOfSync", Health: "Healthy", AppNamespace: charStr(namespace)}
	if phase != "" {
		app.SyncOp = &model.SyncOpSummary{Phase: phase}
	}
	return app
}

func checkApps(m *Model, names ...string) {
	for _, name := range names {
		m.toggleSelectionOfApp(name)
	}
}

func modelWithFiveCheckedAppsAndThreeRunningSyncs() *Model {
	m := buildDeleteTestModel(80, 24)
	m.state.Apps = []model.App{
		terminateTestApp("api", "argocd", "Running"),
		terminateTestApp("billing", "team-a", "Running"),
		terminateTestApp("cart", "argocd", "Succeeded"),
		terminateTestApp("docs", "argocd", ""),
		terminateTestApp("web", "team-b", "Running"),
		terminateTestApp("zebra", "argocd", "Running"),
	}
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	checkApps(m, "api", "billing", "cart", "docs", "web")
	m.state.Navigation.SelectedIdx = 5
	return m
}

func targetNames(targets []model.AppActionTarget) string {
	names := make([]string, len(targets))
	for i, target := range targets {
		names[i] = appNamespaceOrEmpty(target.AppNamespace) + "/" + target.AppName
	}
	return strings.Join(names, " ")
}

func TestTerminate_CheckedAppsOpenOneDialogForTheRunningOnes(t *testing.T) {
	for name, open := range map[string]func(m *Model){
		"t key": func(m *Model) { m.handleKeyMsg(testKeyMsg("t")) },
		":terminate": func(m *Model) {
			m.state.Mode = model.ModeCommand
			m.inputComponents.SetCommandValue("terminate")
			m.handleEnhancedCommandModeKeys(testKeyMsg("enter"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := modelWithFiveCheckedAppsAndThreeRunningSyncs()

			open(m)

			st := m.state.Modals.Terminate
			if m.state.Mode != model.ModeConfirmTerminate || st == nil {
				t.Fatalf("got mode %q and state %+v, want the terminate dialog", m.state.Mode, st)
			}
			if got, want := targetNames(st.Targets), "argocd/api team-a/billing team-b/web"; got != want {
				t.Errorf("targets %q, want %q", got, want)
			}
			if st.CheckedCount != 5 {
				t.Errorf("checked count %d, want 5", st.CheckedCount)
			}
		})
	}
}

func TestTerminate_RefusesCheckedAppsWithANotice(t *testing.T) {
	for name, c := range map[string]struct {
		apps  []model.App
		check string
		want  string
	}{
		"no running sync": {
			apps:  []model.App{terminateTestApp("cart", "argocd", "Succeeded"), terminateTestApp("zebra", "argocd", "Running")},
			check: "cart",
			want:  "No running sync in the checked apps",
		},
		"name in two namespaces": {
			apps:  []model.App{terminateTestApp("web", "team-a", "Running"), terminateTestApp("web", "team-b", "Succeeded")},
			check: "web",
			want:  "Multiple apps named web — clear the selection and use that row",
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := buildDeleteTestModel(80, 24)
			m.state.Apps = c.apps
			checkApps(m, c.check)

			m.handleTerminateOperation()

			if m.state.Mode != model.ModeNormal || m.state.Modals.Terminate != nil {
				t.Errorf("got mode %q and state %+v, want no dialog", m.state.Mode, m.state.Modals.Terminate)
			}
			if got := m.state.UI.FooterNotice; got != c.want {
				t.Errorf("footer notice %q, want %q", got, c.want)
			}
		})
	}
}

func TestTerminate_CheckedAppUsesTheNewerPhaseOfTheOpenPane(t *testing.T) {
	m := buildDeleteTestModel(80, 24)
	m.state.Apps = []model.App{
		terminateTestApp("cart", "argocd", "Succeeded"),
		terminateTestApp("docs", "argocd", "Succeeded"),
	}
	checkApps(m, "cart", "docs")
	m.state.Events = h1Pane("cart", "argocd", "Running")

	m.handleTerminateOperation()

	st := m.state.Modals.Terminate
	if st == nil {
		t.Fatal("got no dialog, want one for the app the pane shows as Running")
	}
	if got, want := targetNames(st.Targets), "argocd/cart"; got != want {
		t.Errorf("targets %q, want %q", got, want)
	}
}

func terminateDialogText(m *Model) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(stripANSI(m.renderTerminateConfirmModal()), "│", " ")), " ")
}

func TestTerminateModal_TitleSaysHowManySyncsStop(t *testing.T) {
	for _, c := range []struct {
		targets, checked int
		want             string
	}{
		{1, 0, "Terminate the running sync of app-0?"},
		{1, 5, "Terminate the running sync of app-0?"},
		{3, 3, "Terminate the running syncs of 3 applications?"},
		{3, 5, "Terminate the running syncs of 3 of 5 applications?"},
	} {
		m := buildBaseModel(100, 30)
		st := &model.TerminateState{CheckedCount: c.checked}
		for i := range c.targets {
			st.Targets = append(st.Targets, model.AppActionTarget{AppName: fmt.Sprintf("app-%d", i)})
		}
		m.state.Modals.Terminate = st

		if got := terminateDialogText(m); !strings.Contains(got, c.want) {
			t.Errorf("%d targets of %d checked: got %q, want %q", c.targets, c.checked, got, c.want)
		}
	}
}
