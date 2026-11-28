// File: sync_policy_watch.go
// Description: Keeps a watch-observed sync policy when it lands after a save
// rememberSyncPolicy must not replace values applyBatchAppUpdate already wrote

package main

import "github.com/darksworm/argonaut/pkg/model"

// syncPolicyIssueKey is the watch baseline captured when a given save started
type syncPolicyIssueKey struct {
	saveSeq int
	app     syncPolicyAppKey
}

// recordSyncPolicyIssue stores each target's watch count at the start of this save
func (m *Model) recordSyncPolicyIssue(saveSeq int, targets []model.AppActionTarget) {
	if m.syncPolicyIssuedAtWatch == nil {
		m.syncPolicyIssuedAtWatch = make(map[syncPolicyIssueKey]int)
	}
	for _, target := range targets {
		key := syncPolicyKey(target)
		m.syncPolicyIssuedAtWatch[syncPolicyIssueKey{saveSeq: saveSeq, app: key}] = m.syncPolicyWatchSeq[key]
	}
}

// noteSyncPolicyWatch records that the watch applied a sync policy for this app
func (m *Model) noteSyncPolicyWatch(app model.App) {
	if m.syncPolicyWatchSeq == nil {
		m.syncPolicyWatchSeq = make(map[syncPolicyAppKey]int)
	}
	m.syncPolicyWatchSeq[syncPolicyKey(model.AppActionTarget{
		AppName:      app.Name,
		AppNamespace: app.AppNamespace,
	})]++
}

// autoSyncFieldsDiffer reports whether the watch carried a different sync policy
func autoSyncFieldsDiffer(previous, next model.App) bool {
	return previous.AutoSyncEnabled != next.AutoSyncEnabled ||
		previous.AutoSyncPrune != next.AutoSyncPrune ||
		previous.AutoSyncSelfHeal != next.AutoSyncSelfHeal
}

// syncPolicyWatchAfterSave reports whether the watch wrote this app's policy
// after this save started
func (m *Model) syncPolicyWatchAfterSave(key syncPolicyAppKey, saveSeq int) bool {
	issued, ok := m.syncPolicyIssuedAtWatch[syncPolicyIssueKey{saveSeq: saveSeq, app: key}]
	if !ok {
		return false
	}
	return m.syncPolicyWatchSeq[key] > issued
}
