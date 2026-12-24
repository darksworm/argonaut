package api

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/darksworm/argonaut/pkg/model"
)

func toPrune(kind, namespace, name string) ResourceStatus {
	return ResourceStatus{Kind: kind, Namespace: namespace, Name: name, RequiresPruning: true}
}

func toPruneOnceConfirmed(kind, namespace, name string) ResourceStatus {
	r := toPrune(kind, namespace, name)
	r.RequiresDeletionConfirmation = true
	return r
}

func waitingSyncAtRevision(revision string, resources ...ResourceStatus) ArgoApplication {
	app := runningSyncWithMessage(pruneConfirmationMessage, resources...)
	app.Status.OperationState.SyncResult = &SyncOperationResult{Revision: revision}
	app.Status.Sync.Revision = revision
	return app
}

func reviewedNames(app ArgoApplication) []string {
	var names []string
	for _, r := range pruneReview(app).Resources {
		name := r.Kind + " " + r.Name
		if r.AskedForConfirmation {
			name = "! " + name
		}
		names = append(names, name)
	}
	return names
}

func requireReviewed(t *testing.T, app ArgoApplication, want ...string) {
	t.Helper()
	if got := reviewedNames(app); !slices.Equal(got, want) {
		t.Errorf("reviewed resources\n got %q\nwant %q", got, want)
	}
}

func TestPruneReview_ListsNamespacesThenFlaggedThenTheRestByKindAndName(t *testing.T) {
	requireReviewed(t, waitingSyncAtRevision("a1b2c3d",
		toPrune("Service", "demo", "old-api"),
		toPrune("ConfigMap", "demo", "z-plain"),
		toPruneOnceConfirmed("Secret", "demo", "old-credentials"),
		ResourceStatus{Kind: "Deployment", Namespace: "demo", Name: "web"},
		toPruneOnceConfirmed("ConfigMap", "demo", "orphan-b"),
		toPruneOnceConfirmed("ConfigMap", "demo", "orphan-a"),
		toPrune("Namespace", "", "legacy-batch"),
		toPruneOnceConfirmed("Namespace", "", "legacy"),
	),
		"! Namespace legacy", "Namespace legacy-batch",
		"! ConfigMap orphan-a", "! ConfigMap orphan-b", "! Secret old-credentials",
		"ConfigMap z-plain", "Service old-api")
}

func TestPruneReview_ACustomKindNamedNamespaceIsNotANamespace(t *testing.T) {
	custom := toPrune("Namespace", "demo", "a-custom")
	custom.Group = "example.com"

	requireReviewed(t, waitingSyncAtRevision("a1b2c3d", custom, toPruneOnceConfirmed("Secret", "demo", "old")),
		"! Secret old", "Namespace a-custom")
}

func TestPruneReview_PartialSyncListsOnlyItsOwnResources(t *testing.T) {
	app := waitingSyncAtRevision("a1b2c3d",
		toPruneOnceConfirmed("ConfigMap", "demo", "orphan-config"), toPrune("Service", "demo", "old-api"))
	app.Status.OperationState.Operation.Sync.Resources = []SyncResourceTarget{{Kind: "ConfigMap", Namespace: "demo", Name: "orphan-config"}}

	requireReviewed(t, app, "! ConfigMap orphan-config")
}

func TestPruneReview_ListsNothingWhenTheSyncRunsAtAnotherRevisionThanTheComparison(t *testing.T) {
	cases := []struct {
		name string
		edit func(app *ArgoApplication)
	}{
		{"other revision", func(app *ArgoApplication) { app.Status.Sync.Revision = "fffffff" }},
		{"comparison without a revision", func(app *ArgoApplication) { app.Status.Sync.Revision = "" }},
		{"sync without a revision", func(app *ArgoApplication) { app.Status.OperationState.SyncResult = nil }},
		{"neither side has a revision", func(app *ArgoApplication) {
			app.Status.OperationState.SyncResult = nil
			app.Status.Sync.Revision = ""
		}},
		{"operation without a sync", func(app *ArgoApplication) { app.Status.OperationState.Operation.Sync = nil }},
		{"local manifests at the same revision", func(app *ArgoApplication) {
			app.Status.OperationState.Operation.Sync.Manifests = []string{"kind: ConfigMap"}
		}},
		{"one of several revisions differs", func(app *ArgoApplication) {
			app.Status.OperationState.SyncResult.Revisions = []string{"a1b2c3d", "1.2.3"}
			app.Status.Sync.Revisions = []string{"a1b2c3d", "1.2.4"}
		}},
		{"one of several revisions is empty", func(app *ArgoApplication) {
			app.Status.OperationState.SyncResult.Revisions = []string{"a1b2c3d", ""}
			app.Status.Sync.Revisions = []string{"a1b2c3d", ""}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := waitingSyncAtRevision("a1b2c3d", toPruneOnceConfirmed("ConfigMap", "demo", "orphan-config"))
			tc.edit(&app)

			requireReviewed(t, app)
			if got := pruneReview(app).Message; got != pruneConfirmationMessage {
				t.Errorf("message = %q, want the message of Argo CD in place of the list", got)
			}
		})
	}
}

