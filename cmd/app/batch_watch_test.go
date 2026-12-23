package main

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/services"
)

func TestClassifyWatchEvent_AppUpdated(t *testing.T) {
	app := &model.App{Name: "test-app", Health: "Healthy", Sync: "Synced"}
	ev := services.ArgoApiEvent{Type: "app-updated", App: app}
	result := classifyWatchEvent(ev, 0)

	if result.update == nil {
		t.Fatal("expected update to be non-nil")
	}
	if result.update.App.Name != "test-app" {
		t.Errorf("expected app name 'test-app', got %q", result.update.App.Name)
	}
	if result.immediate != nil {
		t.Error("expected immediate to be nil for batchable event")
	}
	if result.delete != nil {
		t.Error("expected delete to be nil")
	}
}

func TestClassifyWatchEvent_AppDeleted(t *testing.T) {
	ev := services.ArgoApiEvent{Type: "app-deleted", AppName: "removed-app"}
	result := classifyWatchEvent(ev, 0)

	if result.delete == nil || result.delete.AppName != "removed-app" {
		t.Errorf("expected delete of 'removed-app', got %+v", result.delete)
	}
	if result.update != nil {
		t.Error("expected update to be nil")
	}
	if result.immediate != nil {
		t.Error("expected immediate to be nil for batchable event")
	}
}

func TestClassifyWatchEvent_AuthError(t *testing.T) {
	ev := services.ArgoApiEvent{Type: "auth-error", Error: fmt.Errorf("unauthorized")}
	result := classifyWatchEvent(ev, 0)

	if result.immediate == nil {
		t.Fatal("expected immediate to be non-nil for auth-error")
	}
	if _, ok := result.immediate.(model.AuthErrorMsg); !ok {
		t.Errorf("expected AuthErrorMsg, got %T", result.immediate)
	}
	if result.update != nil || result.delete != nil {
		t.Error("expected update/delete fields to be empty for non-batchable event")
	}
}

func TestClassifyWatchEvent_StatusChange(t *testing.T) {
	ev := services.ArgoApiEvent{Type: "status-change", Status: "Connected"}
	result := classifyWatchEvent(ev, 0)

	if result.immediate == nil {
		t.Fatal("expected immediate to be non-nil for status-change")
	}
	msg, ok := result.immediate.(model.StatusChangeMsg)
	if !ok {
		t.Fatalf("expected StatusChangeMsg, got %T", result.immediate)
	}
	if msg.Status != "Connected" {
		t.Errorf("expected status 'Connected', got %q", msg.Status)
	}
}

func TestConsumeWatchEvents_BatchesMultipleUpdates(t *testing.T) {
	m := &Model{
		watchChan: make(chan services.ArgoApiEvent, 10),
	}

	// Send multiple events quickly
	apps := []string{"app-1", "app-2", "app-3"}
	for _, name := range apps {
		m.watchChan <- services.ArgoApiEvent{
			Type: "app-updated",
			App:  &model.App{Name: name, Health: "Healthy"},
		}
	}

	cmd := m.consumeWatchEvents()
	msg := cmd()

	batch, ok := msg.(model.AppsBatchUpdateMsg)
	if !ok {
		t.Fatalf("expected AppsBatchUpdateMsg, got %T", msg)
	}
	if len(batch.Updates) != 3 {
		t.Errorf("expected 3 updates in batch, got %d", len(batch.Updates))
	}
	if len(batch.Deletes) != 0 {
		t.Errorf("expected 0 deletes, got %d", len(batch.Deletes))
	}
}

