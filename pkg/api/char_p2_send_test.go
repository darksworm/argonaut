package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/darksworm/argonaut/pkg/model"
)

// Fix-round characterization for slice P2: a watch waits on a full channel
// instead of dropping events, and the raw status fallback handles a status
// object with only 2 keys.

const p2SlowEvents = 5

// p2SlowBody holds p2SlowEvents events in one read, then signals when the watch
// reads EOF. A watch that drops events instead of waiting reaches EOF at once.
func p2SlowBody(events []string, eof chan<- struct{}) *p2Body {
	return &p2Body{steps: []p2Step{
		{data: strings.Join(events, "\n\n") + "\n\n"},
		{err: io.EOF, then: func() { close(eof) }},
	}}
}

// p2DrainLate starts reading ch only after the watch reached EOF or 200 ms
// passed, and returns what it read once done is closed.
func p2DrainLate[T any](ch <-chan T, eof, done <-chan struct{}) []T {
	select {
	case <-eof:
	case <-time.After(200 * time.Millisecond):
	}
	var got []T
	for {
		select {
		case v := <-ch:
			got = append(got, v)
		case <-done:
			return got
		}
	}
}

func p2WaitDone(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("watch did not return")
	}
}

func TestChar_P2_WatchApps_SlowConsumer(t *testing.T) {
	logs := p2CaptureLogs(t)
	var events []string
	for i := 1; i <= p2SlowEvents; i++ {
		events = append(events, p2AppEvent("MODIFIED", p2App(fmt.Sprintf("app-%d", i), "argocd", "Synced/Healthy")))
	}
	eof, done := make(chan struct{}), make(chan struct{})
	w := &p2Wire{body: p2SlowBody(events, eof)}
	ch := make(chan ApplicationWatchEvent)
	var err error
	go func() {
		defer close(done)
		err = p2StreamService(w).WatchApplicationsWithOptions(context.Background(), ch, nil)
	}()

	got := p2DrainLate(ch, eof, done)
	p2WaitDone(t, done)

	run := p2AppRun{events: got, err: err}
	p2Golden(t, "watch_apps_slow_consumer", fmt.Sprintf("%sbody reads: %d closed: %v\nlogs:\n%s", run, w.body.reads, w.body.closed, p2Logs(logs, "")))
}

func TestChar_P2_WatchTree_SlowConsumer(t *testing.T) {
	logs := p2CaptureLogs(t)
	var events []string
	for i := 1; i <= p2SlowEvents; i++ {
		events = append(events, p2TreeEvent(fmt.Sprintf("Pod/web-%d", i)))
	}
	eof, done := make(chan struct{}), make(chan struct{})
	w := &p2Wire{body: p2SlowBody(events, eof)}
	out := make(chan ResourceTree)
	var err error
	go func() {
		defer close(done)
		err = p2StreamService(w).WatchResourceTree(context.Background(), "guestbook", "argocd", out)
	}()

	got := p2DrainLate(out, eof, done)
	p2WaitDone(t, done)

	run := p2TreeRun{trees: got, err: err}
	p2Golden(t, "watch_tree_slow_consumer", fmt.Sprintf("%sbody reads: %d closed: %v\nlogs:\n%s", run, w.body.reads, w.body.closed, p2Logs(logs, "")))
}

func TestChar_P2_ListApplicationsWithMeta_TwoKeyStatus(t *testing.T) {
	items := []string{
		// 2-key status objects: the typed decode lets the later key win, the raw
		// fallback reads the exact key.
		`{"metadata":{"name":"two-key-sync"},"status":{"sync":{"status":"Synced"},"SYNC":{"status":""}}}`,
		`{"metadata":{"name":"two-key-health"},"status":{"health":{"status":"Healthy"},"HEALTH":{"status":""}}}`,
		`{"metadata":{"name":"one-key"},"status":{"sync":{"status":"OutOfSync"}}}`,
	}
	srv, _ := p2ListServer(t, http.StatusOK, `{"metadata":{"resourceVersion":"3"},"items":[`+strings.Join(items, ",")+`]}`)
	svc := NewApplicationService(&model.Server{BaseURL: srv.URL, Token: "p2-token"})

	res, err := svc.ListApplicationsWithMeta(context.Background())

	p2Golden(t, "list_two_key_status", p2RenderList(res, err))
}
