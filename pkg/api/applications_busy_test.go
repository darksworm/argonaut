package api

import (
	"context"
	"net/http"
	"testing"
)

func TestIsAnotherOperationInProgress(t *testing.T) {
	const wrappedByArgoCD = `{"error":"error setting app operation: rpc error: code = FailedPrecondition desc = another operation is already in progress","code":9,"message":"error setting app operation: rpc error: code = FailedPrecondition desc = another operation is already in progress"}`
	for name, c := range map[string]struct {
		status int
		body   string
		want   bool
	}{
		"busy app, answered with 409":           {p3Conflict.status, p3Conflict.body, true},
		"busy app, wrapped and answered as 400": {http.StatusBadRequest, wrappedByArgoCD, true},
		"another conflict":                      {http.StatusConflict, `{"error":"the object has been modified"}`, false},
		"permission denied":                     {http.StatusForbidden, `{"error":"permission denied"}`, false},
		"sync accepted":                         {http.StatusOK, "{}", false},
	} {
		t.Run(name, func(t *testing.T) {
			s := p3NewServer(t, c.status, c.body)

			err := s.service().SyncApplication(context.Background(), "web", nil)

			if got := IsAnotherOperationInProgress(err); got != c.want {
				t.Errorf("got %t for %v, want %t", got, err, c.want)
			}
		})
	}
}