func TestConsumeWatchEvents_MixedUpdatesAndDeletes(t *testing.T) {
	m := &Model{
		watchChan: make(chan services.ArgoApiEvent, 10),
	}

	m.watchChan <- services.ArgoApiEvent{
		Type: "app-updated",
		App:  &model.App{Name: "app-1", Health: "Healthy"},
	}
	m.watchChan <- services.ArgoApiEvent{
		Type:    "app-deleted",
		AppName: "app-2",
	}
	m.watchChan <- services.ArgoApiEvent{
		Type: "app-updated",
		App:  &model.App{Name: "app-3", Health: "Degraded"},
	}

	cmd := m.consumeWatchEvents()
	msg := cmd()

	batch, ok := msg.(model.AppsBatchUpdateMsg)
	if !ok {
		t.Fatalf("expected AppsBatchUpdateMsg, got %T", msg)
	}
	if len(batch.Updates) != 2 {
		t.Errorf("expected 2 updates, got %d", len(batch.Updates))
	}
	if len(batch.Deletes) != 1 {
		t.Errorf("expected 1 delete, got %d", len(batch.Deletes))
	}
	if batch.Deletes[0].AppName != "app-2" {
		t.Errorf("expected delete of 'app-2', got %+v", batch.Deletes[0])
	}
	if len(batch.Operations) != 3 {
		t.Fatalf("expected 3 ordered operations, got %d", len(batch.Operations))
	}
	if batch.Operations[0].Type != model.AppBatchOperationUpdate || batch.Operations[0].Update == nil || batch.Operations[0].Update.App.Name != "app-1" {
		t.Fatalf("unexpected operation[0]: %#v", batch.Operations[0])
	}
	if batch.Operations[1].Type != model.AppBatchOperationDelete || batch.Operations[1].Delete == nil || batch.Operations[1].Delete.AppName != "app-2" {
		t.Fatalf("unexpected operation[1]: %#v", batch.Operations[1])
	}
	if batch.Operations[2].Type != model.AppBatchOperationUpdate || batch.Operations[2].Update == nil || batch.Operations[2].Update.App.Name != "app-3" {
		t.Fatalf("unexpected operation[2]: %#v", batch.Operations[2])
	}
}

func TestConsumeWatchEvents_ImmediateEventStopsBatching(t *testing.T) {
	m := &Model{
		watchChan: make(chan services.ArgoApiEvent, 10),
	}

	m.watchChan <- services.ArgoApiEvent{
		Type: "app-updated",
		App:  &model.App{Name: "app-1"},
	}
	m.watchChan <- services.ArgoApiEvent{
		Type:  "auth-error",
		Error: fmt.Errorf("token expired"),
	}
	// This event should NOT be in the batch (comes after immediate)
	m.watchChan <- services.ArgoApiEvent{
		Type: "app-updated",
		App:  &model.App{Name: "app-2"},
	}

	cmd := m.consumeWatchEvents()
	msg := cmd()

	batch, ok := msg.(model.AppsBatchUpdateMsg)
	if !ok {
		t.Fatalf("expected AppsBatchUpdateMsg, got %T", msg)
	}
	if len(batch.Updates) != 1 {
		t.Errorf("expected 1 update (before auth-error), got %d", len(batch.Updates))
	}
	if batch.Immediate == nil {
		t.Fatal("expected Immediate to carry the auth-error")
	}
	if _, ok := batch.Immediate.(model.AuthErrorMsg); !ok {
		t.Errorf("expected AuthErrorMsg in Immediate, got %T", batch.Immediate)
	}
}

func TestConsumeWatchEvents_NonBatchableFirstEvent(t *testing.T) {
	m := &Model{
		watchChan: make(chan services.ArgoApiEvent, 10),
	}

	m.watchChan <- services.ArgoApiEvent{
		Type:  "auth-error",
		Error: fmt.Errorf("forbidden"),
	}

	cmd := m.consumeWatchEvents()
	msg := cmd()

	// Non-batchable first event should be wrapped in AppsBatchUpdateMsg
	// so the batch handler continues the watch consumer chain.
	batch, ok := msg.(model.AppsBatchUpdateMsg)
	if !ok {
		t.Fatalf("expected AppsBatchUpdateMsg wrapping non-batchable event, so that the watch chain continues, got %T", msg)
	}
	if _, ok := batch.Immediate.(model.AuthErrorMsg); !ok {
		t.Fatalf("expected AuthErrorMsg in Immediate, got %T", batch.Immediate)
	}
}

func TestConsumeWatchEvents_TimerFlushes(t *testing.T) {
	m := &Model{
		watchChan: make(chan services.ArgoApiEvent, 10),
	}

	// Send one event, then nothing — the 500ms timer should flush it
	m.watchChan <- services.ArgoApiEvent{
		Type: "app-updated",
		App:  &model.App{Name: "lonely-app"},
	}

	start := time.Now()
	cmd := m.consumeWatchEvents()
	msg := cmd()
	elapsed := time.Since(start)

	batch, ok := msg.(model.AppsBatchUpdateMsg)
	if !ok {
		t.Fatalf("expected AppsBatchUpdateMsg, got %T", msg)
	}
	if len(batch.Updates) != 1 {
		t.Errorf("expected 1 update, got %d", len(batch.Updates))
	}
	// Should have waited roughly 500ms for the timer
	if elapsed < 400*time.Millisecond {
		t.Errorf("expected ~500ms wait for timer flush, but only waited %v", elapsed)
	}
	if elapsed > 2*time.Second {
		t.Errorf("expected ~500ms wait, but waited %v (too long)", elapsed)
	}
}

