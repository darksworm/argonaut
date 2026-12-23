package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/api"
	appcontext "github.com/darksworm/argonaut/pkg/context"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/services"
)

func (m *Model) syncPolicyCmd(writes []syncPolicyWrite, saveSeq int) tea.Cmd {
	epoch := m.switchEpoch
	targets := syncPolicyWriteTargets(writes)
	if m.state.Server == nil {
		return func() tea.Msg {
			return model.SyncPolicyErrorMsg{
				Targets:     targets,
				Error:       "No server configured",
				SaveSeq:     saveSeq,
				SwitchEpoch: epoch,
			}
		}
	}

	save := &syncPolicySave{server: m.state.Server, version: m.state.APIVersion,
		writes: writes, targets: targets, saveSeq: saveSeq, epoch: epoch}
	if m.syncPolicyLocks == nil {
		m.syncPolicyLocks = newSyncPolicyTargetLocks()
	}
	save.locks = m.syncPolicyLocks
	return save.run
}

func syncPolicyWriteTargets(writes []syncPolicyWrite) []model.AppActionTarget {
	targets := make([]model.AppActionTarget, len(writes))
	for i, write := range writes {
		targets[i] = write.target
	}
	return targets
}

type syncPolicySave struct {
	server  *model.Server
	version string
	locks   *syncPolicyTargetLocks
	writes  []syncPolicyWrite
	targets []model.AppActionTarget
	saveSeq int
	epoch   int
}

func (s *syncPolicySave) run() tea.Msg {
	appService := api.NewApplicationService(s.server)
	applied, failed := applySyncPolicyWrites(s.locks, s.writes, s.prepareLocked, func(write syncPolicyWrite) (model.SyncPolicyApplied, error) {
		return s.writeOne(appService, write)
	})

	if len(failed) > 0 {
		return s.partialFailureMsg(applied, failed)
	}

	cblog.With("component", "sync-policy").Info("Sync policy update completed", "count", len(applied))
	return model.SyncPolicyCompletedMsg{Targets: s.targets, Applied: applied, Version: s.version, SaveSeq: s.saveSeq, SwitchEpoch: s.epoch}
}

func (s *syncPolicySave) prepareLocked() {
	if s.version == "" {
		s.lookUpVersion()
	}
	cblog.With("component", "sync-policy").Info("Updating sync policy", "count", len(s.writes), "version", s.version)
}

func (s *syncPolicySave) lookUpVersion() {
	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	v, err := services.NewArgoApiService(s.server).GetAPIVersion(ctx, s.server)
	cancel()
	if err != nil {
		cblog.With("component", "sync-policy").Warn("Argo CD version lookup failed", "err", err)
	} else {
		s.version = v
	}
}

func (s *syncPolicySave) writeOne(appService *api.ApplicationService, write syncPolicyWrite) (model.SyncPolicyApplied, error) {
	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	storedEnabled, storedPrune, storedSelfHeal, err := appService.SetAutomatedSyncPolicy(ctx, write.target.AppName, write.target.AppNamespace, write.enabled, write.prune, write.selfHeal, s.version)
	cancel()
	if err != nil {
		errMsg := extractUserFriendlyError(err)
		cblog.With("component", "sync-policy").Error("Sync policy update failed", "app", write.target.AppName, "err", err, "userMsg", errMsg)
		return model.SyncPolicyApplied{}, err
	}
	return model.SyncPolicyApplied{
		Target:   write.target,
		Enabled:  storedEnabled,
		Prune:    storedPrune,
		SelfHeal: storedSelfHeal,
	}, nil
}

func (s *syncPolicySave) partialFailureMsg(applied []model.SyncPolicyApplied, failed []string) tea.Msg {
	cblog.With("component", "sync-policy").Error("Sync policy update partially failed",
		"failed", len(failed), "succeeded", len(applied), "total", len(s.writes))
	return model.SyncPolicyErrorMsg{
		Targets:     s.targets,
		Applied:     applied,
		Error:       fmt.Sprintf("Failed to update %d/%d applications: %s", len(failed), len(s.writes), strings.Join(failed, "; ")),
		Version:     s.version,
		SaveSeq:     s.saveSeq,
		SwitchEpoch: s.epoch,
	}
}

