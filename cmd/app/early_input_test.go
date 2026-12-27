//go:build unix

package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/services"
)

func startingModel(t *testing.T) *Model {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, charAppListJSON(charApps()))
	}))
	t.Cleanup(srv.Close)
	m := NewModel(nil)
	m.ready = true
	m.state.Server = &model.Server{BaseURL: srv.URL, Token: "tok"}
	m.state.Modals.InitialLoading = true
	m.watchChan = make(chan services.ArgoApiEvent)
	return m
}

func typed(m *Model, keys string) *Model {
	for _, key := range keys {
		m, _ = updated(m, testKeyMsg(string(key)))
	}
	return m
}

func requireOpenCommand(t *testing.T, m *Model, want string) {
	t.Helper()
	if m.state.Mode != model.ModeCommand || m.inputComponents.GetCommandValue() != want {
		t.Fatalf("mode %s with command %q, want the command line open with %q",
			m.state.Mode, m.inputComponents.GetCommandValue(), want)
	}
}

func TestACommandBegunWhileTheFirstAppListLoadsStaysOpen(t *testing.T) {
	m := startingModel(t)
	m.state.Mode = model.ModeLoading
	m = typed(m, ":ap")

	m, afterLoad := updated(m, model.AppsLoadedMsg{Apps: charApps()})
	m, _ = updated(m, messageOfType[model.SetModeMsg](t, afterLoad))

	requireOpenCommand(t, m, "ap")
}

func TestACommandBegunBeforeTheLoginCheckAnswersStaysOpenWhileTheAppsLoad(t *testing.T) {
	m := typed(startingModel(t), ":ap")

	m, afterLogin := updated(m, model.AuthValidationResultMsg{Mode: model.ModeLoading})
	m, load := updated(m, messageOfType[model.SetModeMsg](t, afterLogin))
	requireOpenCommand(t, m, "ap")

	m, afterLoad := updated(m, messageOfType[model.AppsLoadedMsg](t, load))
	m, _ = updated(m, messageOfType[model.SetModeMsg](t, afterLoad))
	requireOpenCommand(t, m, "ap")
}

func TestASearchBegunWhileTheFirstAppListLoadsStaysOpen(t *testing.T) {
	m := startingModel(t)
	m.state.Mode = model.ModeLoading
	m = typed(m, "/we")

	m, afterLoad := updated(m, model.AppsLoadedMsg{Apps: charApps()})
	m, _ = updated(m, messageOfType[model.SetModeMsg](t, afterLoad))

	if m.state.Mode != model.ModeSearch || m.inputComponents.GetSearchValue() != "we" {
		t.Fatalf("mode %s with search %q, want the search open with %q",
			m.state.Mode, m.inputComponents.GetSearchValue(), "we")
	}
}

func TestARefusedFirstLoadClosesTheEarlyCommandAndShowsWhy(t *testing.T) {
	for status, want := range map[int]model.Mode{
		http.StatusUnauthorized: model.ModeAuthRequired,
		http.StatusForbidden:    model.ModeError,
	} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			m := typed(startingModel(t), ":ap")
			m.state.Server.BaseURL = newStatusServer(t, status).URL

			m, load := updated(m, model.SetModeMsg{Mode: model.ModeLoading})
			requireOpenCommand(t, m, "ap")
			m = settleLogin(t, m, messagesOf(load)...)

			if m.state.Mode != want {
				t.Fatalf("mode %s, want %s", m.state.Mode, want)
			}
		})
	}
}

func TestAFailedFirstLoadShowsItsErrorAfterEarlyTyping(t *testing.T) {
	loadFailed := model.StructuredErrorMsg{Error: apperrors.New(apperrors.ErrorAPI, "SERVER_ERROR", "Argo CD server error")}
	for name, typeEarly := range map[string]func(*Model) *Model{
		"command line still open": func(m *Model) *Model { return typed(m, ":ap") },
		"command line closed":     func(m *Model) *Model { return afterEsc(typed(m, ":ap")) },
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := updated(typeEarly(startingModel(t)), model.SetModeMsg{Mode: model.ModeLoading})
			m = typeEarly(m)

			m, _ = updated(m, loadFailed)

			if m.state.Mode != model.ModeError {
				t.Fatalf("mode %s, want %s", m.state.Mode, model.ModeError)
			}
		})
	}
}