// A stream that delivers an event and then ends (EOF) leaves the event
// buffered in watchChan while watchDone is already closed. The consumer
// must drain the buffered event instead of racing the done signal —
// otherwise the last update of a stream is silently lost.
func TestConsumeWatchEvents_DeliversBufferedEventWhenWatchAlreadyEnded(t *testing.T) {
	oldDrain := watchBatchDrain
	watchBatchDrain = time.Millisecond
	t.Cleanup(func() { watchBatchDrain = oldDrain })

	// The select between watchChan and watchDone picks randomly when both
	// are ready, so a single run can pass by luck; require every run to
	// deliver.
	const enoughRunsToExposeARandomSelect = 50
	for i := 0; i < enoughRunsToExposeARandomSelect; i++ {
		ch := make(chan services.ArgoApiEvent, 1)
		done := make(chan struct{})
		ch <- services.ArgoApiEvent{
			Type: "app-updated",
			App:  &model.App{Name: "demo", Sync: "OutOfSync"},
		}
		close(done)

		m := &Model{watchChan: ch, watchDone: done}
		msg := m.consumeWatchEvents()()

		batch, ok := msg.(model.AppsBatchUpdateMsg)
		if !ok {
			t.Fatalf("iteration %d: buffered event dropped, the last update of the ended stream is lost, got %T", i, msg)
		}
		if len(batch.Updates) != 1 || batch.Updates[0].App.Sync != "OutOfSync" {
			t.Fatalf("iteration %d: unexpected batch %+v", i, batch)
		}
	}
}

// When the stream ends and nothing is left buffered, the consumer must
// report the end of the watch instead of letting the chain die silently —
// the model needs that signal to reconnect.
func TestConsumeWatchEvents_ReportsWatchEndWhenStreamEnds(t *testing.T) {
	ch := make(chan services.ArgoApiEvent, 1)
	done := make(chan struct{})
	close(done)
	streamEnded := new(atomic.Bool)
	streamEnded.Store(true)

	m := &Model{
		watchChan:          ch,
		watchDone:          done,
		watchStreamEnded:   streamEnded,
		watchStartSequence: 3,
		switchEpoch:        2,
	}
	msg := m.consumeWatchEvents()()

	ended, ok := msg.(watchEndedMsg)
	if !ok {
		t.Fatalf("expected watchEndedMsg, the model needs it to reconnect, got %T", msg)
	}
	if ended.startSequenceNum != 3 {
		t.Errorf("expected start sequence 3, got %d", ended.startSequenceNum)
	}
	if ended.switchEpoch != 2 {
		t.Errorf("expected epoch 2, got %d", ended.switchEpoch)
	}
}

// An intentional stop (cleanup during restart or context switch) is not a
// stream end and must not be reported as one.
func TestConsumeWatchEvents_StaysSilentWhenWatchStoppedIntentionally(t *testing.T) {
	ch := make(chan services.ArgoApiEvent, 1)
	done := make(chan struct{})
	close(done)
	streamNotEnded := new(atomic.Bool)

	m := &Model{
		watchChan:        ch,
		watchDone:        done,
		watchStreamEnded: streamNotEnded, // never set: forwarder was stopped, stream did not end
	}
	msg := m.consumeWatchEvents()()

	if msg != nil {
		t.Fatalf("expected nil for intentionally stopped watch, got %T", msg)
	}
}

// The end of the current watch must lead to a fresh watch start (after the
// reconnect delay) so live updates survive a dropped stream.
func TestWatchEndedMsg_ReconnectsCurrentWatch(t *testing.T) {
	oldDelay := watchReconnectDelay
	watchReconnectDelay = time.Millisecond
	t.Cleanup(func() { watchReconnectDelay = oldDelay })

	m := &Model{
		state:              model.NewAppState(),
		watchStartSequence: 3,
	}
	m.state.Server = &model.Server{BaseURL: "https://example.com", Token: "x"}

	_, cmd := m.Update(watchEndedMsg{startSequenceNum: 3, switchEpoch: 0})
	if cmd == nil {
		t.Fatal("expected a reconnect command for the current watch's end")
	}

	// Let the delayed reconnect fire and feed it back into Update.
	_, cmd = m.Update(cmd())
	if cmd == nil {
		t.Fatal("expected a watch start command after the reconnect delay")
	}
	if m.watchStartSequence != 4 {
		t.Fatalf("expected a new watch start (sequence 4), got %d", m.watchStartSequence)
	}
}

