package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func withExtraHeaders(t *testing.T, headers http.Header) {
	t.Helper()
	SetExtraHeaders(headers)
	t.Cleanup(func() { SetExtraHeaders(nil) })
}

func headerRecordingServer(t *testing.T, received *http.Header) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*received = r.Header.Clone()
		if r.Header.Get("Accept") == "text/event-stream" {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {}\n\n"))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(server.Close)
	return server
}

func TestExtraHeadersReachEveryRequestMethod(t *testing.T) {
	withExtraHeaders(t, http.Header{"Cf-Access-Token": {"jwt"}, "X-Team": {"a", "b"}})
	var received http.Header
	client := NewClient(&model.Server{BaseURL: headerRecordingServer(t, &received).URL, Token: "argo"})
	ctx := context.Background()

	calls := map[string]func() error{
		"GET":    func() error { _, err := client.Get(ctx, "/api/v1/applications"); return err },
		"POST":   func() error { _, err := client.Post(ctx, "/api/v1/applications", map[string]string{}); return err },
		"PUT":    func() error { _, err := client.Put(ctx, "/api/v1/applications/x", map[string]string{}); return err },
		"PATCH":  func() error { _, err := client.Patch(ctx, "/api/v1/applications/x", map[string]string{}); return err },
		"DELETE": func() error { _, err := client.Delete(ctx, "/api/v1/applications/x"); return err },
		"STREAM": func() error {
			resp, err := client.Stream(ctx, "/api/v1/stream/applications")
			if err == nil {
				resp.Body.Close()
			}
			return err
		},
	}
	for method, call := range calls {
		received = nil
		if err := call(); err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		if got := received.Get("Cf-Access-Token"); got != "jwt" {
			t.Errorf("%s: cf-access-token %q, want jwt", method, got)
		}
		if got := received.Values("X-Team"); len(got) != 2 {
			t.Errorf("%s: X-Team %v, want both values", method, got)
		}
		if got := received.Get("Authorization"); got != "Bearer argo" {
			t.Errorf("%s: Authorization %q, want the Argo CD token", method, got)
		}
	}
}

func TestTheArgoTokenWinsOverAnExtraAuthorizationHeader(t *testing.T) {
	withExtraHeaders(t, http.Header{"Authorization": {"Basic proxy"}})
	var received http.Header
	client := NewClient(&model.Server{BaseURL: headerRecordingServer(t, &received).URL, Token: "argo"})
	if _, err := client.Get(context.Background(), "/api/v1/session/userinfo"); err != nil {
		t.Fatal(err)
	}
	if got := received.Get("Authorization"); got != "Bearer argo" {
		t.Errorf("Authorization %q, want Bearer argo", got)
	}
}

func TestSetExtraHeadersKeepsItsOwnCopy(t *testing.T) {
	headers := http.Header{"X-Team": {"a"}}
	withExtraHeaders(t, headers)
	headers.Set("X-Team", "changed")
	var received http.Header
	client := NewClient(&model.Server{BaseURL: headerRecordingServer(t, &received).URL})
	if _, err := client.Get(context.Background(), "/api/version"); err != nil {
		t.Fatal(err)
	}
	if got := received.Get("X-Team"); got != "a" {
		t.Errorf("X-Team %q, want a", got)
	}
}

func TestParseHeader(t *testing.T) {
	valid := map[string][2]string{
		"cf-access-token: abc.def":    {"cf-access-token", "abc.def"},
		"X-Empty:":                    {"X-Empty", ""},
		"  X-Spaced  :  value  ":      {"X-Spaced", "value"},
		"X-Url: https://example.com/": {"X-Url", "https://example.com/"},
	}
	for raw, want := range valid {
		name, value, err := ParseHeader(raw)
		if err != nil || name != want[0] || value != want[1] {
			t.Errorf("ParseHeader(%q) = %q, %q, %v; want %q, %q", raw, name, value, err, want[0], want[1])
		}
	}
	for _, raw := range []string{"no-colon", ": value", "Bad Name: value", ""} {
		if _, _, err := ParseHeader(raw); err == nil {
			t.Errorf("ParseHeader(%q) accepted a malformed header", raw)
		}
	}
}
