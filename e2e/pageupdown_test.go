//go:build e2e && unix

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

func MockArgoServerManyApps(numApps int) (*httptest.Server, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{}`))
	})
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var items []string
		for i := 1; i <= numApps; i++ {
			name := fmt.Sprintf("app-%02d", i)
			items = append(items, fmt.Sprintf(
				`{"metadata":{"name":"%s","namespace":"argocd"},"spec":{"project":"default","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}`,
				name,
			))
		}
		_, _ = w.Write([]byte(wrapListResponse(`[`+strings.Join(items, ",")+`]`, "1000")))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":"e2e"}`))
	})
	mux.HandleFunc("/api/v1/applications/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/resource-tree") {
			_, _ = w.Write([]byte(`{"nodes":[]}`))
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("/api/v1/stream/applications", func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(sseEvent(`{"result":{"type":"MODIFIED","application":{"metadata":{"name":"app-01","namespace":"argocd"},"spec":{"project":"default","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}}}`)))
		if fl != nil {
			fl.Flush()
		}
	})
	srv := httptest.NewServer(mux)
	return srv, nil
}

func extractCursorPosition(screen string) int {
	reWithTotal := regexp.MustCompile(`Ready • (\d+)/(\d+)`)

	if match := reWithTotal.FindStringSubmatch(screen); match != nil {
		var pos int
		fmt.Sscanf(match[1], "%d", &pos)
		return pos
	}

	reSimple := regexp.MustCompile(`Ready • (\d+)`)
	if match := reSimple.FindStringSubmatch(screen); match != nil {
		var pos int
		fmt.Sscanf(match[1], "%d", &pos)
		return pos
	}

	return 0
}

func waitForCursorPosition(tf *TUITestFramework, minPos int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	var lastPos int
	var iterations int
	for time.Now().Before(deadline) {
		screen := tf.Screen()
		pos := extractCursorPosition(screen)
		lastPos = pos
		iterations++
		if pos >= minPos {
			return true
		}
		time.Sleep(25 * time.Millisecond)
	}
	tf.t.Logf("waitForCursorPosition timed out after %d iterations: wanted >= %d, last saw %d", iterations, minPos, lastPos)
	return false
}

func waitForCursorPositionExact(tf *TUITestFramework, target int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		pos := extractCursorPosition(tf.Screen())
		if pos == target {
			return true
		}
		time.Sleep(25 * time.Millisecond)
	}
	return false
}

func navigateToApps(t *testing.T, tf *TUITestFramework) {
	t.Helper()
	if !tf.WaitForPlain("cluster-a", 5*time.Second) {
		snap := tf.SnapshotPlain()
		t.Fatalf("clusters not ready\nSnapshot:\n%s", snap)
	}
	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("ns default")
	_ = tf.Enter()
	if !tf.WaitForPlain("default", 5*time.Second) {
		snap := tf.SnapshotPlain()
		t.Fatalf("namespace not ready\nSnapshot:\n%s", snap)
	}
	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("apps")
	_ = tf.Enter()
	if !tf.WaitForPlain("app-01", 5*time.Second) {
		snap := tf.SnapshotPlain()
		t.Fatalf("apps not ready\nSnapshot:\n%s", snap)
	}
}

func TestPageDownFromStart(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerManyApps(35)
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfig(cfgPath, srv.URL); err != nil {
		t.Fatalf("write config: %v", err)
	}

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}); err != nil {
		t.Fatalf("start app: %v", err)
	}

	navigateToApps(t, tf)

	if !waitForCursorPositionExact(tf, 1, 3*time.Second) {
		screen := tf.Screen()
		t.Fatalf("expected cursor at position 1 initially, got %d\nScreen:\n%s", extractCursorPosition(screen), screen)
	}

	_ = tf.Send("\x1b[6~")

	const lessThanOnePageInAnyViewport = 10
	if !waitForCursorPosition(tf, lessThanOnePageInAnyViewport, 5*time.Second) {
		screen := tf.Screen()
		t.Fatalf("expected cursor position >= 10 after PageDown, got %d\nScreen:\n%s", extractCursorPosition(screen), screen)
	}
}

