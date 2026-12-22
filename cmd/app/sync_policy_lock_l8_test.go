package main

import (
	"slices"
	"testing"
	"time"
)

func TestL8_SavesThatShareAppsLockThemInTheSameOrder(t *testing.T) {
	apiDev := syncPolicyAppKey{name: "api", namespace: "dev"}
	apiProd := syncPolicyAppKey{name: "api", namespace: "prod"}
	web := syncPolicyAppKey{name: "web", namespace: "dev"}
	want := []syncPolicyAppKey{apiDev, apiProd, web}

	for _, picked := range [][]syncPolicyAppKey{
		{apiDev, apiProd, web},
		{web, apiProd, apiDev},
		{apiProd, web, apiDev},
	} {
		if got := uniqueSortedSyncPolicyKeys(picked); !slices.Equal(got, want) {
			t.Errorf("picked %v: lock order = %v, want %v", picked, got, want)
		}
	}
}

func TestL8_ASaveWaitsForItsFirstAppBeforeItLocksTheNext(t *testing.T) {
	locks := newSyncPolicyTargetLocks()
	api := syncPolicyAppKey{name: "api", namespace: "dev"}
	web := syncPolicyAppKey{name: "web", namespace: "dev"}
	locks.mutex(api).Lock()
	locked := make(chan struct{})
	go func() {
		locks.lockAll([]syncPolicyAppKey{web, api})
		close(locked)
	}()

	time.Sleep(50 * time.Millisecond)

	if webIsFree := locks.mutex(web).TryLock(); !webIsFree {
		t.Fatal("the save holds web while it waits for api")
	}
	locks.mutex(web).Unlock()
	locks.mutex(api).Unlock()
	<-locked
	locks.unlockAll([]syncPolicyAppKey{api, web})
}

func TestL8_AnAppNamedTwiceInOneSaveIsLockedOnce(t *testing.T) {
	web := syncPolicyAppKey{name: "web", namespace: "dev"}

	if got := uniqueSortedSyncPolicyKeys([]syncPolicyAppKey{web, web}); !slices.Equal(got, []syncPolicyAppKey{web}) {
		t.Errorf("lock order = %v, want web once", got)
	}
}

func TestL8_SameNameAppsInTwoNamespacesHaveTheirOwnLock(t *testing.T) {
	locks := newSyncPolicyTargetLocks()
	dev := locks.mutex(syncPolicyAppKey{name: "web", namespace: "dev"})
	prod := locks.mutex(syncPolicyAppKey{name: "web", namespace: "prod"})

	if dev == prod {
		t.Error("web in dev and web in prod share a lock")
	}
	if again := locks.mutex(syncPolicyAppKey{name: "web", namespace: "dev"}); again != dev {
		t.Error("a second save of web in dev got another lock")
	}
}
