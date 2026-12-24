package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/tui/clipboard"
)

func r312StartupMessages(t *testing.T, m *Model) []tea.Msg {
	t.Helper()
	tandemKeepTheme(t)
	commands, ok := m.Init()().(tea.BatchMsg)
	if !ok {
		t.Fatal("Init does not start several commands")
	}
	var messages []tea.Msg
	for _, command := range commands {
		messages = append(messages, command())
	}
	return messages
}

func TestR312_StartupWithAServerShowsTheLoadingModalAndChecksTheLogin(t *testing.T) {
	server, _ := charAPI(t)
	noUpdateCheck := false
	cfg := config.GetDefaultConfig()
	cfg.Updates.CheckEnabled = &noUpdateCheck
	m := NewModel(cfg)
	m.state.Server = &model.Server{BaseURL: server.URL, Token: "tok"}

	messages := r312StartupMessages(t, m)

	for _, want := range []tea.Msg{
		model.SetInitialLoadingMsg{Loading: true},
		model.AuthValidationResultMsg{Mode: model.ModeLoading, Username: "char-user"},
	} {
		if !slices.Contains(messages, want) {
			t.Errorf("messages = %+v, want %+v among them", messages, want)
		}
	}
}

func TestR312_StartupWithoutAServerAsksForLoginAndSchedulesTheUpdateCheck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := NewModel(config.GetDefaultConfig())
		service := &l8UpdateService{}
		m.updateService = service
		started := time.Now()

		messages := r312StartupMessages(t, m)

		if !slices.Contains(messages, tea.Msg(model.AuthValidationResultMsg{Mode: model.ModeAuthRequired})) {
			t.Errorf("messages = %+v, want a login request among them", messages)
		}
		if slices.Contains(messages, tea.Msg(model.SetInitialLoadingMsg{Loading: true})) {
			t.Error("the loading modal shows without a server")
		}
		if waited := service.checkedAt.Sub(started); waited != 5*time.Second {
			t.Errorf("the update check ran after %s, want 5s", waited)
		}
	})
}

func TestR312_StartupUsesTheConfiguredCopyCommand(t *testing.T) {
	tandemKeepTheme(t)
	original := clipboard.GetCopyCommand()
	t.Cleanup(func() { clipboard.SetCopyCommand(original) })
	cfg := config.GetDefaultConfig()
	cfg.Clipboard.CopyCommand = "r312-copy"

	NewModel(cfg).Init()

	if got := clipboard.GetCopyCommand(); got != "r312-copy" {
		t.Errorf("copy command = %q, want r312-copy", got)
	}
}

func TestR312_NewModelUsesTheDefaultUpdateClientAndReportsA60MinuteInterval(t *testing.T) {
	github := &m4Transport{status: http.StatusOK, body: &m4Body{data: strings.NewReader(`{"tag_name":"v0.0.0"}`)}}
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = github

	info, err := NewModel(nil).updateService.CheckForUpdates("v1.0.0")

	if err != nil {
		t.Fatal(err)
	}
	if info.CheckIntervalMin != 60 {
		t.Errorf("CheckIntervalMin = %d, want 60", info.CheckIntervalMin)
	}
	want := []string{"GET https://api.github.com/repos/darksworm/argonaut/releases/latest deadline=30s"}
	if !slices.Equal(github.requests, want) {
		t.Errorf("requests = %q, want %q", github.requests, want)
	}
}
