package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/autocomplete"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/services"
)

func TestTreeRefresh_WithANameRefreshesTheNamedApp(t *testing.T) {
	for command, want := range map[string]string{
		"refresh api":  "GET /api/v1/applications/api?appNamespace=argocd&refresh=true",
		"refresh! api": "GET /api/v1/applications/api?appNamespace=argocd&refresh=hard",
	} {
		t.Run(command, func(t *testing.T) {
			m, apiLog := treeRowModel(t, []string{"team-b/web"})

			s4RunCommand(t, m, command)

			treeRowRequireOnly(t, treeRowRequests(apiLog, treeRowIsRefresh), want)
		})
	}
}

const namedAppAmbiguousNotice = "Multiple apps named web — pass namespace/name or select one"

func namedAppExpectRefusal(t *testing.T, m *Model, apiLog *charAPILog) {
	t.Helper()
	if m.state.UI.FooterNotice != namedAppAmbiguousNotice {
		t.Errorf("want notice %q, got %q", namedAppAmbiguousNotice, m.state.UI.FooterNotice)
	}
	if got := apiLog.Requests(); len(got) != 0 {
		t.Errorf("want no request, got %v", got)
	}
	if m.state.Mode != model.ModeNormal || m.state.Navigation.View != model.ViewApps || m.state.Diff != nil || m.state.Rollback != nil || len(m.state.Selections.SelectedApps) != 0 {
		t.Errorf("want the app list as before, got mode %s, view %s, diff %+v, rollback %+v, checked %v",
			m.state.Mode, m.state.Navigation.View, m.state.Diff, m.state.Rollback, m.state.Selections.SelectedApps)
	}
}

func TestNamedApp_ANameThatFitsSeveralAppsIsRefused(t *testing.T) {
	for _, command := range autocomplete.NewAutocompleteEngine().GetAllCommands() {
		if command.ArgType != "app" {
			continue
		}
		t.Run(command.Command, func(t *testing.T) {
			m := sameNameListModel(t, "team-b")
			apiLog := h4API(t, m)

			if cmd := s4Enter(m, command.Command+" web"); cmd != nil {
				charRunWithTimeout(t, cmd)
			}

			namedAppExpectRefusal(t, m, apiLog)
		})
	}
}

func TestRefresh_WithoutANameRefreshesTheAppUnderTheCursor(t *testing.T) {
	for _, appNamespace := range []string{"team-a", "team-b"} {
		t.Run(appNamespace, func(t *testing.T) {
			m := sameNameListModel(t, appNamespace)
			apiLog := h4API(t, m)

			s4RunCommand(t, m, "refresh")

			treeRowRequireOnly(t, treeRowRequests(apiLog, treeRowIsRefresh),
				"GET /api/v1/applications/web?appNamespace="+appNamespace+"&refresh=true")
		})
	}
}

func TestRefresh_OfACheckedAppThatIsGoneDoesNotRefreshItsNeighbour(t *testing.T) {
	m := sameNameWatchDeletes(t, sameNameWatchDeletes(t, sameNameCheckedModel(t, ""), ""), "team-a")
	apiLog := h4API(t, m)

	if got := s4RunCommand(t, m, "refresh"); got != (model.StatusChangeMsg{Status: "App not found: web"}) {
		t.Errorf("want the status App not found: web, got %#v", got)
	}

	if got := apiLog.Requests(); len(got) != 0 {
		t.Errorf("want no request, got %v", got)
	}
}

func TestNamedApp_ANamespaceInFrontOfTheNamePicksThatApp(t *testing.T) {
	requests := map[string]string{
		"refresh":  "GET /api/v1/applications/web?appNamespace=%s&refresh=true",
		"refresh!": "GET /api/v1/applications/web?appNamespace=%s&refresh=hard",
		"diff":     "GET /api/v1/applications/web/managed-resources?appNamespace=%s",
		"rollback": "GET /api/v1/applications/web?appNamespace=%s",
	}
	for command, want := range requests {
		for _, appNamespace := range []string{"team-a", "team-b"} {
			t.Run(command+" "+appNamespace+"/web", func(t *testing.T) {
				m := sameNameListModel(t, "")
				apiLog := h4API(t, m)

				s4RunCommand(t, m, command+" "+appNamespace+"/web")

				everyRequest := func(charAPIRequest) bool { return true }
				treeRowRequireOnly(t, treeRowRequests(apiLog, everyRequest), fmt.Sprintf(want, appNamespace))
			})
		}
	}
}

