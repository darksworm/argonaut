package main

import "github.com/darksworm/argonaut/pkg/model"

type syncPolicyIssueKey struct {
	saveSeq int
	app     syncPolicyAppKey
}

func (m *Model) recordSyncPolicyIssue(saveSeq int, targets []model.AppActionTarget) {
	if m.syncPolicyIssuedAtWatch == nil {
		m.syncPolicyIssuedAtWatch = make(map[syncPolicyIssueKey]int)
	}
	for _, target := range targets {
		key := syncPolicyKey(target)
		m.syncPolicyIssuedAtWatch[syncPolicyIssueKey{saveSeq: saveSeq, app: key}] = m.syncPolicyWatchSeq[key]
	}
}

func (m *Model) noteSyncPolicyWatch(app model.App) {
	if m.syncPolicyWatchSeq == nil {
		m.syncPolicyWatchSeq = make(map[syncPolicyAppKey]int)
	}
	m.syncPolicyWatchSeq[syncPolicyKey(model.AppActionTarget{
		AppName:      app.Name,
		AppNamespace: app.AppNamespace,
	})]++
}

func autoSyncFieldsDiffer(previous, next model.App) bool {
	return previous.AutoSyncEnabled != next.AutoSyncEnabled ||
		previous.AutoSyncPrune != next.AutoSyncPrune ||
		previous.AutoSyncSelfHeal != next.AutoSyncSelfHeal
}

func (m *Model) syncPolicyWatchAfterSave(key syncPolicyAppKey, saveSeq int) bool {
	issued, ok := m.syncPolicyIssuedAtWatch[syncPolicyIssueKey{saveSeq: saveSeq, app: key}]
	if !ok {
		return false
	}
	return m.syncPolicyWatchSeq[key] > issued
}