func TestPruneReview_ListsWhenTheRevisionsAgree(t *testing.T) {
	cases := []struct {
		name string
		edit func(app *ArgoApplication)
	}{
		{"revision of the operation, before there is a result", func(app *ArgoApplication) {
			app.Status.OperationState.SyncResult = nil
			app.Status.OperationState.Operation.Sync.Revision = "a1b2c3d"
		}},
		{"several sources", func(app *ArgoApplication) {
			app.Status.Sync.Revision, app.Status.OperationState.SyncResult.Revision = "", ""
			app.Status.OperationState.SyncResult.Revisions = []string{"a1b2c3d", "1.2.3"}
			app.Status.Sync.Revisions = []string{"a1b2c3d", "1.2.3"}
		}},
		{"several sources, before there is a result", func(app *ArgoApplication) {
			app.Status.Sync.Revision, app.Status.OperationState.SyncResult = "", nil
			app.Status.OperationState.Operation.Sync.Revisions = []string{"a1b2c3d", "1.2.3"}
			app.Status.Sync.Revisions = []string{"a1b2c3d", "1.2.3"}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := waitingSyncAtRevision("a1b2c3d", toPruneOnceConfirmed("ConfigMap", "demo", "orphan-config"))
			tc.edit(&app)

			requireReviewed(t, app, "! ConfigMap orphan-config")
		})
	}
}

func TestPruneReview_AnAppThatNeverSyncedHasNoWaitAndNoRevisions(t *testing.T) {
	review := pruneReview(ArgoApplication{})

	if review.Wait != model.PruneWaitOver || len(review.SyncedRevisions) != 0 {
		t.Errorf("review = %+v, want an ended wait without revisions", review)
	}
}

func decodedWaitingApp(t *testing.T, syncedSource, comparedSource string) ArgoApplication {
	t.Helper()
	raw := `{"status":{
		"resources":[{"kind":"ConfigMap","namespace":"demo","name":"orphan-config","requiresPruning":true}],
		"sync":{"revision":"1.2.3","comparedTo":{"destination":{}` + comparedSource + `}},
		"operationState":{"phase":"Running","startedAt":"2026-12-22T09:00:00Z","operation":{"sync":{"prune":true}},
			"syncResult":{"revision":"1.2.3"` + syncedSource + `}}}}`
	var app ArgoApplication
	if err := json.Unmarshal([]byte(raw), &app); err != nil {
		t.Fatal(err)
	}
	return app
}

func TestPruneReview_AnotherSourceAtTheSameRevisionPrunesOtherResources(t *testing.T) {
	const (
		oldValues = `"source":{"repoURL":"https://charts.example.com","chart":"shop","helm":{"values":"replicas: 1"}}`
		newValues = `"source":{"repoURL":"https://charts.example.com","chart":"shop","helm":{"values":"replicas: 2"}}`
	)
	cases := []struct {
		name             string
		synced, compared string
		want             []string
	}{
		{"same source", "," + newValues, "," + newValues, []string{"ConfigMap orphan-config"}},
		{"rollback to other Helm values", "," + oldValues, "," + newValues, nil},
		{"server that leaves the source out", "", "," + newValues, []string{"ConfigMap orphan-config"}},
		{"several sources, single source filled from the first", `,"source":{"repoURL":"a"},"sources":[{"repoURL":"a"},{"repoURL":"b"}]`,
			`,"source":{"repoURL":""},"sources":[{"repoURL":"a"},{"repoURL":"b"}]`, []string{"ConfigMap orphan-config"}},
		{"one of several sources differs", `,"sources":[{"repoURL":"a"},{"repoURL":"c"}]`, `,"sources":[{"repoURL":"a"},{"repoURL":"b"}]`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requireReviewed(t, decodedWaitingApp(t, tc.synced, tc.compared), tc.want...)
		})
	}
}

func TestPruneReview_SaysWhetherTheSyncStillWaits(t *testing.T) {
	waiting := waitingSyncAtRevision("a1b2c3d", toPruneOnceConfirmed("ConfigMap", "demo", "orphan-config"))
	approved, ended, approvedBefore, withoutStart := waiting, waiting, waiting, waiting
	withoutStart.Status.OperationState.StartedAt = time.Time{}
	withoutStart.Metadata.Annotations = map[string]string{deletionApprovedAnnotation: "2026-12-22T08:00:00Z"}
	approved.Metadata.Annotations = map[string]string{deletionApprovedAnnotation: "2026-12-22T09:00:00Z"}
	approvedBefore.Metadata.Annotations = map[string]string{deletionApprovedAnnotation: "2026-12-22T08:59:59Z"}
	ended.Status.OperationState.Phase = "Failed"
	cases := []struct {
		name string
		app  ArgoApplication
		want model.PruneWait
	}{
		{"waiting", waiting, model.PruneWaitOpen},
		{"approval of an earlier sync", approvedBefore, model.PruneWaitOpen},
		{"approved", approved, model.PruneWaitApproved},
		{"ended", ended, model.PruneWaitOver},
		{"approval of an unknown sync, no start time", withoutStart, model.PruneWaitOver},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := pruneReview(tc.app).Wait; got != tc.want {
				t.Errorf("wait = %q, want %q", got, tc.want)
			}
		})
	}
}