func TestResourcesCommand_ANamespaceInFrontOfTheNameOpensThatTree(t *testing.T) {
	for _, appNamespace := range []string{"team-a", "team-b"} {
		m := sameNameListModel(t, "")
		h4API(t, m)

		s4RunCommand(t, m, "resources "+appNamespace+"/web")

		if treeApp := m.state.UI.TreeApp; treeApp == nil || treeApp.Name != "web" || appNamespaceOrEmpty(treeApp.AppNamespace) != appNamespace {
			t.Errorf("want the tree of web in %s, got %+v", appNamespace, treeApp)
		}
	}
}

func TestDeleteCommand_ANamespaceInFrontOfTheNameDeletesThatApp(t *testing.T) {
	for _, appNamespace := range []string{"team-a", "team-b"} {
		m := sameNameListModel(t, "")
		apiLog := h4API(t, m)

		deleteCommandEnter(t, m, "delete "+appNamespace+"/web")
		sameNameFeedKeys(t, m, "y")

		if got := sameNameOnlyRequestQuery(t, apiLog, a3WebRoute).Get("appNamespace"); got != appNamespace {
			t.Errorf(":delete %s/web deleted web in %q", appNamespace, got)
		}
	}
}

func namedAppTreeAfterAReload(t *testing.T, gone ...string) string {
	t.Helper()
	m, _ := sameNameTreeOfCheckedApps(t, "")
	finished := time.Now().Add(-time.Hour)
	for i := range m.state.Apps {
		m.state.Apps[i].SyncOp = &model.SyncOpSummary{Phase: "Failed", FinishedAt: finished}
	}
	m.state.Apps[m.watchAppIndex("web", nil)].SyncOp = &model.SyncOpSummary{Phase: "Succeeded", FinishedAt: finished}
	for _, appNamespace := range gone {
		m = sameNameWatchDeletes(t, m, appNamespace)
	}
	return stripANSI(sameNameDeleteTreeResource(t, m).treeView.Render())
}

func TestTreeReload_ShowsTheSyncSummaryOfTheShownAppNotOfItsNeighbour(t *testing.T) {
	if tree := namedAppTreeAfterAReload(t); !strings.Contains(tree, "✔ synced") {
		t.Errorf("want the summary of the shown web, got:\n%s", tree)
	}
}

func TestTreeReload_OfAGoneAppShowsNoSyncSummaryOfItsNeighbour(t *testing.T) {
	if tree := namedAppTreeAfterAReload(t, ""); strings.Contains(tree, "sync failed") {
		t.Errorf("the shown web is gone: want no summary of the web in team-a, got:\n%s", tree)
	}
}

var namedAppSyncStarts = map[string]func(t *testing.T) (*Model, *charAPILog){
	"cursor on web": func(t *testing.T) (*Model, *charAPILog) {
		m := sameNameListModel(t, "team-a")
		m.state.Apps = append(m.state.Apps, model.App{Name: "api", AppNamespace: charStr("argocd")})
		return m, h4API(t, m)
	},
	"web checked": func(t *testing.T) (*Model, *charAPILog) {
		m := sameNameCheckedModel(t, "team-a")
		return m, h4API(t, m)
	},
	"tree of web": func(t *testing.T) (*Model, *charAPILog) { return treeRowModel(t, []string{"team-a/web"}) },
}

func TestSyncCommand_WithANameSyncsTheNamedApp(t *testing.T) {
	for start, open := range namedAppSyncStarts {
		for command, want := range map[string]string{
			"sync api":        "/api/v1/applications/api/sync?appNamespace=argocd",
			"sync team-b/web": "/api/v1/applications/web/sync?appNamespace=team-b",
		} {
			t.Run(start+", "+command, func(t *testing.T) {
				m, apiLog := open(t)
				apiLog.answer("POST /api/v1/applications/api/sync", http.StatusOK, "{}")
				apiLog.answer("POST /api/v1/applications/web/sync", http.StatusOK, "{}")

				s4Enter(m, command)
				sameNameFeedKeys(t, m, "y")

				treeRowRequireOnly(t, treeRowSyncRequests(apiLog), want)
			})
		}
	}
}

func namedAppUnderCursor(t *testing.T, m *Model) string {
	t.Helper()
	app, ok := m.cursorAppForCommand()
	if !ok {
		t.Fatal("the cursor is on no app")
	}
	return app.CheckKey()
}

