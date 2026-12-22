package main

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestS2_ManifestThatCannotBeCleanedIsDiffedAsItCame(t *testing.T) {
	broken := "a: ["
	if got := cleanManifestToYAML(broken); got != broken {
		t.Errorf("got %q, want %q", got, broken)
	}
}

func TestS2_DiffedManifestIsYAMLWithoutTheFieldsTheClusterAdds(t *testing.T) {
	live := `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"web","uid":"1-2","resourceVersion":"77"},"data":{"color":"blue"}}`

	got := cleanManifestToYAML(live)

	want := "apiVersion: v1\ndata:\n    color: blue\nkind: ConfigMap\nmetadata:\n    name: web\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestS2_ShortRevisionShowsAtMostEightCharacters(t *testing.T) {
	for revision, want := range map[string]string{
		"":          "",
		"v1.2":      "v1.2",
		"12345678":  "12345678",
		"123456789": "12345678",
	} {
		if got := shortRevision(revision); got != want {
			t.Errorf("shortRevision(%q) = %q, want %q", revision, got, want)
		}
	}
}

func TestS2_SyncStatusAsksForTheWholeApplication(t *testing.T) {
	srv, log := charAPI(t)
	log.answer("GET /api/v1/applications/web", http.StatusOK, "{}")
	m := NewModel(nil)
	m.state.Server = &model.Server{BaseURL: srv.URL, Token: "x"}

	charRunWithTimeout(t, m.loadSyncStatus(model.SyncStatusTarget{AppName: "web", AppNamespace: "team-b"}, 1))

	requests := log.Requests()
	if len(requests) != 1 || requests[0].Query != "appNamespace=team-b" {
		t.Errorf("got requests:\n%s\nwant 1 whose only parameter is appNamespace=team-b", log)
	}
}

type s2OverlapServer struct {
	inFlight, served atomic.Int32
	overlapped       atomic.Bool
	arrived          chan struct{}
}

func (s *s2OverlapServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer s.inFlight.Add(-1)
	s.served.Add(1)
	if s.inFlight.Add(1) > 1 {
		s.overlapped.Store(true)
		close(s.arrived)
	}
	select {
	case <-s.arrived:
	case <-time.After(200 * time.Millisecond):
	}
	_, _ = w.Write([]byte("{}"))
}

func TestS2_SelectedApplicationsAreDeletedOneAtATime(t *testing.T) {
	s := &s2OverlapServer{arrived: make(chan struct{})}
	srv := httptest.NewServer(s)
	defer srv.Close()
	m := NewModel(nil)
	m.state.Server = &model.Server{BaseURL: srv.URL, Token: "x"}
	m.state.Selections.SelectedApps = map[string]bool{"web": true, "api": true}

	msg := charRunWithTimeout(t, m.deleteSelectedApplications(true, "foreground"))

	if done, ok := msg.(model.MultiDeleteCompletedMsg); !ok || done.AppCount != 2 {
		t.Fatalf("got %+v, want 2 deleted apps", msg)
	}
	if served := s.served.Load(); served != 2 || s.overlapped.Load() {
		t.Errorf("%d requests, overlapped: %t; want 2 one after the other", served, s.overlapped.Load())
	}
}
