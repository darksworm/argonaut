package api

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	appcontext "github.com/darksworm/argonaut/pkg/context"
	"github.com/darksworm/argonaut/pkg/model"
)

type tandemB2DeadlineRecorder struct {
	requests    int
	deadline    time.Time
	hasDeadline bool
}

func (r *tandemB2DeadlineRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	r.requests++
	r.deadline, r.hasDeadline = req.Context().Deadline()
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}"))}, nil
}

type tandemB2Send func(ctx context.Context, c *Client) error

func tandemB2Sends() map[string]tandemB2Send {
	const path = "/api/v1/applications"
	dropBody := func(_ []byte, err error) error { return err }
	return map[string]tandemB2Send{
		"Get":    func(ctx context.Context, c *Client) error { return dropBody(c.Get(ctx, path)) },
		"Post":   func(ctx context.Context, c *Client) error { return dropBody(c.Post(ctx, path, nil)) },
		"Put":    func(ctx context.Context, c *Client) error { return dropBody(c.Put(ctx, path, nil)) },
		"Patch":  func(ctx context.Context, c *Client) error { return dropBody(c.Patch(ctx, path, nil)) },
		"Delete": func(ctx context.Context, c *Client) error { return dropBody(c.Delete(ctx, path)) },
		"Stream": func(ctx context.Context, c *Client) error {
			stream, err := c.Stream(ctx, path)
			if err != nil {
				return err
			}
			return stream.Body.Close()
		},
	}
}

func tandemB2DeadlineOnTheWire(t *testing.T, ctx context.Context, send tandemB2Send) *tandemB2DeadlineRecorder {
	t.Helper()
	recorder := &tandemB2DeadlineRecorder{}
	client := NewClient(&model.Server{BaseURL: "https://argo.example", Token: "t"})
	client.httpClient.Transport = recorder
	client.streamHTTPClient.Transport = recorder
	if err := send(ctx, client); err != nil {
		t.Fatal(err)
	}
	if recorder.requests != 1 {
		t.Fatalf("the transport saw %d requests, want 1", recorder.requests)
	}
	return recorder
}

func tandemB2CheckCallersDeadline(t *testing.T, ctx context.Context, send tandemB2Send) {
	t.Helper()
	got := tandemB2DeadlineOnTheWire(t, ctx, send)
	want, hasWant := ctx.Deadline()
	if got.hasDeadline != hasWant || !got.deadline.Equal(want) {
		t.Errorf("request deadline %v (set: %v), want the caller's %v (set: %v)", got.deadline, got.hasDeadline, want, hasWant)
	}
}

func TestTandem_TheCallerSetsTheTimeout(t *testing.T) {
	slowOperation, cancel := appcontext.WithMinAPITimeout(context.Background(), appcontext.DefaultTimeouts.API+time.Hour)
	defer cancel()
	callers := map[string]context.Context{
		"caller without a timeout":     context.Background(),
		"caller with a raised minimum": slowOperation,
	}
	checked := 0
	for method, send := range tandemB2Sends() {
		for caller, ctx := range callers {
			t.Run(method+", "+caller, func(t *testing.T) { tandemB2CheckCallersDeadline(t, ctx, send) })
			checked++
		}
	}
	if checked < 12 {
		t.Fatalf("checked %d requests, want at least 12", checked)
	}
}