func TestAppCommand_WithANameChecksThatAppAndPutsTheCursorOnIt(t *testing.T) {
	for _, app := range []string{"team-a/web", "team-b/web", "argocd/api"} {
		t.Run(app, func(t *testing.T) {
			m := sameNameListModel(t, "")
			m.state.Apps = append(m.state.Apps, model.App{Name: "api", AppNamespace: charStr("argocd")})

			s4Enter(m, "app "+app)

			if got := namedAppUnderCursor(t, m); got != app {
				t.Errorf("want the cursor on %s, got it on %s", app, got)
			}
			if checked := m.state.Selections.SelectedApps; len(checked) != 1 || !checked[app] {
				t.Errorf("want only %s checked, got %v", app, checked)
			}
		})
	}
}

func TestAppCommand_WithANameThatFitsOneAppMovesTheCursorToThatApp(t *testing.T) {
	m := c3Model()

	s4Enter(m, "app worker")

	if got := namedAppUnderCursor(t, m); got != "argocd/worker" {
		t.Errorf("want the cursor on argocd/worker, got it on %s", got)
	}
}

func namedAppOutsideTheScope(t *testing.T, appNamespaces ...string) (*Model, *charAPILog) {
	t.Helper()
	m := sameNameListModel(t, "")
	m.state.Apps = []model.App{{Name: "web-frontend", Project: charStr("batch"), AppNamespace: charStr("argocd")}}
	for _, appNamespace := range appNamespaces {
		m.state.Apps = append(m.state.Apps, model.App{Name: "web", Project: charStr("shop"), AppNamespace: charStr(appNamespace)})
	}
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	m.state.Navigation.SelectedIdx = 0
	m.state.Selections.ScopeProjects = model.StringSetFromSlice([]string{"batch"})
	return m, h4API(t, m)
}

func TestNamedApp_AWholeNameOutsideTheScopeIsNotCompletedToAnotherApp(t *testing.T) {
	m, apiLog := namedAppOutsideTheScope(t, "argocd")

	s4RunCommand(t, m, "refresh web")

	treeRowRequireOnly(t, treeRowRequests(apiLog, treeRowIsRefresh), "GET /api/v1/applications/web?appNamespace=argocd&refresh=true")
}

func TestNamedApp_ANameThatFitsSeveralAppsOutsideTheScopeIsRefused(t *testing.T) {
	for _, command := range autocomplete.NewAutocompleteEngine().GetAllCommands() {
		if command.ArgType != "app" {
			continue
		}
		t.Run(command.Command, func(t *testing.T) {
			m, apiLog := namedAppOutsideTheScope(t, "team-a", "team-b")

			if cmd := s4Enter(m, command.Command+" web"); cmd != nil {
				charRunWithTimeout(t, cmd)
			}

			namedAppExpectRefusal(t, m, apiLog)
		})
	}
}

func TestAppCommand_ShowsANamedAppThatIsOutsideTheScope(t *testing.T) {
	m, _ := namedAppOutsideTheScope(t, "argocd")

	s4Enter(m, "app web")

	if got := namedAppUnderCursor(t, m); got != "argocd/web" {
		t.Errorf("want the cursor on argocd/web, got it on %s", got)
	}
}

func TestAppCommand_KeepsTheScopeThatShowsTheNamedApp(t *testing.T) {
	m, _ := namedAppOutsideTheScope(t, "argocd")

	s4Enter(m, "app web-frontend")

	if !m.state.Selections.HasProject("batch") {
		t.Errorf("want the scope batch kept, got %v", m.state.Selections.ScopeProjects)
	}
}

func TestAppCommand_OutsideTheScopeAlsoWatchesTheAppsOutsideTheOldScope(t *testing.T) {
	m, _ := namedAppOutsideTheScope(t, "argocd")
	m.watchScopeProjects = []string{"batch"}

	if restartWatch := s4Enter(m, "app web"); restartWatch == nil {
		t.Error("want the watch restarted without the scope batch")
	}
}

func TestAppCommand_OutsideTheScopeReplacesAWatchThatStartsLateWithTheOldScope(t *testing.T) {
	oldDebounce := watchScopeDebounce
	watchScopeDebounce = 0
	t.Cleanup(func() { watchScopeDebounce = oldDebounce })
	m, _ := namedAppOutsideTheScope(t, "argocd")
	m.restartWatchWithScope()
	endedStream := make(chan services.ArgoApiEvent)
	close(endedStream)
	lateStart := watchStartedMsg{eventChan: endedStream, scopeProjects: []string{"batch"}, startSequenceNum: m.watchStartSequence}
	s4Enter(m, "app web")

	_, afterLateStart := m.Update(lateStart)

	commands, _ := charRunWithTimeout(t, afterLateStart).(tea.BatchMsg)
	for _, command := range commands {
		if tick, ok := charRunWithTimeout(t, command).(watchScopeDebounceMsg); ok {
			m.Update(tick)
		}
	}
	if m.watchStartSequence == lateStart.startSequenceNum {
		t.Error("the watch keeps the old scope batch, want a new one that also covers web")
	}
}

