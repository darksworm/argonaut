package api

import (
	"strings"
	"time"
)

const deletionApprovedAnnotation = "argocd.argoproj.io/deletion-approved"

func awaitingPruneConfirmation(argoApp ArgoApplication) bool {
	opState := argoApp.Status.OperationState
	if opState.Phase != "Running" || deletionApprovedSince(argoApp.Metadata, opState.StartedAt) {
		return false
	}
	if opState.Message != "" {
		return opState.messageAsksForPruneConfirmation()
	}
	return syncPrunesFlaggedResource(opState.Operation.Sync, argoApp.Status.Resources)
}

func (o OperationState) messageAsksForPruneConfirmation() bool {
	return o.Phase == "Running" && strings.Contains(strings.ToLower(o.Message), "pruning confirmation of")
}

func deletionApprovedSince(metadata ApplicationMetadata, syncStart time.Time) bool {
	approvedAt, err := time.Parse(time.RFC3339, metadata.Annotations[deletionApprovedAnnotation])
	return err == nil && !approvedAt.Before(syncStart)
}

func syncPrunesFlaggedResource(sync *SyncOperation, resources []ResourceStatus) bool {
	if sync == nil || !sync.Prune {
		return false
	}
	for _, r := range resources {
		if r.RequiresPruning && r.RequiresDeletionConfirmation && sync.covers(r) {
			return true
		}
	}
	return false
}

func (s *SyncOperation) covers(r ResourceStatus) bool {
	if len(s.Resources) == 0 {
		return true
	}
	for _, target := range s.Resources {
		if target.selects(r) {
			return true
		}
	}
	return false
}

func (t SyncResourceTarget) selects(r ResourceStatus) bool {
	sameNamespace := t.Namespace == "" || t.Namespace == r.Namespace
	return sameNamespace && t.Group == r.Group && t.Kind == r.Kind && t.Name == r.Name
}
