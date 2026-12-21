package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
)

func TestRequest_CallerDeadlinePassed_ReportsRequestTimeoutNotNetworkTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer server.Close()
	client := NewClient(&model.Server{BaseURL: server.URL, Token: "t"})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	_, err := client.Post(ctx, "/api/v1/applications/demo/sync", nil)

	var argoErr *apperrors.ArgonautError
	if !errors.As(err, &argoErr) || argoErr.Code != "REQUEST_TIMEOUT" {
		t.Errorf("err = %v, want code REQUEST_TIMEOUT", err)
	}
}

func TestAPIError_UsesArgoCDMessageOverTheStatusText(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"code":3,"error":"e","message":"application spec is invalid"}`))
	}))
	defer server.Close()
	client := NewClient(&model.Server{BaseURL: server.URL, Token: "t"})

	_, err := client.Post(context.Background(), "/api/v1/applications/demo/sync", nil)

	var argoErr *apperrors.ArgonautError
	if !errors.As(err, &argoErr) || argoErr.Message != "application spec is invalid" {
		t.Errorf("err = %v, want the Argo CD message", err)
	}
}
