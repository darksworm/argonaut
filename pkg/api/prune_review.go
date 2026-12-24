package api

import (
	"cmp"
	"context"
	"reflect"
	"slices"

	"github.com/darksworm/argonaut/pkg/model"
)

func (s *ApplicationService) ReviewPrune(ctx context.Context, target model.AppActionTarget) (model.PruneReview, error) {
	argoApp, err := s.GetApplication(ctx, target.AppName, target.AppNamespace)
	if err != nil {
		return model.PruneReview{}, err
	}
	return pruneReview(*argoApp), nil
}

func pruneReview(argoApp ArgoApplication) model.PruneReview {
	opState := argoApp.Status.OperationState
	return model.PruneReview{
		Wait:            pruneWait(argoApp),
		SyncStartedAt:   opState.StartedAt,
		InitiatedBy:     opState.Operation.InitiatedBy.Username,
		Automated:       opState.Operation.InitiatedBy.Automated,
		Message:         opState.Message,
		SyncedRevisions: opState.resolvedRevisions(),
		Resources:       resourcesTheSyncPrunes(argoApp.Status),
	}
}

func pruneWait(argoApp ArgoApplication) model.PruneWait {
	startedAt := argoApp.Status.OperationState.StartedAt
	switch {
	case awaitingPruneConfirmation(argoApp):
		return model.PruneWaitOpen
	case !startedAt.IsZero() && deletionApprovedSince(argoApp.Metadata, startedAt):
		return model.PruneWaitApproved
	default:
		return model.PruneWaitOver
	}
}

func resourcesTheSyncPrunes(status ApplicationStatus) []model.PrunedResource {
	if !lastComparisonMatchesTheSync(status) {
		return nil
	}
	var pruned []model.PrunedResource
	for _, r := range status.Resources {
		if r.RequiresPruning && status.OperationState.Operation.Sync.covers(r) {
			pruned = append(pruned, model.PrunedResource{
				Group: r.Group, Kind: r.Kind, Namespace: r.Namespace, Name: r.Name,
				AskedForConfirmation: r.RequiresDeletionConfirmation,
			})
		}
	}
	slices.SortFunc(pruned, namespacesThenFlaggedThenByName)
	return pruned
}

func lastComparisonMatchesTheSync(status ApplicationStatus) bool {
	opState := status.OperationState
	if opState.Operation.Sync == nil || len(opState.Operation.Sync.Manifests) > 0 {
		return false
	}
	synced, compared := opState.resolvedRevisions(), revisionList(status.Sync.Revision, status.Sync.Revisions)
	if len(synced) == 0 || slices.Contains(synced, "") || !slices.Equal(synced, compared) {
		return false
	}
	return opState.SyncResult == nil || sameSources(
		sourceList(opState.SyncResult.Source, opState.SyncResult.Sources),
		sourceList(status.Sync.ComparedTo.Source, status.Sync.ComparedTo.Sources))
}

func (o OperationState) resolvedRevisions() []string {
	if o.SyncResult != nil {
		if revisions := revisionList(o.SyncResult.Revision, o.SyncResult.Revisions); len(revisions) > 0 {
			return revisions
		}
	}
	if o.Operation.Sync == nil {
		return nil
	}
	return revisionList(o.Operation.Sync.Revision, o.Operation.Sync.Revisions)
}

func revisionList(revision string, revisions []string) []string {
	if len(revisions) > 0 || revision == "" {
		return revisions
	}
	return []string{revision}
}

func sourceList(source any, sources []any) []any {
	if len(sources) > 0 || source == nil {
		return sources
	}
	return []any{source}
}

func sameSources(synced, compared []any) bool {
	return len(synced) == 0 || len(compared) == 0 || reflect.DeepEqual(synced, compared)
}

func namespacesThenFlaggedThenByName(a, b model.PrunedResource) int {
	return cmp.Or(
		falseFirst(!a.IsNamespace(), !b.IsNamespace()),
		falseFirst(!a.AskedForConfirmation && !a.IsNamespace(), !b.AskedForConfirmation && !b.IsNamespace()),
		cmp.Compare(a.Kind, b.Kind),
		cmp.Compare(a.Name, b.Name),
		cmp.Compare(a.Namespace, b.Namespace),
		cmp.Compare(a.Group, b.Group),
	)
}

func falseFirst(a, b bool) int {
	switch {
	case a == b:
		return 0
	case b:
		return -1
	default:
		return 1
	}
}
