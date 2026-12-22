package api

import (
	"testing"
	"time"
)

var pruneConfirmationSyncStart = time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)

func flaggedForPruneConfirmation(namespace, name string) ResourceStatus {
	return ResourceStatus{Kind: "ConfigMap", Namespace: namespace, Name: name, RequiresPruning: true, RequiresDeletionConfirmation: true}
}

func runningSyncWithMessage(message string, resources ...ResourceStatus) ArgoApplication {
	app := runningSyncOf(resources)
	app.Status.OperationState.Message = message
	app.Status.OperationState.StartedAt = pruneConfirmationSyncStart
	return app
}

func TestAwaitingPruneConfirmation_ReadsTheOperationMessage(t *testing.T) {
	flagged := flaggedForPruneConfirmation("demo", "orphan-config")
	cases := []struct {
		name string
		app  ArgoApplication
		want bool
	}{
		{"message of Argo CD 3.4 and later", runningSyncWithMessage("waiting for pruning confirmation of /ConfigMap/orphan-config and 2 more resources"), true},
		{"capitalised message before Argo CD 3.4", runningSyncWithMessage("Waiting for pruning confirmation of /ConfigMap/orphan-config"), true},
		{"no message, flagged resource", runningSyncWithMessage("", flagged), true},
		{"message about something else wins over the flags", runningSyncWithMessage("waiting for healthy state of apps/Deployment/web", flagged), false},
		{"no message, resource that asks only on deletion of the app", runningSyncWithMessage("", ResourceStatus{Kind: "Namespace", Name: "legacy", RequiresDeletionConfirmation: true}), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := awaitingPruneConfirmation(tc.app); got != tc.want {
				t.Errorf("awaitingPruneConfirmation = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAwaitingPruneConfirmation_FinishedSyncKeepsNoWaitFromItsMessage(t *testing.T) {
	app := runningSyncWithMessage("waiting for pruning confirmation of /ConfigMap/orphan-config")
	app.Status.OperationState.Phase = "Failed"

	if awaitingPruneConfirmation(app) {
		t.Error("a sync that ended does not wait, whatever its last message says")
	}
}

func TestAwaitingPruneConfirmation_PartialSyncCountsOnlyItsOwnResources(t *testing.T) {
	flagged := flaggedForPruneConfirmation("demo", "orphan-config")
	cases := []struct {
		name   string
		target SyncResourceTarget
		want   bool
	}{
		{"the flagged resource", SyncResourceTarget{Kind: "ConfigMap", Namespace: "demo", Name: "orphan-config"}, true},
		{"the flagged resource, listed without a namespace", SyncResourceTarget{Kind: "ConfigMap", Name: "orphan-config"}, true},
		{"another name", SyncResourceTarget{Kind: "ConfigMap", Namespace: "demo", Name: "settings"}, false},
		{"another namespace", SyncResourceTarget{Kind: "ConfigMap", Namespace: "other", Name: "orphan-config"}, false},
		{"another kind", SyncResourceTarget{Kind: "Secret", Namespace: "demo", Name: "orphan-config"}, false},
		{"another group", SyncResourceTarget{Group: "example.com", Kind: "ConfigMap", Namespace: "demo", Name: "orphan-config"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := runningSyncWithMessage("", flagged)
			app.Status.OperationState.Operation.Sync.Resources = []SyncResourceTarget{tc.target}

			if got := awaitingPruneConfirmation(app); got != tc.want {
				t.Errorf("awaitingPruneConfirmation = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAwaitingPruneConfirmation_EndsWithAnApprovalThatCoversThisSync(t *testing.T) {
	cases := []struct {
		name     string
		approval string
		want     bool
	}{
		{"approval of an earlier sync", pruneConfirmationSyncStart.Add(-time.Second).Format(time.RFC3339), true},
		{"approval at the start of this sync", pruneConfirmationSyncStart.Format(time.RFC3339), false},
		{"approval after the start of this sync", pruneConfirmationSyncStart.Add(time.Second).Format(time.RFC3339), false},
		{"approval in another time zone, at the start", pruneConfirmationSyncStart.In(time.FixedZone("EET", 2*60*60)).Format(time.RFC3339), false},
		{"approval that Argo CD cannot read", "yes", true},
	}
	waits := map[string]ArgoApplication{
		"by message": runningSyncWithMessage("waiting for pruning confirmation of /ConfigMap/orphan-config"),
		"by flags":   runningSyncWithMessage("", flaggedForPruneConfirmation("demo", "orphan-config")),
	}
	for how, app := range waits {
		for _, tc := range cases {
			t.Run(how+"/"+tc.name, func(t *testing.T) {
				app.Metadata.Annotations = map[string]string{"argocd.argoproj.io/deletion-approved": tc.approval}

				if got := awaitingPruneConfirmation(app); got != tc.want {
					t.Errorf("awaitingPruneConfirmation = %v, want %v", got, tc.want)
				}
			})
		}
	}
}
