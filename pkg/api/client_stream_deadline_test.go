package api

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

type streamDeadlineRecorder struct {
	hasDeadline bool
}

func (r *streamDeadlineRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	_, r.hasDeadline = req.Context().Deadline()
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
}

func TestStream_SetsNoDeadlineSoOnlyTheCallerContextEndsIt(t *testing.T) {
	recorder := &streamDeadlineRecorder{}
	client := NewClient(&model.Server{BaseURL: "https://argo.example", Token: "t"})
	client.streamHTTPClient = &http.Client{Transport: recorder}

	stream, err := client.Stream(context.Background(), "/api/v1/stream/applications")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	stream.Body.Close()

	if recorder.hasDeadline {
		t.Error("Stream gave the request a deadline; a stream must live as long as the caller's context")
	}
}
