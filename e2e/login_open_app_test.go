//go:build e2e && unix

package main

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	paneAsksOften = "[events]\nrefresh_interval = \"50ms\"\n"
	paneAsksOnce  = "[events]\nrefresh_interval = \"0\"\n"
)

type openAppRun struct {
	loginRun
	srv     *loginServer
	expired *atomic.Bool
}

func openAppWithALogin(t *testing.T, tf *TUITestFramework, userOf func(serverURL string) string) *openAppRun {
	t.Helper()
	newSession := renewedToken(tokenMarker + "-new")
	run := &openAppRun{expired: &atomic.Bool{}}
	run.srv = newLoginServer(t, acceptEveryone)
	run.srv.statusForOpenApp = func(r *http.Request) int {
		if run.expired.Load() {
			return acceptOnly(newSession)(r)
		}
		return http.StatusOK
	}
	run.tf, run.fake = tf, newFakeArgocd(t, `wait_for_release
save_new_login "$@"`)
	run.fake.write(t, "new-config", loginConfig(run.srv.URL, "auth-token: "+newSession))
	run.start(t, loginConfig(run.srv.URL, userOf(run.srv.URL)))
	requireAppsLoaded(t, tf)
	openResourceTreeOfTheDemoApp(t, tf)
	if !tf.WaitForScreen("─ Application demo ", 10*time.Second) {
		t.Fatalf("the app did not open with its side pane:\n%s", tf.Screen())
	}
	return run
}

func (run *openAppRun) requireRenewalAndApps(t *testing.T) {
	t.Helper()
	if !run.tf.WaitForPlain(renewalNotice, 10*time.Second) {
		t.Fatalf("the screen never showed %q:\n%s", renewalNotice, run.tf.Screen())
	}
	run.fake.write(t, "release", "")
	requireAppsLoaded(t, run.tf)
	if strings.Contains(run.tf.SnapshotPlain(), "AUTHENTICATION REQUIRED") {
		t.Error("the login screen appeared")
	}
	run.requireOneCall(t, renewalOf(run.srv))
	run.requireNoTokenLeft(t)
}

func TestALoginThatExpiresWhileAnAppIsOpenIsRenewedWithoutAKeyPress(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	tf.extraConfig = paneAsksOften
	t.Cleanup(tf.Cleanup)
	run := openAppWithALogin(t, tf, func(string) string { return renewableUser() })
	run.expired.Store(true)
	run.requireRenewalAndApps(t)
}

func TestARefreshWithAnExpiredLoginRenewsIt(t *testing.T) {
	t.Parallel()
	for _, command := range []string{"refresh", "refresh!"} {
		t.Run(command, func(t *testing.T) {
			t.Parallel()
			tf := NewTUITest(t)
			tf.extraConfig = paneAsksOnce
			t.Cleanup(tf.Cleanup)
			run := openAppWithALogin(t, tf, func(string) string { return renewableUser() })
			run.expired.Store(true)
			if err := tf.OpenCommand(); err != nil {
				t.Fatal(err)
			}
			_ = tf.Send(command + "\r")
			run.requireRenewalAndApps(t)
		})
	}
}

func (run *openAppRun) requireSilentPane(t *testing.T) {
	t.Helper()
	time.Sleep(longEnoughForRequestsInFlightToEnd)
	before := len(run.srv.recorded("/api/v1/applications/demo"))
	time.Sleep(longEnoughForManyPaneRequests)
	if after := len(run.srv.recorded("/api/v1/applications/demo")); after != before {
		t.Errorf("the pane sent %d requests behind the login screen", after-before)
	}
}

func TestALoginThatCannotBeRenewedOpensTheLoginScreenWhileAnAppIsOpen(t *testing.T) {
	t.Parallel()
	for name, userOf := range map[string]func(string) string{
		"password": func(string) string { return "auth-token: " + expiredToken(passwordIssuer) },
		"shipped Dex": func(serverURL string) string {
			return "auth-token: " + expiredToken(serverURL+"/api/dex") + ", refresh-token: " + tokenMarker + "-refresh"
		},
		"no refresh token": func(string) string { return "auth-token: " + expiredToken(ssoIssuer) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tf := NewTUITest(t)
			tf.extraConfig = paneAsksOften
			t.Cleanup(tf.Cleanup)
			run := openAppWithALogin(t, tf, userOf)
			run.expired.Store(true)
			if !tf.WaitForScreen("[Enter]  log in", 10*time.Second) {
				t.Fatalf("no login screen:\n%s", tf.Screen())
			}
			run.requireSilentPane(t)
			if got := run.fake.calls(t); len(got) != 0 {
				t.Errorf("argocd ran with %q before a key press", got)
			}
		})
	}
}

const (
	longEnoughForRequestsInFlightToEnd = 200 * time.Millisecond
	longEnoughForManyPaneRequests      = 500 * time.Millisecond
)