// Ends of superseded watches are routine (every restart ends the old
// stream) and must not trigger reconnects.
func TestWatchEndedMsg_IgnoresSupersededWatch(t *testing.T) {
	m := &Model{
		state:              model.NewAppState(),
		watchStartSequence: 5,
	}
	m.state.Server = &model.Server{BaseURL: "https://example.com", Token: "x"}

	_, cmd := m.Update(watchEndedMsg{startSequenceNum: 4, switchEpoch: 0})
	if cmd != nil {
		t.Fatal("expected no reconnect for a superseded watch's end, every restart ends the old stream")
	}
}

// After a context switch the old context's watch end is irrelevant — the
// new context manages its own watch.
func TestWatchEndedMsg_IgnoresPreviousContext(t *testing.T) {
	m := &Model{
		state:              model.NewAppState(),
		watchStartSequence: 5,
		switchEpoch:        2,
	}
	m.state.Server = &model.Server{BaseURL: "https://example.com", Token: "x"}

	_, cmd := m.Update(watchEndedMsg{startSequenceNum: 5, switchEpoch: 1})
	if cmd != nil {
		t.Fatal("expected no reconnect for a previous context's watch end, the new context runs its own watch")
	}
}

// The reconnect tick itself re-checks currency: if the watch was replaced
// during the delay, the tick must not start another stream.
func TestWatchReconnectMsg_IgnoresStaleReconnect(t *testing.T) {
	m := &Model{
		state:              model.NewAppState(),
		watchStartSequence: 6,
	}
	m.state.Server = &model.Server{BaseURL: "https://example.com", Token: "x"}

	_, cmd := m.Update(watchReconnectMsg{startSequenceNum: 5, switchEpoch: 0})
	if cmd != nil {
		t.Fatal("expected no watch start for a stale reconnect tick, the watch was replaced during the delay")
	}
	if m.watchStartSequence != 6 {
		t.Fatalf("expected sequence unchanged, got %d", m.watchStartSequence)
	}
}

func TestConsumeWatchEvents_NilChannel(t *testing.T) {
	m := &Model{watchChan: nil}

	cmd := m.consumeWatchEvents()
	msg := cmd()

	if msg != nil {
		t.Errorf("expected nil for nil watchChan, got %T", msg)
	}
}

func TestConsumeWatchEvents_ClosedChannel(t *testing.T) {
	ch := make(chan services.ArgoApiEvent)
	close(ch)
	m := &Model{watchChan: ch}

	cmd := m.consumeWatchEvents()
	msg := cmd()

	if msg != nil {
		t.Errorf("expected nil for closed watchChan, got %T", msg)
	}
}

func TestConsumeWatchEvents_GenerationTagged(t *testing.T) {
	m := &Model{
		watchChan:       make(chan services.ArgoApiEvent, 10),
		watchGeneration: 5,
	}

	m.watchChan <- services.ArgoApiEvent{
		Type: "app-updated",
		App:  &model.App{Name: "test"},
	}

	cmd := m.consumeWatchEvents()
	msg := cmd()

	batch, ok := msg.(model.AppsBatchUpdateMsg)
	if !ok {
		t.Fatalf("expected AppsBatchUpdateMsg, got %T", msg)
	}
	if batch.Generation != 5 {
		t.Errorf("expected generation 5, got %d", batch.Generation)
	}
}

