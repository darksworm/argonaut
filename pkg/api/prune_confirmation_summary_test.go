package api

import (
	"testing"
	"time"
)

const pruneConfirmationMessage = "waiting for pruning confirmation of /ConfigMap/orphan-config"

func TestConvertToApp_MarksASyncThatWaitsOnPruneConfirmation(t *testing.T) {
	flagged := flaggedForPruneConfirmation("demo", "orphan-config")
	ended := runningSyncWithMessage(pruneConfirmationMessage, flagged)
	ended.Status.OperationState.Phase = "Succeeded"
	terminating := runningSyncWithMessage(pruneConfirmationMessage, flagged)
	terminating.Status.OperationState.Phase = "Terminating"
	approved := runningSyncWithMessage(pruneConfirmationMessage, flagged)
	approved.Metadata.Annotations = map[string]string{deletionApprovedAnnotation: pruneConfirmationSyncStart.Format(time.RFC3339)}
	cases := []struct {
		name string
		app  ArgoApplication
		want bool
	}{
		{"message asks for confirmation", runningSyncWithMessage(pruneConfirmationMessage), true},
		{"no message, flagged resource", runningSyncWithMessage("", flagged), true},
		{"other message", runningSyncWithMessage("waiting for healthy state of apps/Deployment/web", flagged), false},
		{"already approved", approved, false},
		{"sync ended", ended, false},
		{"sync terminating", terminating, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := (&ApplicationService{}).ConvertToApp(tc.app)

			if got := app.SyncOp.AwaitingPruneConfirmation; got != tc.want {
				t.Errorf("AwaitingPruneConfirmation = %v, want %v", got, tc.want)
			}
		})
	}
}
