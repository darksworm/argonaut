package main

import "testing"

func TestSyncPolicyColumn_EnabledIsGreenLikeSyncedAndOffIsDim(t *testing.T) {
	if got := syncPolicyColumnStyle(true).GetForeground(); got != syncedColor {
		t.Errorf("enabled foreground = %v, want the Synced colour %v", got, syncedColor)
	}
	if got := syncPolicyColumnStyle(false).GetForeground(); got != unknownColor {
		t.Errorf("off foreground = %v, want the dim colour %v", got, unknownColor)
	}
}
