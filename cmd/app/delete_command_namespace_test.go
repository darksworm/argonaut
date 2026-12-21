package main

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

type deleteCommandCase struct {
	cursor       int
	name         string
	appNamespace string
}

var deleteCommandCursorCases = []deleteCommandCase{
	{0, "api", "argocd"},
	{1, "web", "team-a"},
	{2, "web", "team-b"},
	{3, "worker", "argocd"},
}

func deleteCommandEnter(t *testing.T, m *Model, typed string) {
	t.Helper()
	c3Typed(m, typed)
	m.handleKeyMsg(charKey("enter"))
	if m.state.Mode != model.ModeConfirmAppDelete {
		t.Fatalf(":%s: mode is %q, want %q", typed, m.state.Mode, model.ModeConfirmAppDelete)
	}
}

func deleteDialogNamespace(m *Model) string {
	if m.state.Modals.DeleteAppNamespace == nil {
		return "<nil>"
	}
	return *m.state.Modals.DeleteAppNamespace
}

func deleteDialogName(m *Model) string {
	if m.state.Modals.DeleteAppName == nil {
		return "<nil>"
	}
	return *m.state.Modals.DeleteAppName
}

func TestDeleteCommand_CursorAppOpensDialogWithItsArgoCDNamespace(t *testing.T) {
	c3IsolateConfig(t)
	for _, tc := range deleteCommandCursorCases {
		m := c3Model()
		m.state.Navigation.SelectedIdx = tc.cursor
		deleteCommandEnter(t, m, "delete")
		if got := deleteDialogName(m); got != tc.name {
			t.Errorf("cursor %d: dialog app name %q, want %q", tc.cursor, got, tc.name)
		}
		if got := deleteDialogNamespace(m); got != tc.appNamespace {
			t.Errorf("cursor %d (%s): dialog namespace %q, want %q", tc.cursor, tc.name, got, tc.appNamespace)
		}
	}
}

func TestDeleteCommand_ConfirmSendsTheCursorAppArgoCDNamespaceToTheAPI(t *testing.T) {
	c3IsolateConfig(t)
	for _, tc := range deleteCommandCursorCases {
		srv, log := charAPI(t)
		log.answer("DELETE /api/v1/applications/"+tc.name, http.StatusOK, "{}")
		m := c3Model()
		m.state.Server = &model.Server{BaseURL: srv.URL, Token: "char-token"}
		m.state.Navigation.SelectedIdx = tc.cursor
		deleteCommandEnter(t, m, "delete")
		_, cmd := m.handleKeyMsg(charKey("y"))
		if cmd == nil {
			t.Fatalf("cursor %d: the confirm key returned no command", tc.cursor)
		}
		charRunWithTimeout(t, cmd)
		got := deleteRequestNamespaces(t, log, tc.name)
		if len(got) != 1 || got[0] != tc.appNamespace {
			t.Errorf("cursor %d (%s): DELETE appNamespace %q, want [%q]", tc.cursor, tc.name, got, tc.appNamespace)
		}
	}
}

func deleteRequestNamespaces(t *testing.T, log *charAPILog, name string) []string {
	t.Helper()
	var namespaces []string
	for _, r := range log.Requests() {
		if r.Method != http.MethodDelete || r.Path != "/api/v1/applications/"+name {
			continue
		}
		query, err := url.ParseQuery(r.Query)
		if err != nil {
			t.Fatalf("parse query %q: %v", r.Query, err)
		}
		namespaces = append(namespaces, query.Get("appNamespace"))
	}
	return namespaces
}

func TestDeleteCommand_NamedAppStoresArgoCDNamespaceOfFirstNameMatch(t *testing.T) {
	c3IsolateConfig(t)
	for _, tc := range []struct{ typed, appNamespace string }{
		{"delete api", "argocd"},
		{"delete web", "team-a"},
	} {
		m := c3Model()
		deleteCommandEnter(t, m, tc.typed)
		if got := deleteDialogNamespace(m); got != tc.appNamespace {
			t.Errorf(":%s: dialog namespace %q, want %q", tc.typed, got, tc.appNamespace)
		}
	}
}