func TestPageDownAtEnd(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerManyApps(35)
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfig(cfgPath, srv.URL); err != nil {
		t.Fatalf("write config: %v", err)
	}

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}); err != nil {
		t.Fatalf("start app: %v", err)
	}

	navigateToApps(t, tf)

	const pageDownsWithTheLastPastTheEnd = "\x1b[6~\x1b[6~\x1b[6~\x1b[6~"
	_ = tf.Send(pageDownsWithTheLastPastTheEnd)
	if !tf.WaitForPlain("app-35", 2*time.Second) {
		snap := tf.SnapshotPlain()
		t.Fatalf("expected app-35 to be visible after PageDown to end\nSnapshot:\n%s", snap)
	}
}

func TestPageUpFromEnd(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerManyApps(35)
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfig(cfgPath, srv.URL); err != nil {
		t.Fatalf("write config: %v", err)
	}

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}); err != nil {
		t.Fatalf("start app: %v", err)
	}

	navigateToApps(t, tf)

	_ = tf.Send("\x1b[6~\x1b[6~\x1b[6~")
	if !tf.WaitForPlain("app-35", 2*time.Second) {
		snap := tf.SnapshotPlain()
		t.Fatalf("expected app-35 to be visible before PageUp\nSnapshot:\n%s", snap)
	}

	_ = tf.Send("\x1b[5~")
	if !waitUntil(t, func() bool { return extractCursorPosition(tf.Screen()) <= 10 }, 2*time.Second) {
		screen := tf.Screen()
		t.Fatalf("expected cursor position <= 10 after PageUp from end, got %d\nScreen:\n%s", extractCursorPosition(screen), screen)
	}
}

func TestPageUpAtStart(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerManyApps(35)
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfig(cfgPath, srv.URL); err != nil {
		t.Fatalf("write config: %v", err)
	}

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}); err != nil {
		t.Fatalf("start app: %v", err)
	}

	navigateToApps(t, tf)

	if !waitForCursorPositionExact(tf, 1, 2*time.Second) {
		screen := tf.Screen()
		t.Fatalf("expected cursor at position 1 initially, got %d\nScreen:\n%s", extractCursorPosition(screen), screen)
	}

	_ = tf.Send("\x1b[6~")
	if !waitForCursorPosition(tf, 10, 3*time.Second) {
		screen := tf.Screen()
		t.Fatalf("expected cursor >= 10 after PageDown (sanity check), got %d\nScreen:\n%s", extractCursorPosition(screen), screen)
	}

	_ = tf.Send("\x1b[5~\x1b[5~\x1b[5~")
	if !waitForCursorPositionExact(tf, 1, 3*time.Second) {
		screen := tf.Screen()
		t.Fatalf("expected cursor at position 1 after PageUp from middle, got %d\nScreen:\n%s", extractCursorPosition(screen), screen)
	}
}

func TestPageUpDownRoundTrip(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerManyApps(35)
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfig(cfgPath, srv.URL); err != nil {
		t.Fatalf("write config: %v", err)
	}

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}); err != nil {
		t.Fatalf("start app: %v", err)
	}

	navigateToApps(t, tf)

	if !waitForCursorPositionExact(tf, 1, 3*time.Second) {
		screen := tf.Screen()
		t.Fatalf("expected cursor at position 1 initially, got %d\nScreen:\n%s", extractCursorPosition(screen), screen)
	}

	_ = tf.Send("\x1b[6~")
	if !waitForCursorPosition(tf, 10, 5*time.Second) {
		screen := tf.Screen()
		t.Fatalf("expected cursor position >= 10 after PageDown, got %d\nScreen:\n%s", extractCursorPosition(screen), screen)
	}

	_ = tf.Send("\x1b[5~")

	if !waitForCursorPositionExact(tf, 1, 5*time.Second) {
		screen := tf.Screen()
		t.Fatalf("expected cursor at position 1 after PageDown+PageUp round trip, got %d\nScreen:\n%s", extractCursorPosition(screen), screen)
	}
}
