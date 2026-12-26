package main

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
)

var diffsOfWeb = map[string]func(m *Model) tea.Cmd{
	"app diff":      func(m *Model) tea.Cmd { return m.startDiffSession("web", nil) },
	"resource diff": func(m *Model) tea.Cmd { return m.startResourceDiffSession(ResourceIdentifier{AppName: "web"}) },
}

func diffErrorScreen(t *testing.T, server *model.Server, startDiff func(m *Model) tea.Cmd) string {
	t.Helper()
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = 200
	m.state.Terminal.Rows = 40
	m.state.Apps = charApps()
	m.state.Server = server
	msg := startDiff(m)()
	failure, ok := msg.(model.ApiErrorMsg)
	if !ok {
		t.Fatalf("got %T, want an ApiErrorMsg", msg)
	}
	_, showError := m.Update(failure)
	m.Update(showError())
	return strings.Join(strings.FieldsFunc(ansi.Strip(m.View().Content), isScreenFrame), "\n")
}

func isScreenFrame(r rune) bool { return strings.ContainsRune("│╭╮╰╯─\n", r) }

func diffErrorMessage(t *testing.T, server *model.Server, startDiff func(m *Model) tea.Cmd) string {
	t.Helper()
	screen := diffErrorScreen(t, server, startDiff)
	_, body, _ := strings.Cut(screen, "Message:")
	message, _, found := strings.Cut(body, "Time: ")
	if !found {
		t.Fatalf("no error message on the screen:\n%s", screen)
	}
	return strings.Join(strings.Fields(message), " ")
}

func TestDiffThatCannotLoad_ShowsOnlyTheReasonOfTheServer(t *testing.T) {
	a1ShortDelays(t)
	for name, answer := range map[string]struct {
		status int
		body   string
		reason string
	}{
		"403":                   {http.StatusForbidden, a1ArgoError(7, "permission denied: applications, get, default/web"), "permission denied: applications, get, default/web"},
		"404":                   {http.StatusNotFound, a1ArgoError(5, "applications.argoproj.io \"web\" not found"), "applications.argoproj.io \"web\" not found"},
		"500":                   {http.StatusInternalServerError, a1ArgoError(13, "error getting cached app state"), "error getting cached app state"},
		"503 in plain text":     {http.StatusServiceUnavailable, "upstream connect error\n", "ArgoCD server error: upstream connect error"},
		"502 with an HTML page": {http.StatusBadGateway, "<html><h1>502 Bad Gateway</h1></html>", "ArgoCD server error"},
		"500 with a JSON list":  {http.StatusInternalServerError, "[1]", "ArgoCD server error"},
	} {
		for diff, startDiff := range diffsOfWeb {
			t.Run(diff+" "+name, func(t *testing.T) {
				server, apiLog := charAPI(t)
				apiLog.answer("GET /api/v1/applications/web/managed-resources", answer.status, answer.body)

				message := diffErrorMessage(t, &model.Server{BaseURL: server.URL, Token: "t"}, startDiff)

				if message != "Failed to load diffs: "+answer.reason {
					t.Errorf("the screen says %q, want the reason %q", message, answer.reason)
				}
			})
		}
	}
}

func useServerThatStallsAfter(t *testing.T, sent string) *model.Server {
	t.Helper()
	api.SetHTTPClient(&http.Client{Transport: &http.Transport{
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			near, far := net.Pipe()
			go func() {
				defer far.Close()
				requests := bufio.NewReader(far)
				if _, err := http.ReadRequest(requests); err != nil {
					return
				}
				_, _ = io.WriteString(far, sent)
				_, _ = io.Copy(io.Discard, requests)
			}()
			return near, nil
		},
	}})
	t.Cleanup(func() { api.SetHTTPClient(nil) })
	return &model.Server{BaseURL: "http://argo.example", Token: "t"}
}

func TestDiffThatTimesOut_SaysSo(t *testing.T) {
	for name, sent := range map[string]string{
		"no answer":              "",
		"answer that never ends": "HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\n{",
	} {
		for diff, startDiff := range diffsOfWeb {
			t.Run(diff+" "+name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					message := diffErrorMessage(t, useServerThatStallsAfter(t, sent), startDiff)

					if !strings.HasPrefix(message, "Failed to load diffs: Request timed out") {
						t.Errorf("the screen says %q, not that the request timed out", message)
					}
				})
			})
		}
	}
}
