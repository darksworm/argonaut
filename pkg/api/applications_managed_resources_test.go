package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestGetManagedResourceDiffs_BareArrayResponse_IsAccepted(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"kind":"Deployment","name":"web","diff":"d"}]`))
	}))
	defer server.Close()
	svc := NewApplicationService(&model.Server{BaseURL: server.URL, Token: "t"})

	diffs, err := svc.GetManagedResourceDiffs(context.Background(), "demo", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(diffs) != 1 || diffs[0].Kind != "Deployment" || diffs[0].Name != "web" {
		t.Errorf("diffs = %+v, want the 1 Deployment of the bare array", diffs)
	}
}
