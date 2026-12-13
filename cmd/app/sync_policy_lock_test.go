// File: sync_policy_lock_test.go
// Description: Checks that overlapping sync-policy saves wait on a shared app
// and that disjoint apps still write at the same time
// Dependencies: pkg/model

package main

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/darksworm/argonaut/pkg/model"
)

// TestApplySyncPolicyWrites_OverlappingTargetWaits verifies save 2 cannot patch
// A while save 1 still owns A after a slow write to B
func TestApplySyncPolicyWrites_OverlappingTargetWaits(t *testing.T) {
	locks := newSyncPolicyTargetLocks()
	ns := "prod"
	a := model.AppActionTarget{AppName: "A", AppNamespace: &ns}
	b := model.AppActionTarget{AppName: "B", AppNamespace: &ns}
	save1 := []syncPolicyWrite{
		{target: b, enabled: true},
		{target: a, enabled: true},
	}
	save2 := []syncPolicyWrite{{target: a, enabled: false}}

	bStarted := make(chan struct{})
	bRelease := make(chan struct{})
	var order []string
	var mu sync.Mutex

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		applySyncPolicyWrites(locks, save1, nil, func(write syncPolicyWrite) (model.SyncPolicyApplied, error) {
			if write.target.AppName == "B" {
				close(bStarted)
				<-bRelease
			}
			mu.Lock()
			order = append(order, "1:"+write.target.AppName)
			mu.Unlock()
			return model.SyncPolicyApplied{Target: write.target, Enabled: write.enabled}, nil
		})
	}()
	<-bStarted

	save2Done := make(chan struct{})
	go func() {
		applySyncPolicyWrites(locks, save2, nil, func(write syncPolicyWrite) (model.SyncPolicyApplied, error) {
			mu.Lock()
			order = append(order, "2:"+write.target.AppName)
			mu.Unlock()
			return model.SyncPolicyApplied{Target: write.target, Enabled: write.enabled}, nil
		})
		close(save2Done)
	}()

	select {
	case <-save2Done:
		t.Fatal("save 2 wrote A while save 1 still owned it")
	case <-time.After(50 * time.Millisecond):
	}
	close(bRelease)
	wg.Wait()
	select {
	case <-save2Done:
	case <-time.After(2 * time.Second):
		t.Fatal("save 2 did not run after save 1 released A")
	}

	mu.Lock()
	got := append([]string(nil), order...)
	mu.Unlock()
	want := []string{"1:B", "1:A", "2:A"}
	if len(got) != len(want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
}

// TestApplySyncPolicyWrites_IndependentTargetsStayConcurrent verifies a save
// for C does not wait on an in-flight save that only owns B
func TestApplySyncPolicyWrites_IndependentTargetsStayConcurrent(t *testing.T) {
	locks := newSyncPolicyTargetLocks()
	ns := "prod"
	b := model.AppActionTarget{AppName: "B", AppNamespace: &ns}
	c := model.AppActionTarget{AppName: "C", AppNamespace: &ns}

	bStarted := make(chan struct{})
	bRelease := make(chan struct{})
	cDone := make(chan struct{})

	go func() {
		applySyncPolicyWrites(locks, []syncPolicyWrite{{target: b, enabled: true}}, nil, func(write syncPolicyWrite) (model.SyncPolicyApplied, error) {
			close(bStarted)
			<-bRelease
			return model.SyncPolicyApplied{Target: write.target}, nil
		})
	}()
	<-bStarted

	go func() {
		applySyncPolicyWrites(locks, []syncPolicyWrite{{target: c, enabled: false}}, nil, func(write syncPolicyWrite) (model.SyncPolicyApplied, error) {
			return model.SyncPolicyApplied{Target: write.target}, nil
		})
		close(cDone)
	}()

	select {
	case <-cDone:
	case <-time.After(2 * time.Second):
		t.Fatal("independent target C waited on B")
	}
	close(bRelease)
}

// TestApplySyncPolicyWrites_PartialFailureKeepsApplied verifies a failed
// target still leaves the successful writes in Applied
func TestApplySyncPolicyWrites_PartialFailureKeepsApplied(t *testing.T) {
	ns := "prod"
	web := syncPolicyWrite{target: model.AppActionTarget{AppName: "web", AppNamespace: &ns}, enabled: true}
	api := syncPolicyWrite{target: model.AppActionTarget{AppName: "api", AppNamespace: &ns}, enabled: true}

	applied, failed := applySyncPolicyWrites(newSyncPolicyTargetLocks(), []syncPolicyWrite{web, api}, nil, func(write syncPolicyWrite) (model.SyncPolicyApplied, error) {
		if write.target.AppName == "api" {
			return model.SyncPolicyApplied{}, fmt.Errorf("boom")
		}
		return model.SyncPolicyApplied{Target: write.target, Enabled: true}, nil
	})
	if len(applied) != 1 || applied[0].Target.AppName != "web" || !applied[0].Enabled {
		t.Fatalf("applied = %+v, want web", applied)
	}
	if len(failed) != 1 || failed[0] != "api: boom" {
		t.Fatalf("failed = %v, want api: boom", failed)
	}
}

// TestApplySyncPolicyWrites_PrepareRunsUnderLock verifies a version lookup
// cannot let a later save write first. prepare stands in for that lookup
func TestApplySyncPolicyWrites_PrepareRunsUnderLock(t *testing.T) {
	locks := newSyncPolicyTargetLocks()
	ns := "prod"
	a := model.AppActionTarget{AppName: "A", AppNamespace: &ns}
	save1 := []syncPolicyWrite{{target: a, enabled: true}}
	save2 := []syncPolicyWrite{{target: a, enabled: false}}

	prepStarted := make(chan struct{})
	prepRelease := make(chan struct{})
	save2Done := make(chan struct{})

	go func() {
		applySyncPolicyWrites(locks, save1, func() {
			close(prepStarted)
			<-prepRelease
		}, func(write syncPolicyWrite) (model.SyncPolicyApplied, error) {
			return model.SyncPolicyApplied{Target: write.target}, nil
		})
	}()
	<-prepStarted

	go func() {
		applySyncPolicyWrites(locks, save2, nil, func(write syncPolicyWrite) (model.SyncPolicyApplied, error) {
			return model.SyncPolicyApplied{Target: write.target}, nil
		})
		close(save2Done)
	}()

	select {
	case <-save2Done:
		t.Fatal("save 2 wrote while save 1 still looked up the version")
	case <-time.After(50 * time.Millisecond):
	}
	close(prepRelease)
	select {
	case <-save2Done:
	case <-time.After(2 * time.Second):
		t.Fatal("save 2 did not run after save 1 released the lock")
	}
}
