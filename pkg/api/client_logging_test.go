package api

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/model"
)

func apiLogLines(t *testing.T) *bytes.Buffer {
	t.Helper()
	buf := &bytes.Buffer{}
	old := cblog.Default()
	cblog.SetDefault(cblog.NewWithOptions(buf, cblog.Options{Level: cblog.DebugLevel}))
	t.Cleanup(func() { cblog.SetDefault(old) })
	return buf
}

func logLineWith(buf *bytes.Buffer, text string) string {
	for _, line := range strings.Split(buf.String(), "\n") {
		if strings.Contains(line, text) {
			return line
		}
	}
	return ""
}

func TestFailedRequest_LoggedAtWarnSoUsersSeeTheCause(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	url := server.URL
	server.Close()
	client := NewClient(&model.Server{BaseURL: url, Token: "t"})

	t.Run("request", func(t *testing.T) {
		buf := apiLogLines(t)
		client.Post(context.Background(), "/api/v1/applications/demo/sync", nil)
		if line := logLineWith(buf, "HTTP request failed"); !strings.HasPrefix(line, "WARN") {
			t.Errorf("log line = %q, want a WARN line", line)
		}
	})
	t.Run("stream", func(t *testing.T) {
		buf := apiLogLines(t)
		client.Stream(context.Background(), "/api/v1/stream/applications")
		if line := logLineWith(buf, "HTTP request failed"); !strings.HasPrefix(line, "WARN") {
			t.Errorf("log line = %q, want a WARN line", line)
		}
	})
}

func TestStatusError_LogsBodyAtDebugTruncatedTo2048Bytes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(strings.Repeat("x", 5000)))
	}))
	defer server.Close()
	client := NewClient(&model.Server{BaseURL: server.URL, Token: "t"})
	buf := apiLogLines(t)

	client.Post(context.Background(), "/api/v1/applications/demo/sync", nil)

	line := logLineWith(buf, "response body")
	if !strings.HasPrefix(line, "DEBU") {
		t.Errorf("log line = %.40q, want a DEBUG line", line)
	}
	if !strings.Contains(line, strings.Repeat("x", 2048)+"…") || strings.Contains(line, strings.Repeat("x", 2049)) {
		t.Error("want the body cut to 2048 bytes and marked with …")
	}
}
