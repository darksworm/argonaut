//go:build e2e && unix

package main

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func serverHoldingFirstAnswerOf(t *testing.T, heldPath string) (url string, asked <-chan struct{}, answer func()) {
	t.Helper()
	mock, err := MockArgoServerMultipleApps()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	firstAsked, released := make(chan struct{}), make(chan struct{})
	reportAsked := sync.OnceFunc(func() { close(firstAsked) })
	answer = sync.OnceFunc(func() { close(released) })
	holding := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == heldPath {
			reportAsked()
			select {
			case <-released:
			case <-r.Context().Done():
			}
		}
		mock.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		answer()
		holding.Close()
		mock.Close()
	})
	return holding.URL, firstAsked, answer
}

func TestACommandTypedDuringTheStartRunsOnceTheAppsAreThere(t *testing.T) {
	t.Parallel()
	for name, heldPath := range map[string]string{
		"before the login check answers": "/api/v1/session/userinfo",
		"before the app list arrives":    "/api/v1/applications",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			url, asked, answer := serverHoldingFirstAnswerOf(t, heldPath)
			tf := startedAppWithPatientRequests(t, url)
			requireAsked(t, tf, asked)

			if err := tf.OpenCommand(); err != nil {
				t.Fatal(err)
			}
			_ = tf.Send("apps")
			requireOnScreen(t, tf, "> apps")
			answer()
			requireOnScreen(t, tf, "cluster-a")
			_ = tf.Enter()

			requireOnScreen(t, tf, "app-alpha")
		})
	}
}

func requireAsked(t *testing.T, tf *TUITestFramework, asked <-chan struct{}) {
	t.Helper()
	select {
	case <-asked:
	case <-time.After(renderTimeOnALoadedCIRunner):
		t.Fatalf("the app never sent the request that the server holds:\n%s", tf.Screen())
	}
}

func startedAppWithPatientRequests(t *testing.T, url string) *TUITestFramework {
	t.Helper()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	tf.requestTimeout = "30s"
	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfig(cfgPath, url); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}); err != nil {
		t.Fatalf("start app: %v", err)
	}
	return tf
}

func requireOnScreen(t *testing.T, tf *TUITestFramework, want string) {
	t.Helper()
	if !tf.WaitForScreen(want, renderTimeOnALoadedCIRunner) {
		t.Fatalf("%q is not on the screen:\n%s", want, tf.Screen())
	}
}
