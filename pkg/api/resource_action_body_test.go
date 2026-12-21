package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestRunResourceAction_SendsParamsInJSONBodyBecauseV2APIReadsNoQuery(t *testing.T) {
	var query string
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		json.NewDecoder(r.Body).Decode(&body)
		w.Write([]byte("{}"))
	}))
	defer server.Close()
	svc := NewApplicationService(&model.Server{BaseURL: server.URL, Token: "t"})

	err := svc.RunResourceAction(context.Background(), ResourceActionRequest{AppName: "demo", ResourceName: "web", Kind: "Rollout", Action: "promote"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if query != "" {
		t.Errorf("query = %q, want none", query)
	}
	if body["resourceName"] != "web" || body["kind"] != "Rollout" || body["action"] != "promote" {
		t.Errorf("body = %v, want resourceName, kind and action", body)
	}
}