func TestConsumeWatchEvents_CapturesChannelAtCallTime(t *testing.T) {
	// Verify that consumeWatchEvents captures the channel at call time,
	// not at execution time. This prevents races when the watch is restarted.
	oldCh := make(chan services.ArgoApiEvent, 10)
	m := &Model{watchChan: oldCh}

	// Create the command (captures oldCh)
	cmd := m.consumeWatchEvents()

	// Replace the channel (simulating a watch restart)
	chAfterRestart := make(chan services.ArgoApiEvent, 10)
	m.watchChan = chAfterRestart

	// Send event to OLD channel
	oldCh <- services.ArgoApiEvent{
		Type: "app-updated",
		App:  &model.App{Name: "from-old"},
	}

	// The command should read from the OLD channel
	msg := cmd()
	batch, ok := msg.(model.AppsBatchUpdateMsg)
	if !ok {
		t.Fatalf("expected AppsBatchUpdateMsg, got %T", msg)
	}
	if len(batch.Updates) != 1 || batch.Updates[0].App.Name != "from-old" {
		t.Errorf("expected update from old channel, a watch restart must not redirect a waiting command, got %v", batch.Updates)
	}
}

func TestSortedScopeProjects(t *testing.T) {
	tests := []struct {
		name     string
		input    map[string]bool
		expected []string
	}{
		{"nil map", nil, nil},
		{"empty map", map[string]bool{}, nil},
		{"single project", map[string]bool{"proj-a": true}, []string{"proj-a"}},
		{"multiple sorted", map[string]bool{"proj-c": true, "proj-a": true, "proj-b": true}, []string{"proj-a", "proj-b", "proj-c"}},
		{"with false values", map[string]bool{"proj-a": true, "proj-b": false, "proj-c": true}, []string{"proj-a", "proj-c"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := sortedScopeProjects(tt.input)
			if !stringSlicesEqual(result, tt.expected) {
				t.Errorf("sortedScopeProjects(%v) = %v, want %v", tt.input, result, tt.expected)
			}
		})
	}
}

func TestStringSlicesEqual(t *testing.T) {
	tests := []struct {
		name     string
		a, b     []string
		expected bool
	}{
		{"both nil", nil, nil, true},
		{"both empty", []string{}, []string{}, true},
		{"nil vs empty", nil, []string{}, true}, // both length 0
		{"equal", []string{"a", "b"}, []string{"a", "b"}, true},
		{"different length", []string{"a"}, []string{"a", "b"}, false},
		{"different content", []string{"a", "b"}, []string{"a", "c"}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := stringSlicesEqual(tt.a, tt.b)
			if result != tt.expected {
				t.Errorf("stringSlicesEqual(%v, %v) = %v, want %v", tt.a, tt.b, result, tt.expected)
			}
		})
	}
}

func TestMaybeRestartWatchForScope_NoChange(t *testing.T) {
	m := &Model{
		state:              model.NewAppState(),
		watchScopeProjects: nil,
	}
	// No scope set, no change → should return nil
	cmd := m.maybeRestartWatchForScope()
	if cmd != nil {
		t.Error("expected nil cmd when scope hasn't changed")
	}
}

func TestMaybeRestartWatchForScope_ScopeChanged(t *testing.T) {
	m := &Model{
		state:              model.NewAppState(),
		watchScopeProjects: nil,
		scopeVersion:       0,
	}
	// Set a project scope
	m.state.Selections.ScopeProjects = map[string]bool{"proj-a": true}

	cmd := m.maybeRestartWatchForScope()
	if cmd == nil {
		t.Fatal("expected non-nil cmd when scope changed")
	}
	if m.scopeVersion != 1 {
		t.Errorf("expected scopeVersion 1, got %d", m.scopeVersion)
	}
}

func TestMaybeRestartWatchForScope_SameScope(t *testing.T) {
	m := &Model{
		state:              model.NewAppState(),
		watchScopeProjects: []string{"proj-a"},
	}
	m.state.Selections.ScopeProjects = map[string]bool{"proj-a": true}

	cmd := m.maybeRestartWatchForScope()
	if cmd != nil {
		t.Error("expected nil cmd when scope matches current watch")
	}
}

func TestRestartWatchWithScope_DoesNotStopOldWatchBeforeStartSucceeds(t *testing.T) {
	stoppedOldWatch := false
	m := &Model{
		state: model.NewAppState(),
		watchCleanup: func() {
			stoppedOldWatch = true
		},
	}
	m.state.Server = &model.Server{BaseURL: "https://example.com", Token: "x"}
	m.state.Selections.ScopeProjects = map[string]bool{"proj-a": true}

	_ = m.restartWatchWithScope()

	if stoppedOldWatch {
		t.Fatal("expected old watch to remain active until new watch starts")
	}
}

