package main

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/api"
	appcontext "github.com/darksworm/argonaut/pkg/context"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/trust"
)

func useServerThatNeverAnswers(t *testing.T) *model.Server {
	t.Helper()
	client, _ := trust.NewHTTP(nil, nil, tls.VersionTLS12, 0)
	client.Transport.(*http.Transport).DialContext = func(context.Context, string, string) (net.Conn, error) {
		near, far := net.Pipe()
		go func() {
			defer far.Close()
			_, _ = io.Copy(io.Discard, far)
		}()
		return near, nil
	}
	api.SetHTTPClient(client)
	t.Cleanup(func() { api.SetHTTPClient(nil) })
	return &model.Server{BaseURL: "http://argo.example", Token: "t"}
}

func expectGivesUpAfter(t *testing.T, want time.Duration, run func() tea.Msg) (failure tea.Msg) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		failure = run()
		if took := time.Since(start); took != want {
			t.Errorf("gave up after %v, want %v", took, want)
		}
	})
	return failure
}

func TestSlowOperations_KeepTheirOwnMinimumAboveTheConfiguredTimeout(t *testing.T) {
	keepRequestTimeouts(t)
	appcontext.SetRequestTimeout(10 * time.Second)
	server := useServerThatNeverAnswers(t)
	for name, c := range map[string]struct {
		minimum time.Duration
		run     func() tea.Msg
		failure []string
	}{
		"rollback":      {60 * time.Second, rollbackExecution{server: server, request: model.RollbackRequest{Name: "web"}}.run, []string{"Failed to rollback application: ", "timed out after 1m0s"}},
		"app diff":      {45 * time.Second, appDiffSession{server: server, appName: "web"}.run, []string{"Failed to load diffs: "}},
		"resource diff": {45 * time.Second, resourceDiffSession{server: server, res: ResourceIdentifier{AppName: "web"}}.run, []string{"Failed to load diffs: "}},
		"rollback diff": {45 * time.Second, rollbackDiffSession{server: server, appName: "web", revision: "abc"}.run, []string{"Failed to load manifests at abc: ", "timed out after 45s"}},
	} {
		t.Run(name, func(t *testing.T) {
			failed, ok := expectGivesUpAfter(t, c.minimum, c.run).(model.ApiErrorMsg)
			if !ok {
				t.Fatal("want an ApiErrorMsg")
			}
			for _, part := range c.failure {
				if !strings.Contains(failed.Message, part) {
					t.Errorf("got %q, want it to say %q", failed.Message, part)
				}
			}
		})
	}
}

func TestRollback_ThatNeverEndsNamesTheMinuteItWaited(t *testing.T) {
	server := useServerThatNeverAnswers(t)
	msg := expectGivesUpAfter(t, time.Minute, rollbackExecution{server: server, request: model.RollbackRequest{Name: "web"}}.run)
	if failed, ok := msg.(model.ApiErrorMsg); !ok || !strings.Contains(failed.Message, "timed out after 1m0s") {
		t.Errorf("got %+v, want a failure that names 1m0s", msg)
	}
}

func TestTerminate_WaitsForTheConfiguredTimeoutButAtLeastThirtySeconds(t *testing.T) {
	keepRequestTimeouts(t)
	server := useServerThatNeverAnswers(t)
	for configured, want := range map[time.Duration]time.Duration{10 * time.Second: 30 * time.Second, 50 * time.Second: 50 * time.Second} {
		t.Run(configured.String(), func(t *testing.T) {
			appcontext.SetRequestTimeout(configured)
			batch := terminateBatch{server: server, targets: []model.AppActionTarget{{AppName: "web"}}}
			failed := expectGivesUpAfter(t, want, batch.run).(model.TerminateCompletedMsg).Failed
			if len(failed) != 1 || !strings.Contains(failed[0].Reason, "timed out after "+want.String()) {
				t.Errorf("failures %+v, want 1 that names %v", failed, want)
			}
		})
	}
}
