package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
)

func errorOfTruncatedResponse(t *testing.T, status int) *apperrors.ArgonautError {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(status)
		_, _ = w.Write([]byte("cut"))
	}))
	defer srv.Close()
	_, err := NewClient(&model.Server{BaseURL: srv.URL}).Post(context.Background(), "/api/v1/x", nil)
	var argErr *apperrors.ArgonautError
	if !errors.As(err, &argErr) || argErr.Code != "RESPONSE_READ_FAILED" {
		t.Fatalf("status %d: got %v, want RESPONSE_READ_FAILED", status, err)
	}
	return argErr
}

func TestATruncatedErrorResponseKeepsItsStatus(t *testing.T) {
	if got := errorOfTruncatedResponse(t, http.StatusUnauthorized).Context["statusCode"]; got != http.StatusUnauthorized {
		t.Errorf("status code %v, want 401", got)
	}
	if got, set := errorOfTruncatedResponse(t, http.StatusOK).Context["statusCode"]; set {
		t.Errorf("a truncated 200 carries the status code %v like an error", got)
	}
}
