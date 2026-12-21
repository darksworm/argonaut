package api

import (
	"encoding/json"
	"testing"
)

func TestConvertOperationState_PruningWithoutConfirmFlag_IsNotAwaitingConfirmation(t *testing.T) {
	app := runningSyncOf([]ResourceStatus{{Kind: "Namespace", Name: "legacy", RequiresPruning: true}})

	details := ConvertOperationState(app)

	if details.AwaitingPruneConfirmation {
		t.Error("a resource that only requires pruning does not wait on a human")
	}
}

func TestConvertOperationState_ArgoCDConfirmFlagInJSON_MarksAwaitingConfirmation(t *testing.T) {
	raw := `{"metadata":{"name":"demo"},"status":{
		"operationState":{"phase":"Running","operation":{"sync":{"prune":true}}},
		"resources":[{"kind":"Namespace","name":"legacy","requiresPruning":true,"requiresDeletionConfirmation":true}]}}`
	var app ArgoApplication
	if err := json.Unmarshal([]byte(raw), &app); err != nil {
		t.Fatal(err)
	}

	details := ConvertOperationState(app)

	if !details.AwaitingPruneConfirmation {
		t.Error("Argo CD sets requiresDeletionConfirmation for Prune=confirm; the sync must read as awaiting confirmation")
	}
}