func TestWatchStartedMsg_IgnoresStaleStartAndCleansItUp(t *testing.T) {
	staleCleanupCalled := false
	m := &Model{
		state:              model.NewAppState(),
		watchStartSequence: 5,
		watchGeneration:    2,
	}

	msg := watchStartedMsg{
		eventChan:        make(chan services.ArgoApiEvent),
		cleanup:          func() { staleCleanupCalled = true },
		generation:       3,
		scopeProjects:    []string{"proj-a"},
		startSequenceNum: 4, // stale
	}

	_, cmd := m.Update(msg)
	if cmd != nil {
		t.Fatal("expected nil cmd for stale watchStartedMsg")
	}
	if !staleCleanupCalled {
		t.Fatal("expected stale watch to be cleaned up")
	}
	if m.watchCleanup != nil {
		t.Fatal("expected active watch cleanup to remain unchanged")
	}
	if m.watchGeneration != 2 {
		t.Fatalf("expected generation unchanged, got %d", m.watchGeneration)
	}
}

func TestWatchStartedMsg_AppliesFreshStartAndStopsOldWatch(t *testing.T) {
	oldWatchStopped := false
	newWatchStopped := false
	eventChan := make(chan services.ArgoApiEvent)
	defer close(eventChan)

	m := &Model{
		state:              model.NewAppState(),
		watchStartSequence: 7,
		watchGeneration:    2,
		appWatchCleanup:    func() { oldWatchStopped = true },
	}

	msg := watchStartedMsg{
		eventChan:        eventChan,
		cleanup:          func() { newWatchStopped = true },
		generation:       3,
		scopeProjects:    []string{"proj-a", "proj-b"},
		startSequenceNum: 7,
	}

	_, cmd := m.Update(msg)
	u2StopOnCleanup(t, m)
	if cmd == nil {
		t.Fatal("expected consume command for fresh watch start")
	}
	if !oldWatchStopped {
		t.Fatal("expected old watch to be stopped after new start was confirmed")
	}
	if newWatchStopped {
		t.Fatal("did not expect new watch cleanup to run")
	}
	if m.watchGeneration != 3 {
		t.Fatalf("expected generation 3, got %d", m.watchGeneration)
	}
	if len(m.watchScopeProjects) != 2 || m.watchScopeProjects[0] != "proj-a" || m.watchScopeProjects[1] != "proj-b" {
		t.Fatalf("unexpected watch scope projects: %v", m.watchScopeProjects)
	}
	if m.watchCleanup == nil {
		t.Fatal("expected new watch cleanup to be stored")
	}
}

func TestAppsBatchUpdateMsg_PreservesDeleteThenUpdateOrder(t *testing.T) {
	m := &Model{state: model.NewAppState()}
	m.state.Apps = []model.App{{Name: "app-a", Health: "Old"}}
	m.state.Index = model.BuildAppIndex(m.state.Apps)

	msg := model.AppsBatchUpdateMsg{
		Operations: []model.AppBatchOperation{
			{Type: model.AppBatchOperationDelete, Delete: &model.AppDeletedMsg{AppName: "app-a"}},
			{Type: model.AppBatchOperationUpdate, Update: &model.AppUpdatedMsg{App: model.App{Name: "app-a", Health: "New"}}},
		},
		Generation: 0,
	}

	_, _ = m.Update(msg)

	if len(m.state.Apps) != 1 {
		t.Fatalf("expected app recreated by ordered operations, got %d apps", len(m.state.Apps))
	}
	if m.state.Apps[0].Health != "New" {
		t.Fatalf("expected recreated app health 'New', got %q", m.state.Apps[0].Health)
	}
}

func TestAppsBatchUpdateMsg_PreservesUpdateThenDeleteOrder(t *testing.T) {
	m := &Model{state: model.NewAppState()}
	m.state.Apps = []model.App{{Name: "app-a", Health: "Old"}}
	m.state.Index = model.BuildAppIndex(m.state.Apps)

	msg := model.AppsBatchUpdateMsg{
		Operations: []model.AppBatchOperation{
			{Type: model.AppBatchOperationUpdate, Update: &model.AppUpdatedMsg{App: model.App{Name: "app-a", Health: "New"}}},
			{Type: model.AppBatchOperationDelete, Delete: &model.AppDeletedMsg{AppName: "app-a"}},
		},
		Generation: 0,
	}

	_, _ = m.Update(msg)

	if len(m.state.Apps) != 0 {
		t.Fatalf("expected app deleted by ordered operations, got %d apps", len(m.state.Apps))
	}
}
