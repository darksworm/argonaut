package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestGetUserInfo_UndecodableBodyOfA200_StillAuthenticates(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("not json"))
	}))
	defer server.Close()
	svc := NewApplicationService(&model.Server{BaseURL: server.URL, Token: "t"})

	username, err := svc.GetUserInfo(context.Background())
	if err != nil {
		t.Fatalf("a 200 proves the session, so the body must not fail it: %v", err)
	}
	if username != "" {
		t.Errorf("username = %q, want empty", username)
	}
}
