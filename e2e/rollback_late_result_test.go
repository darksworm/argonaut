//go:build e2e && unix

package main

import (
	"strings"
	"testing"
	"time"
)

func TestAFinishedRollbackLeavesANewerRollbackScreenOpen(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	srv := newLoginServer(t, acceptEveryone)
	openTheAppList(t, tf, srv.URL)

	run := &openAppRun{loginRun: loginRun{tf: tf}, srv: srv}
	answerRollback := run.sendARollbackThatWaitsForItsAnswer(t)
	leaveTheLoadingRollbackScreen(t, tf)
	const historyOfTheNewerScreen = "still active"
	_ = tf.Send("R")
	if !tf.WaitForScreen(historyOfTheNewerScreen, 10*time.Second) {
		t.Fatalf("the newer rollback screen did not load:\n%s", tf.Screen())
	}

	answerRollback()
	if !tf.WaitForScreen("Rollback initiated for", 10*time.Second) {
		t.Errorf("the status line does not name the finished rollback:\n%s", tf.Screen())
	}
	if !strings.Contains(tf.Screen(), historyOfTheNewerScreen) {
		t.Errorf("the finished rollback closed the newer rollback screen:\n%s", tf.Screen())
	}
}
