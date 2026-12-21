package api

import (
	"strings"
	"testing"
)

func TestSanitizeURL_DropsUserinfoSoCredentialsNeverReachTheLog(t *testing.T) {
	got := sanitizeURL("https://admin:s3cret@argo.corp/api/v1/applications")

	if strings.Contains(got, "admin") || strings.Contains(got, "s3cret") {
		t.Errorf("sanitizeURL kept the credentials: %q", got)
	}
	if got != "https://argo.corp/api/v1/applications" {
		t.Errorf("sanitizeURL = %q, want the URL without userinfo", got)
	}
}
