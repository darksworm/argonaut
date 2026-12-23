package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

// TestAutomatedSyncPolicyPatch_ModernServerKeepsEnabledFalse verifies Argo CD
// 3.1 and newer receive an explicit enabled:false, so saving AutoSync off
// stays off and keeps prune and self heal
func TestAutomatedSyncPolicyPatch_ModernServerKeepsEnabledFalse(t *testing.T) {
	for _, version := range []string{"v3.1.0+5e4b3c1", "v4.0.0"} {
		t.Run(version, func(t *testing.T) {
			patch, err := automatedSyncPolicyPatch(version, false, true, true)
			if err != nil {
				t.Fatalf("patch: %v", err)
			}
			automated := automatedObject(t, patch)
			if automated["enabled"] != false || automated["prune"] != true || automated["selfHeal"] != true {
				t.Fatalf("automated = %#v, want enabled false with prune and self heal", automated)
			}
			enabled, prune, selfHeal := storedAutomatedPolicy(version, false, true, true)
			if enabled || !prune || !selfHeal {
				t.Fatalf("stored = %v %v %v, want prune and self heal kept", enabled, prune, selfHeal)
			}
		})
	}
}

// TestAutomatedSyncPolicyPatch_OldServerDisableNullsAutomated verifies a server
// before 3.1 does not receive an automated object when auto-sync is off
// That object would turn automatic synchronization on
func TestAutomatedSyncPolicyPatch_OldServerDisableNullsAutomated(t *testing.T) {
	patch, err := automatedSyncPolicyPatch("v2.14.11", false, true, false)
	if err != nil {
		t.Fatalf("patch: %v", err)
	}
	if automated, present := syncPolicyObject(t, patch)["automated"]; !present || automated != nil {
		t.Fatalf("automated = %#v (present=%v), want null: before Argo CD 3.1 any automated object turns auto-sync on", automated, present)
	}
	enabled, prune, selfHeal := storedAutomatedPolicy("v2.14.11", false, true, true)
	if enabled || prune || selfHeal {
		t.Fatalf("stored = %v %v %v, want all off after automated:null", enabled, prune, selfHeal)
	}
}

// TestAutomatedSyncPolicyPatch_OldServerEnableOmitsEnabled verifies an enabled
// policy on a pre-3.1 server uses the historical automated object, without
// the field those servers do not know
func TestAutomatedSyncPolicyPatch_OldServerEnableOmitsEnabled(t *testing.T) {
	patch, err := automatedSyncPolicyPatch("v3.0.9", true, false, true)
	if err != nil {
		t.Fatalf("patch: %v", err)
	}
	automated := automatedObject(t, patch)
	if _, present := automated["enabled"]; present {
		t.Fatalf("automated = %#v, want no enabled field: Argo CD before 3.1 does not know it", automated)
	}
	if automated["prune"] != false || automated["selfHeal"] != true {
		t.Fatalf("automated = %#v, want prune false and selfHeal true", automated)
	}
}

// TestAutomatedSyncPolicyPatch_UnknownVersionRefusesDisable verifies a missing
// version does not write enabled:false. That write can enable sync on an old server
func TestAutomatedSyncPolicyPatch_UnknownVersionRefusesDisable(t *testing.T) {
	if _, err := automatedSyncPolicyPatch("", false, false, false); err == nil {
		t.Fatal("expected an error for an unknown version when disabling auto-sync: enabled:false can turn it on on an old server")
	}
}

// TestAutomatedSyncPolicyPatch_UnknownVersionEnableWritesEnabled verifies an
// enable with no version still sends enabled:true. A merge patch that omits
// the field would leave enabled:false in place on Argo CD 3.1 and newer
func TestAutomatedSyncPolicyPatch_UnknownVersionEnableWritesEnabled(t *testing.T) {
	patch, err := automatedSyncPolicyPatch("", true, true, false)
	if err != nil {
		t.Fatalf("patch: %v", err)
	}
	automated := automatedObject(t, patch)
	if automated["enabled"] != true || automated["prune"] != true || automated["selfHeal"] != false {
		t.Fatalf("automated = %#v, want enabled true: a merge patch without it leaves enabled:false in place on Argo CD 3.1 and newer", automated)
	}
}

// TestSetAutomatedSyncPolicy_OldServerSendsNullAutomated verifies the HTTP body
// for a disable on Argo CD 2.x nulls automated instead of sending enabled:false
func TestSetAutomatedSyncPolicy_OldServerSendsNullAutomated(t *testing.T) {
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.Write([]byte(`{}`))
	}))
	defer server.Close()

	svc := NewApplicationService(&model.Server{BaseURL: server.URL, Token: "test-token"})
	storedEnabled, storedPrune, storedSelfHeal, err := svc.SetAutomatedSyncPolicy(context.Background(), "web", nil, false, true, true, "v2.14.0")
	if err != nil {
		t.Fatalf("set policy: %v", err)
	}
	if storedEnabled || storedPrune || storedSelfHeal {
		t.Fatalf("stored = %v %v %v, want all off after automated:null", storedEnabled, storedPrune, storedSelfHeal)
	}
	patch, _ := gotBody["patch"].(string)
	if automated, present := syncPolicyObject(t, patch)["automated"]; !present || automated != nil {
		t.Fatalf("patch automated = %#v, want null", automated)
	}
}

// TestSetAutomatedSyncPolicy_SendsBoolsAndNamespace verifies a 3.1 server gets
// the three flags and the application namespace on the merge patch
func TestSetAutomatedSyncPolicy_SendsBoolsAndNamespace(t *testing.T) {
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.Write([]byte(`{}`))
	}))
	defer server.Close()

	ns := "team-a"
	svc := NewApplicationService(&model.Server{BaseURL: server.URL, Token: "test-token"})
	if _, _, _, err := svc.SetAutomatedSyncPolicy(context.Background(), "web", &ns, true, false, true, "v3.1.2"); err != nil {
		t.Fatalf("set policy: %v", err)
	}
	if gotBody["appNamespace"] != ns || gotBody["patchType"] != "merge" {
		t.Fatalf("body = %#v, want namespace and merge", gotBody)
	}
	automated := automatedObject(t, gotBody["patch"].(string))
	if automated["enabled"] != true || automated["prune"] != false || automated["selfHeal"] != true {
		t.Fatalf("automated = %#v", automated)
	}
}

// TestSetAutomatedSyncPolicy_WrapsServerError verifies a failed patch keeps the
// operation name in the error
func TestSetAutomatedSyncPolicy_WrapsServerError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	defer server.Close()

	svc := NewApplicationService(&model.Server{BaseURL: server.URL, Token: "test-token"})
	_, _, _, err := svc.SetAutomatedSyncPolicy(context.Background(), "web", nil, true, false, false, "v3.1.2")
	if err == nil || !strings.Contains(err.Error(), "failed to set automated sync policy for web") {
		t.Fatalf("error = %v, want wrapped failure", err)
	}
}

// syncPolicyObject decodes spec.syncPolicy from a merge patch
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

// automatedObject decodes spec.syncPolicy.automated and requires an object
func automatedObject(t *testing.T, patch string) map[string]any {
	t.Helper()
	automated, _ := syncPolicyObject(t, patch)["automated"].(map[string]any)
	if automated == nil {
		t.Fatalf("patch = %s, want automated object", patch)
	}
	return automated
}
