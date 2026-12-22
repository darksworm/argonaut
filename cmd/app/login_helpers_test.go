//go:build unix

package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
)

const loginMarker = "MARKER-7f3a9c"

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func captureDebugLogs(t *testing.T) *lockedBuffer {
	t.Helper()
	logs := &lockedBuffer{}
	old := cblog.Default()
	cblog.SetDefault(cblog.NewWithOptions(logs, cblog.Options{Level: cblog.DebugLevel}))
	t.Cleanup(func() { cblog.SetDefault(old) })
	return logs
}

func messagesOf(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	batch, isBatch := msg.(tea.BatchMsg)
	if !isBatch {
		return []tea.Msg{msg}
	}
	var msgs []tea.Msg
	for _, part := range batch {
		msgs = append(msgs, messagesOf(part)...)
	}
	return msgs
}

func messageOfType[T any](t *testing.T, cmd tea.Cmd) T {
	t.Helper()
	msgs := messagesOf(cmd)
	for _, msg := range msgs {
		if wanted, ok := msg.(T); ok {
			return wanted
		}
	}
	var none T
	t.Fatalf("got messages %#v, want a %T", msgs, none)
	return none
}

func updated(m *Model, msg tea.Msg) (*Model, tea.Cmd) {
	next, cmd := m.Update(msg)
	return next.(*Model), cmd
}

var toolsOfTheTestRun = os.Getenv("PATH")

func putFakeArgocdOnPath(t *testing.T, script string) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "argocd"), []byte("#!/bin/sh\nPATH='"+toolsOfTheTestRun+"'\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
}

func loginConfigYAML(serverURL, prodUser, devUser string) string {
	return "current-context: prod\ncontexts:\n" +
		"  - {name: prod, server: '" + serverURL + "', user: prod}\n" +
		"  - {name: dev, server: dev.example.com, user: dev}\n" +
		"  - {name: pf, server: port-forward, user: pf}\n" +
		"servers:\n" +
		"  - {server: '" + serverURL + "'}\n" +
		"  - {server: dev.example.com, insecure: true}\n" +
		"  - {server: port-forward, plain-text: true}\n" +
		"users:\n" +
		"  - {name: prod, " + prodUser + "}\n" +
		"  - {name: dev, " + devUser + "}\n" +
		"  - {name: pf, " + prodUser + "}\n"
}

func writeLoginConfig(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func loginTestModel(t *testing.T, content string) *Model {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config")
	writeLoginConfig(t, path, content)
	m := s0Model()
	m.argoConfigPath = path
	m.currentContextName = "prod"
	m.state.Server = &model.Server{BaseURL: "https://prod.example.com", Token: loginMarker}
	return m
}

func modelOnAuthScreen(t *testing.T, content string) *Model {
	t.Helper()
	m, cmd := updated(loginTestModel(t, content), model.SetModeMsg{Mode: model.ModeAuthRequired})
	m, _ = updated(m, messageOfType[loginOfferMsg](t, cmd))
	return m
}

func rejectedWithStatus(status int) *apperrors.ArgonautError {
	return apperrors.New(apperrors.ErrorAuth, "UNAUTHORIZED", "rejected").WithContext("statusCode", status)
}

func wrappedByTheServiceLayer(cause *apperrors.ArgonautError) *apperrors.ArgonautError {
	return apperrors.Wrap(fmt.Errorf("failed to list applications: %w", cause), apperrors.ErrorAPI, "LIST_APPS_FAILED", "Failed to list applications")
}

func screenLines(m *Model) []string {
	return strings.Split(stripANSI(m.renderAuthRequiredView()), "\n")
}
