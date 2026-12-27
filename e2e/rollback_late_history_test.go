//go:build e2e && unix

package main

import (
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const loadingHistory = "Loading deployment history"

func holdTheFirstHistoryRequest(t *testing.T, srv *loginServer) (asked <-chan struct{}, answer func()) {
	t.Helper()
	firstAsked, released := make(chan struct{}), make(chan struct{})
	answer = sync.OnceFunc(func() { close(released) })
	t.Cleanup(answer)
	var isLater atomic.Bool
	srv.statusForOpenApp = func(r *http.Request) int {
		if isLater.Swap(true) {
			return http.StatusOK
		}
		close(firstAsked)
		select {
		case <-released:
		case <-r.Context().Done():
		}
		return http.StatusOK
	}
	return firstAsked, answer
}

func openTheAppList(t *testing.T, tf *TUITestFramework, serverURL string) {
	t.Helper()
	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteArgoConfig(cfgPath, serverURL); err != nil {
		t.Fatal(err)
	}
	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}); err != nil {
		t.Fatal(err)
	}
	requireAppsLoaded(t, tf)
	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("apps\r")
	if !tf.WaitForScreen("demo", 10*time.Second) {
		t.Fatalf("the app list did not open:\n%s", tf.Screen())
	}
}

func leaveARollbackScreenThatStillLoads(t *testing.T, tf *TUITestFramework, asked <-chan struct{}) {
	t.Helper()
	_ = tf.Send("R")
	select {
	case <-asked:
	case <-time.After(10 * time.Second):
		t.Fatalf("the rollback screen did not ask for the history:\n%s", tf.Screen())
	}
	leaveTheLoadingRollbackScreen(t, tf)
}

func leaveTheLoadingRollbackScreen(t *testing.T, tf *TUITestFramework) {
	t.Helper()
	if !tf.WaitForScreen(loadingHistory, 10*time.Second) {
		t.Fatalf("the rollback screen does not load:\n%s", tf.Screen())
	}
	_ = tf.Escape()
	if !waitUntil(t, func() bool { return !strings.Contains(tf.Screen(), loadingHistory) }, 10*time.Second) {
		t.Fatalf("the rollback screen did not close:\n%s", tf.Screen())
	}
}

func TestALateHistoryAnswerDoesNotLetARollbackBeSentTwice(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	srv := newLoginServer(t, acceptEveryone)
	asked, answerFirstHistory := holdTheFirstHistoryRequest(t, srv)
	openTheAppList(t, tf, srv.URL)
	leaveARollbackScreenThatStillLoads(t, tf, asked)

	run := &openAppRun{loginRun: loginRun{tf: tf}, srv: srv}
	answerRollback := run.sendARollbackThatWaitsForItsAnswer(t)
	answerFirstHistory()
	time.Sleep(longEnoughForRequestsInFlightToEnd)
	const confirmAndSendAgain = "\ry"
	_ = tf.Send(confirmAndSendAgain)
	time.Sleep(longEnoughForRequestsInFlightToEnd)
	if sent := run.sentRollbacks(); sent != 1 {
		t.Errorf("the rollback was sent %d times, want 1", sent)
	}
	if !strings.Contains(tf.Screen(), loadingHistory) {
		t.Errorf("the rollback that is being sent left the screen:\n%s", tf.Screen())
	}
	answerRollback()
	if !tf.WaitForScreen("─ Application demo ", 10*time.Second) {
		t.Errorf("the finished rollback did not open the app:\n%s", tf.Screen())
	}
}
