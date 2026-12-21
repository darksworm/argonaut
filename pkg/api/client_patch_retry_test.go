package api

import (
	"context"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestPatch_NetworkError_IsNotRetried(t *testing.T) {
	server, hits := newConnectionDroppingServer(t)
	client := NewClient(&model.Server{BaseURL: server.URL, Token: "test-token"})

	if _, err := client.Patch(context.Background(), "/api/v1/applications/test", map[string]string{"k": "v"}); err == nil {
		t.Fatal("expected an error from a dropped connection, got nil")
	}
	if got := hits.Load(); got != 1 {
		t.Errorf("PATCH reached the server %d times; a request that may have executed server-side must not be retried", got)
	}
}
