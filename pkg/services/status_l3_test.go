package services

import "testing"

func TestL3_StatusServiceWorksWithoutAHandler(t *testing.T) {
	svc := NewStatusService(StatusServiceConfig{})
	svc.Set("loading")
	if got := svc.GetCurrentStatus(); got != "loading" {
		t.Errorf("status = %q, want loading", got)
	}
}
