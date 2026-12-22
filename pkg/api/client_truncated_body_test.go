package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
)

type unreadableBody struct {
	status   int
	stalls   bool
	requests atomic.Int32
}

func (answer *unreadableBody) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	answer.requests.Add(1)
	w.Header().Set("Content-Length", "100")
	w.WriteHeader(answer.status)
	_, _ = w.Write([]byte("cut"))
	if answer.stalls {
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}
}

func getErrorOf(t *testing.T, answer *unreadableBody) *apperrors.ArgonautError {
	t.Helper()
	srv := httptest.NewServer(answer)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err := NewClient(&model.Server{BaseURL: srv.URL}).Get(ctx, "/api/v1/applications")
	var argErr *apperrors.ArgonautError
	if !errors.As(err, &argErr) {
		t.Fatalf("status %d, stalls %t: got %v, want an ArgonautError", answer.status, answer.stalls, err)
	}
	return argErr
}

func TestARejectionWithAnUnreadableBodyIsStillThatRejection(t *testing.T) {
	for status, code := range map[int]string{http.StatusUnauthorized: "UNAUTHORIZED", http.StatusForbidden: "FORBIDDEN"} {
		for _, stalls := range []bool{false, true} {
			answer := &unreadableBody{status: status, stalls: stalls}
			err := getErrorOf(t, answer)
			if err.Code != code || err.Context["statusCode"] != status || err.Cause == nil {
				t.Errorf("status %d, stalls %t: got %v with status %v and cause %v", status, stalls, err, err.Context["statusCode"], err.Cause)
			}
			if got := answer.requests.Load(); got != 1 {
				t.Errorf("status %d, stalls %t: %d requests, want 1", status, stalls, got)
			}
		}
	}
}

func TestATruncatedSuccessIsAReadError(t *testing.T) {
	srv := httptest.NewServer(&unreadableBody{status: http.StatusOK})
	defer srv.Close()
	_, err := NewClient(&model.Server{BaseURL: srv.URL}).Post(context.Background(), "/api/v1/x", nil)
	var argErr *apperrors.ArgonautError
	if !errors.As(err, &argErr) || argErr.Code != "RESPONSE_READ_FAILED" || argErr.Context["statusCode"] != nil {
		t.Errorf("got %v, want RESPONSE_READ_FAILED without a status code", err)
	}
}
