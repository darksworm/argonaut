//go:build e2e && unix

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

const kubectlWhoseTunnelMoves = `#!/bin/sh
dir='%s'
case "$1" in
get) echo argocd-server-abc123 ;;
port-forward)
	if [ -e "$dir/first-tunnel" ]; then
		port=%d up="$dir/first-tunnel"
	else
		port=%d up="$dir/second-tunnel"
	fi
	echo "Forwarding from 127.0.0.1:$port -> 8080"
	while [ -e "$up" ]; do sleep 0.05; done
	exit 1 ;;
esac
`

type movingTunnel struct{ dir string }

func newMovingTunnel(t *testing.T, firstPort, secondPort int) movingTunnel {
	t.Helper()
	tunnel := movingTunnel{dir: t.TempDir()}
	for name, content := range map[string]string{
		"first-tunnel":  "",
		"second-tunnel": "",
		"kubectl":       fmt.Sprintf(kubectlWhoseTunnelMoves, tunnel.dir, firstPort, secondPort),
	} {
		if err := os.WriteFile(filepath.Join(tunnel.dir, name), []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return tunnel
}

func (tunnel movingTunnel) lose(t *testing.T) {
	t.Helper()
	if err := os.Remove(filepath.Join(tunnel.dir, "first-tunnel")); err != nil {
		t.Fatal(err)
	}
}

type requestLog struct {
	mu    sync.Mutex
	paths []string
}

func (l *requestLog) add(r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.paths = append(l.paths, r.URL.Path)
}

func (l *requestLog) seen() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.paths)
}

func argoServerThatMovesTheAppTo(t *testing.T, listed, streamed string) (*httptest.Server, *requestLog) {
	t.Helper()
	mock, err := MockArgoServer()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mock.Close)
	app := func(cluster string) string {
		return `{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"` + cluster + `","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}`
	}
	requests := &requestLog{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.add(r)
		switch r.URL.Path {
		case "/api/v1/applications":
			_, _ = w.Write([]byte(wrapListResponse("["+app(listed)+"]", "1000")))
		case "/api/v1/stream/applications":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte(sseEvent(`{"result":{"type":"MODIFIED","application":` + app(streamed) + `}}`)))
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		default:
			mock.Config.Handler.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(srv.CloseClientConnections)
	return srv, requests
}

func startAppThrough(t *testing.T, tunnel movingTunnel) *TUITestFramework {
	t.Helper()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteArgoConfigPortForward(cfgPath, "test-token"); err != nil {
		t.Fatal(err)
	}
	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath},
		"PATH="+tunnel.dir+":"+os.Getenv("PATH"),
		"ARGONAUT_PF_RECONNECT_DELAY=50ms",
		"ARGONAUT_WATCH_RECONNECT_DELAY=50ms",
	); err != nil {
		t.Fatal(err)
	}
	return tf
}

func TestPortForward_ReconnectOnAnotherPortMovesTheSession(t *testing.T) {
	t.Parallel()
	oldPort, toOldPort := argoServerThatMovesTheAppTo(t, "cluster-a", "cluster-a")
	newPort, toNewPort := argoServerThatMovesTheAppTo(t, "cluster-b", "cluster-c")
	tunnel := newMovingTunnel(t, extractPortFromURL(oldPort.URL), extractPortFromURL(newPort.URL))

	tf := startAppThrough(t, tunnel)
	if !tf.WaitForScreen("cluster-a", 10*time.Second) {
		t.Fatal("the first tunnel shows no apps")
	}

	tunnel.lose(t)
	oldPort.CloseClientConnections()

	if !tf.WaitForScreen("cluster-c", 10*time.Second) {
		t.Fatalf("no watch event came through the new port; it got %q", toNewPort.seen())
	}
	if !slices.Contains(toNewPort.seen(), "/api/v1/applications") {
		t.Errorf("the new port got %q, want an app list request", toNewPort.seen())
	}
	beforeTheMove := toOldPort.seen()
	const longEnoughForSeveralWatchReconnects = 500 * time.Millisecond
	time.Sleep(longEnoughForSeveralWatchReconnects)
	if late := toOldPort.seen()[len(beforeTheMove):]; len(late) > 0 {
		t.Errorf("the old port still got %q after the reconnect", late)
	}
}