func applySyncPolicyWrites(locks *syncPolicyTargetLocks, writes []syncPolicyWrite, prepare func(), writeOne func(syncPolicyWrite) (model.SyncPolicyApplied, error)) (applied []model.SyncPolicyApplied, failed []string) {
	if locks == nil {
		locks = newSyncPolicyTargetLocks()
	}
	keys := make([]syncPolicyAppKey, 0, len(writes))
	for _, write := range writes {
		keys = append(keys, syncPolicyKey(write.target))
	}
	locks.lockAll(keys)
	defer locks.unlockAll(keys)
	if prepare != nil {
		prepare()
	}

	for _, write := range writes {
		item, err := writeOne(write)
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s: %s", write.target.AppName, extractUserFriendlyError(err)))
			continue
		}
		applied = append(applied, item)
	}
	return applied, failed
}

func (m *Model) syncPolicyModalMatches(targets []model.AppActionTarget, saveSeq int) bool {
	st := m.state.Modals.SyncPolicy
	return st != nil && m.state.Mode == model.ModeConfirmSyncPolicy && st.SaveSeq == saveSeq && slices.Equal(st.Targets, targets)
}

func (m *Model) applySyncPolicyCompleted(msg model.SyncPolicyCompletedMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch {
		return m, nil
	}
	if msg.Version != "" {
		m.state.APIVersion = msg.Version
	}
	m.rememberSyncPolicy(msg.Applied, msg.SaveSeq)
	status := syncPolicyStatus(msg.Targets)
	m.statusService.Set(status)
	if m.syncPolicyModalMatches(msg.Targets, msg.SaveSeq) {
		m.closeSyncPolicyModal()
	}
	return m, m.showFooterNotice(status)
}

type syncPolicyAppKey struct {
	name      string
	namespace string
}

func syncPolicyKey(target model.AppActionTarget) syncPolicyAppKey {
	ns := ""
	if target.AppNamespace != nil {
		ns = *target.AppNamespace
	}
	return syncPolicyAppKey{name: target.AppName, namespace: ns}
}

func (m *Model) rememberSyncPolicy(applied []model.SyncPolicyApplied, saveSeq int) {
	if len(applied) == 0 {
		return
	}
	if m.syncPolicyAppliedSeq == nil {
		m.syncPolicyAppliedSeq = make(map[syncPolicyAppKey]int)
	}
	changed := false
	for i := range m.state.Apps {
		if m.rememberAppSyncPolicy(&m.state.Apps[i], applied, saveSeq) {
			changed = true
		}
	}
	if changed {
		m.state.Index = model.BuildAppIndex(m.state.Apps)
	}
}

func (m *Model) rememberAppSyncPolicy(app *model.App, applied []model.SyncPolicyApplied, saveSeq int) bool {
	changed := false
	for _, item := range applied {
		if m.rememberSyncPolicyItem(app, item, saveSeq) {
			changed = true
		}
	}
	return changed
}

func (m *Model) rememberSyncPolicyItem(app *model.App, item model.SyncPolicyApplied, saveSeq int) bool {
	if app.Name != item.Target.AppName || !sameAppNamespace(app.AppNamespace, item.Target.AppNamespace) {
		return false
	}
	key := syncPolicyKey(item.Target)
	if prev := m.syncPolicyAppliedSeq[key]; prev > 0 && prev >= saveSeq {
		return false
	}
	if m.syncPolicyWatchAfterSave(key, saveSeq) {
		m.syncPolicyAppliedSeq[key] = saveSeq
		return false
	}
	app.AutoSyncEnabled = item.Enabled
	app.AutoSyncPrune = item.Prune
	app.AutoSyncSelfHeal = item.SelfHeal
	m.syncPolicyAppliedSeq[key] = saveSeq
	return true
}

func (m *Model) applySyncPolicyError(msg model.SyncPolicyErrorMsg) (tea.Model, tea.Cmd) {
	if msg.SwitchEpoch != m.switchEpoch {
		return m, nil
	}
	if msg.Version != "" {
		m.state.APIVersion = msg.Version
	}
	m.rememberSyncPolicy(msg.Applied, msg.SaveSeq)
	status := fmt.Sprintf("Sync policy failed: %s", msg.Error)
	m.statusService.Set(status)
	notice := m.showFooterNotice(status)
	if !m.syncPolicyModalMatches(msg.Targets, msg.SaveSeq) {
		return m, notice
	}
	st := m.state.Modals.SyncPolicy
	st.Error = msg.Error
	st.Loading = false
	return m, notice
}

func (m *Model) closeSyncPolicyModal() {
	m.state.Mode = model.ModeNormal
	m.state.Modals.SyncPolicy = nil
}

func syncPolicyStatus(targets []model.AppActionTarget) string {
	if len(targets) == 1 {
		return "Sync policy updated for " + targets[0].AppName
	}
	return fmt.Sprintf("Sync policy updated for %d app(s)", len(targets))
}
