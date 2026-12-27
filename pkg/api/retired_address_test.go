package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func countingServer(t *testing.T, answer http.HandlerFunc) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	requests := &atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		answer(w, r)
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { MoveTunnel("", srv.URL) })
	return srv, requests
}

func TestARetryDoesNotReachTheAddressTheTunnelLeft(t *testing.T) {
	var old *httptest.Server
	old, requests := countingServer(t, func(w http.ResponseWriter, r *http.Request) {
		MoveTunnel(old.URL, "http://127.0.0.1:1")
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	_, err := NewClient(&model.Server{BaseURL: old.URL, Token: "secret"}).Get(context.Background(), "/api/version")
	if err == nil {
		t.Error("no error, want the request to fail")
	}
	if got := requests.Load(); got != 1 {
		t.Errorf("the old address got %d requests, want only the one from before the move", got)
	}
}

func TestNoRequestReachesTheAddressTheTunnelLeft(t *testing.T) {
	old, requests := countingServer(t, func(http.ResponseWriter, *http.Request) {})
	client := NewClient(&model.Server{BaseURL: old.URL, Token: "secret"})
	MoveTunnel(old.URL, "http://127.0.0.1:1")
	ctx := context.Background()
	for name, send := range map[string]func() error{
		"get":    func() error { _, err := client.Get(ctx, "/x"); return err },
		"post":   func() error { _, err := client.Post(ctx, "/x", nil); return err },
		"stream": func() error { _, err := client.Stream(ctx, "/x"); return err },
	} {
		if err := send(); err == nil {
			t.Errorf("%s: no error, want a refusal", name)
		}
	}
	if got := requests.Load(); got != 0 {
		t.Errorf("the old address got %d requests, want none", got)
	}
}

func TestAReconnectOnTheSameAddressNeverRefusesIt(t *testing.T) {
	const address = "http://127.0.0.1:1"
	reconnected := make(chan struct{})
	go func() {
		defer close(reconnected)
		for range 100_000 {
			MoveTunnel(address, address)
		}
	}()
	for {
		select {
		case <-reconnected:
			return
		default:
			if err := refuseRetiredAddress(address); err != nil {
				t.Error(err)
				<-reconnected
				return
			}
		}
	}
}

func TestATunnelMayComeBackToAnAddressItLeft(t *testing.T) {
	srv, requests := countingServer(t, func(http.ResponseWriter, *http.Request) {})
	const inBetween = "http://127.0.0.1:1"
	t.Cleanup(func() { MoveTunnel("", inBetween) })
	MoveTunnel(srv.URL, inBetween)
	MoveTunnel(inBetween, srv.URL)
	if _, err := NewClient(&model.Server{BaseURL: srv.URL}).Get(context.Background(), "/x"); err != nil {
		t.Error(err)
	}
	if got := requests.Load(); got != 1 {
		t.Errorf("the address got %d requests, want 1", got)
	}
}
