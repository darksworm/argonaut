package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

// TestAutomatedSyncPolicyPatch_ModernServerKeepsEnabledFalse verifies Argo CD
// 3.1 and newer receive an explicit enabled:false, so saving AutoSync off
// stays off and keeps prune and self heal.
func TestAutomatedSyncPolicyPatch_ModernServerKeepsEnabledFalse(t *testing.T) {
	patch, err := automatedSyncPolicyPatch("v3.1.0+5e4b3c1", false, true, true)
	if err != nil {
		t.Fatalf("patch: %v", err)
	}
	automated := automatedObject(t, patch)
	if automated["enabled"] != false || automated["prune"] != true || automated["selfHeal"] != true {
		t.Fatalf("automated = %#v, want enabled false with prune and self heal", automated)
	}
}

// TestAutomatedSyncPolicyPatch_OldServerDisableNullsAutomated verifies a server
// before 3.1 does not receive an automated object when auto-sync is off.
// That object would turn automatic synchronization on.
func TestAutomatedSyncPolicyPatch_OldServerDisableNullsAutomated(t *testing.T) {
	patch, err := automatedSyncPolicyPatch("v2.14.11", false, true, false)
	if err != nil {
		t.Fatalf("patch: %v", err)
	}
	if automated, present := syncPolicyObject(t, patch)["automated"]; !present || automated != nil {
		t.Fatalf("automated = %#v (present=%v), want null", automated, present)
	}
}

// TestAutomatedSyncPolicyPatch_OldServerEnableOmitsEnabled verifies an enabled
// policy on a pre-3.1 server uses the historical automated object, without
// the field those servers do not know.
func TestAutomatedSyncPolicyPatch_OldServerEnableOmitsEnabled(t *testing.T) {
	patch, err := automatedSyncPolicyPatch("v3.0.9", true, false, true)
	if err != nil {
		t.Fatalf("patch: %v", err)
	}
	automated := automatedObject(t, patch)
	if _, present := automated["enabled"]; present {
		t.Fatalf("automated = %#v, want no enabled field", automated)
	}
	if automated["prune"] != false || automated["selfHeal"] != true {
		t.Fatalf("automated = %#v, want prune false and selfHeal true", automated)
	}
}

// TestAutomatedSyncPolicyPatch_UnknownVersionRefusesDisable verifies a missing
// version does not write enabled:false. That write can enable sync on an old server.
func TestAutomatedSyncPolicyPatch_UnknownVersionRefusesDisable(t *testing.T) {
	if _, err := automatedSyncPolicyPatch("", false, false, false); err == nil {
		t.Fatal("expected an error for an unknown version when disabling auto-sync")
	}
}

// TestSetAutomatedSyncPolicy_OldServerSendsNullAutomated verifies the HTTP body
// for a disable on Argo CD 2.x nulls automated instead of sending enabled:false.
func TestSetAutomatedSyncPolicy_OldServerSendsNullAutomated(t *testing.T) {
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.Write([]byte(`{}`))
	}))
	defer server.Close()

	svc := NewApplicationService(&model.Server{BaseURL: server.URL, Token: "test-token"})
	if err := svc.SetAutomatedSyncPolicy(context.Background(), "web", nil, false, false, false, "v2.14.0"); err != nil {
		t.Fatalf("set policy: %v", err)
	}
	patch, _ := gotBody["patch"].(string)
	if automated, present := syncPolicyObject(t, patch)["automated"]; !present || automated != nil {
		t.Fatalf("patch automated = %#v, want null", automated)
	}
}

// syncPolicyObject decodes spec.syncPolicy from a merge patch.
func syncPolicyObject(t *testing.T, patch string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(patch), &doc); err != nil {
		t.Fatalf("patch is not JSON: %v (%s)", err, patch)
	}
	spec, _ := doc["spec"].(map[string]any)
	syncPolicy, _ := spec["syncPolicy"].(map[string]any)
	if syncPolicy == nil {
		t.Fatalf("patch = %s, want spec.syncPolicy", patch)
	}
	return syncPolicy
}

// automatedObject decodes spec.syncPolicy.automated and requires an object.
func automatedObject(t *testing.T, patch string) map[string]any {
	t.Helper()
	automated, _ := syncPolicyObject(t, patch)["automated"].(map[string]any)
	if automated == nil {
		t.Fatalf("patch = %s, want automated object", patch)
	}
	return automated
}
