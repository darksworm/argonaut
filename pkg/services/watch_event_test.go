package services

import (
	"testing"

	"github.com/darksworm/argonaut/pkg/api"
)

// ADR-0004: a DELETED watch event must say which namespace's app went away,
// or the UI cannot tell two same-name apps apart.
func TestHandleWatchEvent_Deleted_CarriesAppNamespace(t *testing.T) {
	s := &ArgoApiServiceImpl{}
	ch := make(chan ArgoApiEvent, 1)
	var ev api.ApplicationWatchEvent
	ev.Type = "DELETED"
	ev.Application.Metadata.Name = "payments"
	ev.Application.Metadata.Namespace = "team-b"

	s.handleWatchEvent(ev, ch)

	got := <-ch
	if got.Type != "app-deleted" || got.AppName != "payments" {
		t.Fatalf("expected app-deleted for payments, got %+v", got)
	}
	if got.AppNamespace == nil || *got.AppNamespace != "team-b" {
		t.Errorf("expected AppNamespace team-b, which tells two same-name apps apart (ADR-0004), got %v", got.AppNamespace)
	}
}
