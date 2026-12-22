package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

type authHeaderRecorder struct{ headers []http.Header }

func (rec *authHeaderRecorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rec.headers = append(rec.headers, r.Header.Clone())
	_, _ = w.Write([]byte("{}"))
}

func sendOneRequestOfEachKind(t *testing.T, token string) []http.Header {
	t.Helper()
	rec := &authHeaderRecorder{}
	srv := httptest.NewServer(rec)
	defer srv.Close()
	client := NewClient(&model.Server{BaseURL: srv.URL, Token: token})
	if _, err := client.Get(context.Background(), "/api/v1/applications"); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Post(context.Background(), "/api/v1/applications/web/sync", map[string]string{}); err != nil {
		t.Fatal(err)
	}
	stream, err := client.Stream(context.Background(), "/api/v1/stream/applications")
	if err != nil {
		t.Fatal(err)
	}
	_ = stream.Body.Close()
	return rec.headers
}

func TestClientWithoutATokenSendsNoAuthorizationHeader(t *testing.T) {
	for i, header := range sendOneRequestOfEachKind(t, "") {
		if values, sent := header["Authorization"]; sent {
			t.Errorf("request %d sent Authorization %q", i, values)
		}
	}
}

func TestClientWithATokenSendsItOnEveryRequest(t *testing.T) {
	headers := sendOneRequestOfEachKind(t, "tok")
	if len(headers) != 3 {
		t.Fatalf("%d requests, want 3", len(headers))
	}
	for i, header := range headers {
		if got := header.Get("Authorization"); got != "Bearer tok" {
			t.Errorf("request %d sent Authorization %q", i, got)
		}
	}
}
