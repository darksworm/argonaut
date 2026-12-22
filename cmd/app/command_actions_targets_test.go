package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

func s4Model(t *testing.T) *Model {
	t.Helper()
	t.Setenv("ARGONAUT_CONFIG", filepath.Join(t.TempDir(), "config.toml"))
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = 100
	m.state.Terminal.Rows = 30
	m.state.Navigation.View = model.ViewApps
	m.state.Apps = charApps()
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	return m
}

func s4Enter(m *Model, command string) tea.Cmd {
	m.state.Mode = model.ModeCommand
	m.inputComponents.FocusCommandInput()
	m.inputComponents.SetCommandValue(command)
	m.state.UI.Command = command
	_, cmd := m.handleKeyMsg(charKey("enter"))
	return cmd
}

func s4RunCommand(t *testing.T, m *Model, command string) tea.Msg {
	t.Helper()
	cmd := s4Enter(m, command)
	if cmd == nil {
		t.Fatalf(":%s returned no command to run", command)
	}
	return charRunWithTimeout(t, cmd)
}

func s4FakeLess(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	paged := filepath.Join(dir, "paged")
	script := "#!/bin/sh\ncat > '" + paged + "'\n"
	if err := os.WriteFile(filepath.Join(dir, "less"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return paged
}

func s4SilenceStdout(t *testing.T) {
	t.Helper()
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = null
	t.Cleanup(func() {
		os.Stdout = stdout
		_ = null.Close()
	})
}

func TestS4_LogsCommand_PagesWhatTheLogsViewShows(t *testing.T) {
	logFile := filepath.Join(t.TempDir(), "argonaut.log")
	if err := os.WriteFile(logFile, []byte("a line from the configured file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		logFile: "a line from the configured file",
		"":      "No log file available.",
	} {
		m := s4Model(t)
		paged := s4FakeLess(t)
		s4SilenceStdout(t)
		t.Setenv("ARGONAUT_LOG_FILE", path)
		s4RunCommand(t, m, "logs")
		got, err := os.ReadFile(paged)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != m.readLogContent() || !strings.Contains(stripANSI(string(got)), want) {
			t.Errorf("log file %q: the pager got %q, want the text of the logs view with %q", path, got, want)
		}
	}
}

func TestS4_DeleteCommand_ManyAppsForgetTheNamespaceOfAnEarlierDialog(t *testing.T) {
	m := s4Model(t)
	s4Enter(m, "delete")
	if ns := m.state.Modals.DeleteAppNamespace; ns == nil || *ns != "argocd" {
		t.Fatalf("the dialog for 1 app has the wrong namespace, want argocd")
	}
	m.state.Selections.SelectedApps = model.StringSetFromSlice([]string{"api", "worker"})
	s4Enter(m, "delete")
	if ns := m.state.Modals.DeleteAppNamespace; ns != nil {
		t.Errorf("the dialog for 2 apps holds namespace %q, want none", *ns)
	}
}

func s4IsClosed(ch chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func TestS4_ResourcesCommand_StopsTheOldTreeWatchesFirst(t *testing.T) {
	for command, checked := range map[string][]string{
		"resources api": nil,
		"resources":     {"api", "worker"},
	} {
		m := s4Model(t)
		m.state.Selections.SelectedApps = model.StringSetFromSlice(checked)
		stopped := 0
		m.treeWatchCleanups = []func(){func() { stopped++ }}
		oldStream := m.treeStreamDone

		batch, ok := s4RunCommand(t, m, command).(tea.BatchMsg)
		if !ok {
			t.Fatalf(":%s with %v checked returned no batch", command, checked)
		}
		if stopped != 1 || !s4IsClosed(oldStream) {
			t.Errorf(":%s with %v checked stopped the old watch %d times, old stream closed %v", command, checked, stopped, s4IsClosed(oldStream))
		}
		m.treeStream <- model.ResourceTreeStreamMsg{AppName: "api"}
		if msg := charRunWithTimeout(t, batch[len(batch)-1]); msg == nil {
			t.Errorf(":%s with %v checked listens to a stream that is already stopped", command, checked)
		}
	}
}

func s4DiffRequest(t *testing.T, cursor int, command string) string {
	t.Helper()
	srv, log := charAPI(t)
	for _, name := range []string{"web", "api", "API"} {
		log.answer("GET /api/v1/applications/"+name+"/managed-resources", http.StatusOK, `{"items":[]}`)
	}
	m := s4Model(t)
	m.state.Server = &model.Server{BaseURL: srv.URL, Token: "s4-token"}
	m.state.Navigation.SelectedIdx = cursor
	s4RunCommand(t, m, command)
	return strings.TrimSpace(log.String())
}

func TestS4_DiffCommand_AsksForTheNamespaceOfTheTypedApp(t *testing.T) {
	const managed = "GET /api/v1/applications/"
	for _, tc := range []struct {
		cursor        int
		command, want string
	}{
		{0, "diff api", managed + "api/managed-resources?appNamespace=argocd"},
		{0, "diff API x", managed + "API/managed-resources"},
		{2, "diff", managed + "web/managed-resources?appNamespace=team-b"},
	} {
		if got := s4DiffRequest(t, tc.cursor, tc.command); got != tc.want {
			t.Errorf(":%s asked %q, want %q", tc.command, got, tc.want)
		}
	}
}