func TestCommandBar_ColoursAQualifiedAppNameAsKnown(t *testing.T) {
	m := sameNameListModel(t, "")
	known := lipgloss.NewStyle().Foreground(cyanBright)

	if got, want := m.styleCommandInput("diff team-b/web"), "diff "+known.Render("team-b/web"); got != want {
		t.Errorf("want %q, got %q", want, got)
	}
}

func TestCommandBar_HintsNoLongerNameBehindAWholeName(t *testing.T) {
	m, _ := namedAppOutsideTheScope(t, "argocd")
	c3Typed(m, "refresh web")

	if bar := stripANSI(m.renderCommandInputWithAutocomplete(60)); strings.Contains(bar, "frontend") {
		t.Errorf("enter refreshes web: want no hint for another app, got %q", bar)
	}
}

func TestTreeReload_OfAGoneAppWithANamespaceShowsNoSyncSummaryOfTheShownApp(t *testing.T) {
	m, _ := sameNameTreeOfCheckedApps(t, "team-a")
	m.state.Apps[m.watchAppIndex("web", charStr("team-a"))].SyncOp = &model.SyncOpSummary{Phase: "Failed", FinishedAt: time.Now()}
	m = sameNameWatchDeletes(t, m, "team-b")
	m.clearTreeApp()

	next, _ := m.Update(model.ResourceTreeLoadedMsg{AppName: "web", AppNamespace: "team-b", TreeJSON: []byte(`{"nodes":[]}`), SwitchEpoch: m.switchEpoch})

	if tree := stripANSI(next.(*Model).treeView.Render()); strings.Contains(tree, "sync failed") {
		t.Errorf("web in team-b is gone: want no summary of web in team-a, got:\n%s", tree)
	}
}

func TestTreeRefresh_FlashesTheTreeOnlyWhenItShowsTheRefreshedApp(t *testing.T) {
	for command, wantFlash := range map[string]bool{"refresh": true, "refresh team-b/web": true, "refresh team-a/web": false, "refresh api": false} {
		t.Run(command, func(t *testing.T) {
			m, _ := treeRowModel(t, []string{"team-b/web"})

			next, _ := m.Update(s4RunCommand(t, m, command))

			if got := next.(*Model).state.UI.RefreshFlashTree; got != wantFlash {
				t.Errorf("tree of team-b/web: want flash %t, got %t", wantFlash, got)
			}
		})
	}
}

func TestRefreshCommand_WithAnUnknownNameSaysSoInTheFooter(t *testing.T) {
	inTree := func(t *testing.T) (*Model, *charAPILog) { return treeRowModel(t, []string{"team-b/web"}) }
	inList := func(t *testing.T) (*Model, *charAPILog) {
		m := sameNameListModel(t, "")
		return m, h4API(t, m)
	}
	for place, open := range map[string]func(*testing.T) (*Model, *charAPILog){"app list": inList, "tree": inTree} {
		for _, command := range []string{"refresh nope", "refresh! nope"} {
			t.Run(place+", "+command, func(t *testing.T) {
				m, apiLog := open(t)

				s4Enter(m, command)

				expectFooterNotice(t, m, "App not found: nope")
				if got := treeRowRequests(apiLog, treeRowIsRefresh); len(got) != 0 {
					t.Errorf("want no refresh, got %v", got)
				}
			})
		}
	}
}

func TestNamedApp_TheDialogNamesTheNamespaceOfTheApp(t *testing.T) {
	forceSyncDialog := func(m *Model) string {
		m.state.Modals.ConfirmSyncForcePending = true
		return m.renderConfirmSyncModal()
	}
	for _, c := range []struct {
		name, command, title string
		dialog               func(m *Model) string
	}{
		{"sync", "sync %s/web", "Sync %s/web?", (*Model).renderConfirmSyncModal},
		{"force sync", "sync %s/web", "in %s/web.", forceSyncDialog},
		{"delete", "delete %s/web", "Delete %s/web?", (*Model).renderAppDeleteConfirmModal},
	} {
		for _, appNamespace := range []string{"team-a", "team-b"} {
			t.Run(c.name+" "+appNamespace, func(t *testing.T) {
				m := sameNameListModel(t, "")

				s4Enter(m, fmt.Sprintf(c.command, appNamespace))

				if dialog := stripANSI(c.dialog(m)); !strings.Contains(dialog, fmt.Sprintf(c.title, appNamespace)) {
					t.Errorf("want the namespace in the title, got:\n%s", dialog)
				}
			})
		}
	}
}
