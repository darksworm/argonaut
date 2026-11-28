// File: sync_policy_save.go
// Description: Runs a confirmed sync-policy save and applies the result
// Version lookup happens under the target locks so a later save cannot write first
// Dependencies: Bubble Tea, pkg/api, pkg/model, pkg/services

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

// syncPolicyCmd patches the automated sync policy for each confirmed app
func (m *Model) syncPolicyCmd(writes []syncPolicyWrite, saveSeq int) tea.Cmd {
	epoch := m.switchEpoch
	targets := make([]model.AppActionTarget, len(writes))
	for i, write := range writes {
		targets[i] = write.target
	}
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

	server := m.state.Server
	serverVersion := m.state.APIVersion
	if m.syncPolicyLocks == nil {
		m.syncPolicyLocks = newSyncPolicyTargetLocks()
	}
	locks := m.syncPolicyLocks
	return func() tea.Msg {
		appService := api.NewApplicationService(server)
		applied, failed := applySyncPolicyWrites(locks, writes, func() {
			// Startup stores the server before the version request returns
			if serverVersion == "" {
				ctx, cancel := appcontext.WithAPITimeout(context.Background())
				v, err := services.NewArgoApiService(server).GetAPIVersion(ctx, server)
				cancel()
				if err != nil {
					cblog.With("component", "sync-policy").Warn("Argo CD version lookup failed", "err", err)
				} else {
					serverVersion = v
				}
			}
			cblog.With("component", "sync-policy").Info("Updating sync policy", "count", len(writes), "version", serverVersion)
		}, func(write syncPolicyWrite) (model.SyncPolicyApplied, error) {
			ctx, cancel := appcontext.WithAPITimeout(context.Background())
			storedEnabled, storedPrune, storedSelfHeal, err := appService.SetAutomatedSyncPolicy(ctx, write.target.AppName, write.target.AppNamespace, write.enabled, write.prune, write.selfHeal, serverVersion)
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
		})

		if len(failed) > 0 {
			cblog.With("component", "sync-policy").Error("Sync policy update partially failed",
				"failed", len(failed), "succeeded", len(applied), "total", len(writes))
			return model.SyncPolicyErrorMsg{
				Targets:     targets,
				Applied:     applied,
				Error:       fmt.Sprintf("Failed to update %d/%d applications: %s", len(failed), len(writes), strings.Join(failed, "; ")),
				Version:     serverVersion,
				SaveSeq:     saveSeq,
				SwitchEpoch: epoch,
			}
		}

		cblog.With("component", "sync-policy").Info("Sync policy update completed", "count", len(applied))
		return model.SyncPolicyCompletedMsg{Targets: targets, Applied: applied, Version: serverVersion, SaveSeq: saveSeq, SwitchEpoch: epoch}
	}
}

// applySyncPolicyWrites patches every target while holding those apps' locks
// prepare runs after the locks are taken, so a version lookup cannot let a
// later save write first. A later save that shares a target waits until this
// save has finished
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

// syncPolicyModalMatches reports whether this completion still belongs to the open dialog
func (m *Model) syncPolicyModalMatches(targets []model.AppActionTarget, saveSeq int) bool {
	st := m.state.Modals.SyncPolicy
	return st != nil && m.state.Mode == model.ModeConfirmSyncPolicy && st.SaveSeq == saveSeq && slices.Equal(st.Targets, targets)
}

// applySyncPolicyCompleted closes the syncPolicy modal and shows the new values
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

// syncPolicyAppKey is one app in the list, by name and namespace
type syncPolicyAppKey struct {
	name      string
	namespace string
}

// syncPolicyKey is the list-update identity for a confirmed target
func syncPolicyKey(target model.AppActionTarget) syncPolicyAppKey {
	ns := ""
	if target.AppNamespace != nil {
		ns = *target.AppNamespace
	}
	return syncPolicyAppKey{name: target.AppName, namespace: ns}
}

// rememberSyncPolicy copies a successful save onto the apps list
// A completion older than one already written for that app is skipped
// A watch that observed the policy after this save started keeps those values
func (m *Model) rememberSyncPolicy(applied []model.SyncPolicyApplied, saveSeq int) {
	if len(applied) == 0 {
		return
	}
	if m.syncPolicyAppliedSeq == nil {
		m.syncPolicyAppliedSeq = make(map[syncPolicyAppKey]int)
	}
	changed := false
	for i := range m.state.Apps {
		app := &m.state.Apps[i]
		for _, item := range applied {
			if app.Name != item.Target.AppName || !sameAppNamespace(app.AppNamespace, item.Target.AppNamespace) {
				continue
			}
			key := syncPolicyKey(item.Target)
			if prev := m.syncPolicyAppliedSeq[key]; prev > 0 && prev >= saveSeq {
				continue
			}
			if m.syncPolicyWatchAfterSave(key, saveSeq) {
				m.syncPolicyAppliedSeq[key] = saveSeq
				continue
			}
			app.AutoSyncEnabled = item.Enabled
			app.AutoSyncPrune = item.Prune
			app.AutoSyncSelfHeal = item.SelfHeal
			m.syncPolicyAppliedSeq[key] = saveSeq
			changed = true
		}
	}
	if changed {
		m.state.Index = model.BuildAppIndex(m.state.Apps)
	}
}

// applySyncPolicyError keeps the modal open when it is still the one
// that started this request, so the reason stays readable and the save can
// be retried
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

// closeSyncPolicyModal drops the modal so the next Ctrl+S starts clean
func (m *Model) closeSyncPolicyModal() {
	m.state.Mode = model.ModeNormal
	m.state.Modals.SyncPolicy = nil
}

// syncPolicyStatus is the status-line text after a successful save
func syncPolicyStatus(targets []model.AppActionTarget) string {
	if len(targets) == 1 {
		return "Sync policy updated for " + targets[0].AppName
	}
	return fmt.Sprintf("Sync policy updated for %d app(s)", len(targets))
}
