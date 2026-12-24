package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"time"

	"github.com/darksworm/argonaut/pkg/model"
)

var errSyncHasNoStartTime = errors.New("the sync has no start time")

type PruneApprovalWriteError struct{ Err error }

func (e *PruneApprovalWriteError) Error() string { return e.Err.Error() }

func (e *PruneApprovalWriteError) Unwrap() error { return e.Err }

func (s *ApplicationService) ConfirmPrune(ctx context.Context, approval model.PruneApproval) (model.PruneOutcome, error) {
	reviewed := approval.Review
	if reviewed.SyncStartedAt.IsZero() {
		return "", errSyncHasNoStartTime
	}
	current, err := s.ReviewPrune(ctx, approval.Target)
	if err != nil {
		return "", err
	}
	switch {
	case !current.SyncStartedAt.Equal(reviewed.SyncStartedAt):
		return model.PruneSyncChanged, nil
	case current.Wait == model.PruneWaitApproved:
		return model.PruneConfirmed, nil
	case current.Wait != model.PruneWaitOpen, !slices.Equal(current.SyncedRevisions, reviewed.SyncedRevisions), !sameDeletions(current, reviewed):
		return model.PruneSyncChanged, nil
	}
	if err := s.approveDeletionsOfSync(ctx, approval.Target, reviewed.SyncStartedAt); err != nil {
		return "", &PruneApprovalWriteError{Err: err}
	}
	return model.PruneConfirmed, nil
}

func sameDeletions(current, reviewed model.PruneReview) bool {
	if len(current.Resources) == 0 && len(reviewed.Resources) == 0 {
		return current.Message == reviewed.Message
	}
	return slices.Equal(inFixedOrder(current.Resources), inFixedOrder(reviewed.Resources))
}

func inFixedOrder(resources []model.PrunedResource) []model.PrunedResource {
	return slices.SortedFunc(slices.Values(resources), namespacesThenFlaggedThenByName)
}

func (s *ApplicationService) approveDeletionsOfSync(ctx context.Context, target model.AppActionTarget, syncStart time.Time) error {
	patch, err := json.Marshal(map[string]any{"metadata": map[string]any{"annotations": map[string]string{
		deletionApprovedAnnotation: syncStart.UTC().Format(time.RFC3339),
	}}})
	if err != nil {
		return fmt.Errorf("encode the prune approval of %s: %w", target.AppName, err)
	}
	body := map[string]any{
		"name":      target.AppName,
		"patch":     string(patch),
		"patchType": "merge",
	}
	if namespace := appNamespaceValue(target.AppNamespace); namespace != "" {
		body["appNamespace"] = namespace
	}
	if _, err := s.client.Patch(ctx, "/api/v1/applications/"+url.PathEscape(target.AppName), body); err != nil {
		return fmt.Errorf("failed to confirm the prune of %s: %w", target.AppName, err)
	}
	return nil
}
