package api

import (
	"strings"
	"testing"
)

func TestAppListFields_RequestWholeSpecBecauseArgoCDDropsSpecSubPaths(t *testing.T) {
	whole := false
	for _, field := range AppListFields {
		if field == "items.spec" {
			whole = true
		}
		if strings.HasPrefix(field, "items.spec.") {
			t.Errorf("%s: Argo CD field selection does not reliably project sub-paths of items.spec", field)
		}
	}
	if !whole {
		t.Error("AppListFields must request items.spec whole")
	}
}

func TestAppListFields_OperationStateLeavesOnlyBecauseArgoCDDropsDeeperPaths(t *testing.T) {
	for _, field := range AppListFields {
		rest, ok := strings.CutPrefix(field, "items.status.operationState.")
		if ok && strings.Contains(rest, ".") {
			t.Errorf("%s: a live Argo CD projects only leaf fields directly under operationState", field)
		}
	}
}

func TestAppListFields_LeaveOutTheOperationMessageBecauseArgoCDDropsItFromTheList(t *testing.T) {
	for _, field := range AppListFields {
		if field == "items.status.operationState.message" {
			t.Errorf("%s: Argo CD's list allowlist has no such field; a sync that waits is found by reading the app", field)
		}
	}
}

func TestAppWatchFields_EmptyBecauseArgoCDStreamIgnoresFieldSelection(t *testing.T) {
	if len(AppWatchFields) != 0 {
		t.Errorf("AppWatchFields = %v, want none: the Argo CD stream endpoint does not support field selection", AppWatchFields)
	}
}
