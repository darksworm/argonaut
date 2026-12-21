package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	stdErrors "errors"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/api"
	appcontext "github.com/darksworm/argonaut/pkg/context"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/neat"
	"github.com/darksworm/argonaut/pkg/services"
	"github.com/darksworm/argonaut/pkg/services/appdelete"
	yaml "gopkg.in/yaml.v3"
)

// startLoadingApplications initiates loading applications from ArgoCD API
func (m *Model) startLoadingApplications() tea.Cmd {
	cblog.With("component", "api_integration").Info("startLoadingApplications called")
	if m.state.Server == nil {
		epoch := m.switchEpoch
		return func() tea.Msg {
			return model.AuthErrorMsg{Error: fmt.Errorf("no server configured"), SwitchEpoch: epoch}
		}
	}

	epoch := m.switchEpoch   // capture at call time
	server := m.state.Server // capture at call time
	return func() tea.Msg {
		cblog.With("component", "api_integration").Info("startLoadingApplications: executing load")
		return loadApplicationsMsg(server, epoch)
	}
}

// loadApplicationsMsg lists the applications of server and maps the result
// to a message that carries epoch.
func loadApplicationsMsg(server *model.Server, epoch int) tea.Msg {
	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	defer cancel()

	apiService := services.NewArgoApiService(server)

	// Load applications with metadata (resourceVersion for watch coordination)
	result, err := apiService.ListApplicationsWithMeta(ctx, server)
	if err != nil {
		return appsLoadErrorMsg(err, epoch)
	}

	return model.AppsLoadedMsg{
		Apps:            result.Apps,
		ResourceVersion: result.ResourceVersion,
		SwitchEpoch:     epoch,
	}
}

// appsLoadErrorMsg maps an error of the application list to a message.
func appsLoadErrorMsg(err error, epoch int) tea.Msg {
	var argErr *apperrors.ArgonautError
	if stdErrors.As(err, &argErr) {
		if argErr.IsCategory(apperrors.ErrorAuth) || argErr.Code == "UNAUTHORIZED" || argErr.Code == "AUTHENTICATION_FAILED" || hasHTTPStatusCtx(argErr, 401, 403) {
			return model.AuthErrorMsg{Error: argErr, SwitchEpoch: epoch}
		}
		// Surface structured errors so error view can show details/context
		return model.StructuredErrorMsg{Error: argErr, SwitchEpoch: epoch}
	}
	if isAuthenticationError(err.Error()) {
		return model.AuthErrorMsg{Error: err, SwitchEpoch: epoch}
	}
	return model.ApiErrorMsg{Message: err.Error(), SwitchEpoch: epoch}
}

// watchStartedMsg indicates the watch stream has started
type watchStartedMsg struct {
	eventChan        <-chan services.ArgoApiEvent
	cleanup          func()
	generation       int
	scopeProjects    []string
	startSequenceNum int
}

// watchScopeDebounce is the delay before a scoped watch restart fires after a
// scope change. Overridable via ARGONAUT_WATCH_SCOPE_DEBOUNCE for tests.
var watchScopeDebounce = func() time.Duration {
	if v := os.Getenv("ARGONAUT_WATCH_SCOPE_DEBOUNCE"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= 0 {
			return d
		}
	}
	return 500 * time.Millisecond
}()

// watchBatchDrain is the maximum time the watch-event consumer batches
// updates before flushing to the UI. Larger values reduce render churn for
// busy streams; smaller values shorten time-to-first-render. Overridable
// via ARGONAUT_WATCH_BATCH_DRAIN for tests.
var watchBatchDrain = func() time.Duration {
	if v := os.Getenv("ARGONAUT_WATCH_BATCH_DRAIN"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= 0 {
			return d
		}
	}
	return 500 * time.Millisecond
}()

// watchScopeDebounceMsg is sent after watchScopeDebounce to trigger a scoped
// watch restart. The version field prevents stale debounce ticks from
// restarting the watch.
type watchScopeDebounceMsg struct {
	version int
}

// watchEndedMsg indicates the watch stream ended (EOF) with no replacement
// pending. Carries the identity of the ended watch so receivers can ignore
// ends from superseded streams (ADR-0003).
type watchEndedMsg struct {
	startSequenceNum int
	switchEpoch      int
}

// watchReconnectMsg fires after watchReconnectDelay to restart an ended
// watch. Carries the ended watch's identity for staleness gating.
type watchReconnectMsg struct {
	startSequenceNum int
	switchEpoch      int
}

// watchReconnectDelay is the pause before reconnecting an ended watch
// stream, so a server that instantly closes streams can't drive a hot
// reconnect loop. Overridable via ARGONAUT_WATCH_RECONNECT_DELAY for tests.
var watchReconnectDelay = func() time.Duration {
	if v := os.Getenv("ARGONAUT_WATCH_RECONNECT_DELAY"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= 0 {
			return d
		}
	}
	return time.Second
}()

// startWatchingApplications starts the real-time watch stream
func (m *Model) startWatchingApplications() tea.Cmd {
	return m.startWatchingApplicationsWithConfig(m.watchScopeProjects, m.watchGeneration)
}

func (m *Model) startWatchingApplicationsWithConfig(projects []string, generation int) tea.Cmd {
	cblog.With("component", "api_integration").Info("startWatchingApplications called",
		"watchChan_nil", m.watchChan == nil,
		"resourceVersion", m.lastResourceVersion,
		"scopeProjects", projects,
		"generation", generation)
	if m.state.Server == nil {
		return nil
	}

	m.watchStartSequence++
	// Capture values at call time (before closure executes)
	req := appWatchRequest{
		startSeq:        m.watchStartSequence,
		resourceVersion: m.lastResourceVersion,
		projects:        append([]string(nil), projects...),
		generation:      generation,
		epoch:           m.switchEpoch,
		server:          m.state.Server,
	}
	return req.start
}

// appWatchRequest is what the app watch command captures when it is built.
type appWatchRequest struct {
	startSeq        int
	resourceVersion string
	projects        []string
	generation      int
	epoch           int
	server          *model.Server
}

// start opens the app watch stream and maps the result to a message.
func (r appWatchRequest) start() tea.Msg {
	cblog.With("component", "api_integration").Info("startWatchingApplications: executing watch setup",
		"resourceVersion", r.resourceVersion,
		"projects", r.projects,
		"generation", r.generation,
		"start_seq", r.startSeq)
	ctx := context.Background()
	apiService := services.NewArgoApiService(r.server)
	watchOpts := &api.WatchOptions{
		ResourceVersion: r.resourceVersion,
		Fields:          api.AppWatchFields,
		Projects:        r.projects,
	}
	eventChan, cleanup, err := apiService.WatchApplicationsWithOptions(ctx, r.server, watchOpts)
	if err != nil {
		return appWatchErrorMsg(err, "Failed to start watch: ", r.epoch)
	}

	// Return message with the event channel so Update can set it properly
	cblog.With("component", "watch").Info("Watch started successfully, returning watchStartedMsg")
	return watchStartedMsg{
		eventChan:        eventChan,
		cleanup:          cleanup,
		generation:       r.generation,
		scopeProjects:    r.projects,
		startSequenceNum: r.startSeq,
	}
}

// appWatchErrorMsg maps an error of the app watch to a message: auth-related
// errors become AuthErrorMsg. prefix goes before the text of a plain error.
func appWatchErrorMsg(err error, prefix string, epoch int) tea.Msg {
	var argErr *apperrors.ArgonautError
	if stdErrors.As(err, &argErr) {
		if hasHTTPStatusCtx(argErr, 401, 403) || argErr.IsCategory(apperrors.ErrorAuth) || argErr.IsCode("UNAUTHORIZED") || argErr.IsCode("AUTHENTICATION_FAILED") {
			return model.AuthErrorMsg{Error: err, SwitchEpoch: epoch}
		}
		return model.StructuredErrorMsg{Error: argErr, SwitchEpoch: epoch}
	}
	if isAuthenticationError(err.Error()) {
		return model.AuthErrorMsg{Error: err, SwitchEpoch: epoch}
	}
	return model.ApiErrorMsg{Message: prefix + err.Error(), SwitchEpoch: epoch}
}

// fetchAPIVersion fetches the ArgoCD API version and updates state
func (m *Model) fetchAPIVersion() tea.Cmd {
	epoch := m.switchEpoch // capture at call time
	server := m.state.Server
	if server == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := appcontext.WithAPITimeout(context.Background())
		defer cancel()
		apiService := services.NewArgoApiService(server)
		v, err := apiService.GetAPIVersion(ctx, server)
		if err != nil {
			return model.StatusChangeMsg{Status: "Version: unknown"}
		}
		return model.SetAPIVersionMsg{Version: v, Server: server, SwitchEpoch: epoch}
	}
}

// eventResult holds the classification of a single watch event
type eventResult struct {
	update    *model.AppUpdatedMsg // non-nil for app-updated events
	delete    *model.AppDeletedMsg // non-nil for app-deleted events
	immediate tea.Msg              // non-nil for non-batchable events (auth-error, api-error, etc.)
}

func (r eventResult) toBatchOperation() (model.AppBatchOperation, bool) {
	if r.update != nil {
		return model.AppBatchOperation{
			Type:   model.AppBatchOperationUpdate,
			Update: r.update,
		}, true
	}
	if r.delete != nil {
		return model.AppBatchOperation{
			Type:   model.AppBatchOperationDelete,
			Delete: r.delete,
		}, true
	}
	return model.AppBatchOperation{}, false
}

// classifyWatchEvent converts a service event into an eventResult for batching.
// Batchable events (app-updated, app-deleted) are returned via the update/delete fields.
// Non-batchable events (auth-error, api-error, etc.) are returned via immediate field.
// epoch is included in all immediate messages so they pass epoch gating when re-dispatched.
func classifyWatchEvent(ev services.ArgoApiEvent, epoch int) eventResult {
	switch ev.Type {
	case "app-updated":
		if ev.App != nil {
			return appUpdatedResult(ev)
		}
	case "app-deleted":
		if ev.AppName != "" {
			return eventResult{delete: &model.AppDeletedMsg{AppName: ev.AppName, AppNamespace: ev.AppNamespace}}
		}
	case "apps-loaded":
		if ev.Apps != nil {
			return eventResult{immediate: model.AppsLoadedMsg{Apps: ev.Apps, SwitchEpoch: epoch}}
		}
	case "status-change":
		if ev.Status != "" {
			return eventResult{immediate: model.StatusChangeMsg{Status: ev.Status}}
		}
	case "auth-error":
		if ev.Error != nil {
			return eventResult{immediate: model.AuthErrorMsg{Error: ev.Error, SwitchEpoch: epoch}}
		}
	case "api-error":
		if ev.Error != nil {
			return eventResult{immediate: appWatchErrorMsg(ev.Error, "", epoch)}
		}
	}
	return eventResult{}
}

// appUpdatedResult is the update of an app-updated event, with the resource
// statuses as JSON.
func appUpdatedResult(ev services.ArgoApiEvent) eventResult {
	var resourcesData []byte
	if len(ev.Resources) > 0 {
		resourcesData, _ = json.Marshal(ev.Resources)
	}
	return eventResult{update: &model.AppUpdatedMsg{App: *ev.App, ResourcesJSON: resourcesData}}
}

// consumeWatchEvents reads events from the watch channel, batching app-updated
// and app-deleted events for up to 500ms to reduce render cycles.
// Non-batchable events (auth-error, api-error, etc.) are returned immediately
// or included in the batch's Immediate field if encountered during batching.
//
// IMPORTANT: ch and gen are captured at call time so that if the watch is restarted
// (m.watchChan replaced), this closure operates on the old channel and produces a
// batch tagged with the old generation. The handler checks the generation to avoid
// spawning duplicate consumers for the new channel.
func (m *Model) consumeWatchEvents() tea.Cmd {
	w := appWatchConsumer{
		ch:          m.watchChan,
		gen:         m.watchGeneration,
		done:        m.watchDone,
		epoch:       m.switchEpoch,
		seq:         m.watchStartSequence,
		streamEnded: m.watchStreamEnded,
	}
	return w.consume
}

// appWatchConsumer is what consumeWatchEvents captures when it is built.
type appWatchConsumer struct {
	ch          chan services.ArgoApiEvent
	gen         int
	done        chan struct{}
	epoch       int
	seq         int
	streamEnded *atomic.Bool
}

// consume waits for the first event, then batches the events that follow.
func (w appWatchConsumer) consume() tea.Msg {
	if w.ch == nil {
		cblog.With("component", "watch").Debug("consumeWatchEvents: watchChan is nil")
		return nil
	}
	ev, ok, endMsg := w.first()
	if !ok {
		return endMsg
	}

	result := classifyWatchEvent(ev, w.epoch)

	// If first event is non-batchable, wrap it in a batch so the
	// AppsBatchUpdateMsg handler continues the watch consumer chain.
	if result.immediate != nil {
		return model.AppsBatchUpdateMsg{
			Immediate:   result.immediate,
			Generation:  w.gen,
			SwitchEpoch: w.epoch,
		}
	}

	var batch appWatchBatch
	batch.add(result)
	w.drain(&batch)
	return w.batchMsg(batch)
}

// first blocks on the first event. ok is false when there is none; then
// endMsg is what the command returns: nil, or watchEndedMsg when the stream
// ended by itself.
func (w appWatchConsumer) first() (ev services.ArgoApiEvent, ok bool, endMsg tea.Msg) {
	// Block on first event (also listen on done so we don't block forever
	// when cleanupAppWatcher stops the forwarding goroutine).
	select {
	case ev, ok = <-w.ch:
		if !ok {
			cblog.With("component", "watch").Debug("consumeWatchEvents: watchChan closed")
		}
		return ev, ok, nil
	case <-w.done:
		return w.firstAfterDone()
	}
}

// firstAfterDone takes an event that is still buffered after done.
func (w appWatchConsumer) firstAfterDone() (services.ArgoApiEvent, bool, tea.Msg) {
	// done and a buffered event can be ready at the same time (a
	// stream that emits and then ends); select picks randomly, so
	// drain the channel before treating the watch as finished.
	select {
	case ev, ok := <-w.ch:
		if !ok {
			cblog.With("component", "watch").Debug("consumeWatchEvents: watchChan closed")
		}
		return ev, ok, nil
	default:
		cblog.With("component", "watch").Debug("consumeWatchEvents: watchDone signaled")
		if w.streamEnded != nil && w.streamEnded.Load() {
			return services.ArgoApiEvent{}, false, watchEndedMsg{startSequenceNum: w.seq, switchEpoch: w.epoch}
		}
		// Intentional stop (cleanup) — no reconnect.
		return services.ArgoApiEvent{}, false, nil
	}
}

// drain adds the events that arrive within watchBatchDrain to the batch. It
// stops early when the channel closes or a non-batchable event arrives.
func (w appWatchConsumer) drain(batch *appWatchBatch) {
	timer := time.NewTimer(watchBatchDrain)
	defer timer.Stop()

	more := true
	for more {
		more = w.drainOne(batch, timer.C)
	}
}

// drainOne waits for one event or the timer and reports whether to go on.
func (w appWatchConsumer) drainOne(batch *appWatchBatch, timeout <-chan time.Time) bool {
	select {
	case ev, ok := <-w.ch:
		if !ok {
			return false
		}
		return batch.addOrEnd(classifyWatchEvent(ev, w.epoch))
	case <-timeout:
		return false
	}
}

// batchMsg logs the batch and wraps it in the message of this watch.
func (w appWatchConsumer) batchMsg(batch appWatchBatch) tea.Msg {
	cblog.With("component", "watch").Debug("consumeWatchEvents: batch complete",
		"updates", len(batch.updates),
		"deletes", len(batch.deletes),
		"has_immediate", batch.immediate != nil,
		"generation", w.gen)

	return model.AppsBatchUpdateMsg{
		Updates:     batch.updates,
		Deletes:     batch.deletes,
		Operations:  batch.operations,
		Immediate:   batch.immediate,
		Generation:  w.gen,
		SwitchEpoch: w.epoch,
	}
}

// appWatchBatch collects the events of one consumeWatchEvents run.
type appWatchBatch struct {
	updates    []model.AppUpdatedMsg
	deletes    []model.AppDeletedMsg
	operations []model.AppBatchOperation
	immediate  tea.Msg
}

// addOrEnd adds a batchable event and reports true. A non-batchable event
// ends the batch as its immediate message.
func (b *appWatchBatch) addOrEnd(result eventResult) bool {
	if result.immediate != nil {
		b.immediate = result.immediate
		return false
	}
	b.add(result)
	return true
}

// add adds the update or delete of a batchable event.
func (b *appWatchBatch) add(result eventResult) {
	if result.update != nil {
		b.updates = append(b.updates, *result.update)
	}
	if result.delete != nil {
		b.deletes = append(b.deletes, *result.delete)
	}
	if op, ok := result.toBatchOperation(); ok {
		b.operations = append(b.operations, op)
	}
}

// maybeRestartWatchForScope checks if the current watch stream's project filter
// differs from the user's active ScopeProjects selection. If different, it schedules
// a debounced watch restart (500ms) to avoid thrashing during rapid navigation.
func (m *Model) maybeRestartWatchForScope() tea.Cmd {
	newProjects := sortedScopeProjects(m.state.Selections.ScopeProjects)
	if stringSlicesEqual(newProjects, m.watchScopeProjects) {
		return nil // No change
	}
	cblog.With("component", "watch").Info("maybeRestartWatchForScope: scope changed, scheduling restart",
		"current", m.watchScopeProjects,
		"new", newProjects)
	m.scopeVersion++
	version := m.scopeVersion
	return tea.Tick(watchScopeDebounce, func(t time.Time) tea.Msg {
		return watchScopeDebounceMsg{version: version}
	})
}

// restartWatchWithScope stops the current watch stream and starts a new one
// filtered to the active ScopeProjects. This reduces ongoing SSE traffic when
// the user has drilled down to specific projects.
func (m *Model) restartWatchWithScope() tea.Cmd {
	newProjects := sortedScopeProjects(m.state.Selections.ScopeProjects)
	targetGeneration := m.watchGeneration + 1
	cblog.With("component", "watch").Info("restartWatchWithScope: restarting watch",
		"projects", newProjects,
		"target_generation", targetGeneration)

	// Start the new watch first; once it is confirmed via watchStartedMsg,
	// we stop the old stream to avoid dropping updates during setup failures.
	return m.startWatchingApplicationsWithConfig(newProjects, targetGeneration)
}

// sortedScopeProjects extracts project names from a scope map and returns them sorted.
func sortedScopeProjects(scope map[string]bool) []string {
	var projects []string
	for p, ok := range scope {
		if ok {
			projects = append(projects, p)
		}
	}
	sort.Strings(projects)
	return projects
}

// stringSlicesEqual returns true if two string slices have equal content.
func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// startDiffSession loads diffs and opens the diff pager
func (m *Model) startDiffSession(appName string, appNamespace *string) tea.Cmd {
	if m.state.Server == nil {
		epoch := m.switchEpoch
		return func() tea.Msg {
			return model.ApiErrorMsg{Message: "No server configured", SwitchEpoch: epoch}
		}
	}
	session := appDiffSession{m: m, epoch: m.switchEpoch, server: m.state.Server, appName: appName, appNamespace: appNamespace}
	return session.run
}

type appDiffSession struct {
	m            *Model
	epoch        int
	server       *model.Server
	appName      string
	appNamespace *string
}

func (s appDiffSession) run() tea.Msg {
	ctx, cancel := appcontext.WithMinAPITimeout(context.Background(), 45*time.Second)
	defer cancel()

	apiService := services.NewArgoApiService(s.server)
	diffs, err := apiService.GetResourceDiffs(ctx, s.server, s.appName, s.appNamespace)
	if err != nil {
		return model.ApiErrorMsg{Message: "Failed to load diffs: " + err.Error(), SwitchEpoch: s.epoch}
	}

	normalizedDocs, predictedDocs := appDiffDocs(diffs)
	if len(normalizedDocs) == 0 && len(predictedDocs) == 0 {
		return model.SetModeMsg{Mode: model.ModeNoDiff}
	}
	return s.m.showLiveDiff(liveDiffDocs{epoch: s.epoch, title: s.appName, normalized: normalizedDocs, predicted: predictedDocs})
}

func appDiffDocs(diffs []services.ResourceDiff) ([]string, []string) {
	normalizedDocs := make([]string, 0)
	predictedDocs := make([]string, 0)
	for _, d := range diffs {
		// Filter out hook resources (like ArgoCD UI does)
		if d.Hook {
			continue
		}

		normalizedYAML, predictedYAML := resourceDiffYAML(d)

		// Filter out resources with identical states (like ArgoCD UI does)
		if normalizedYAML == predictedYAML {
			continue
		}

		normalizedDocs = appendNonEmptyDiffDoc(normalizedDocs, normalizedYAML)
		predictedDocs = appendNonEmptyDiffDoc(predictedDocs, predictedYAML)
	}
	return normalizedDocs, predictedDocs
}

func appendNonEmptyDiffDoc(docs []string, doc string) []string {
	if doc != "" {
		return append(docs, doc)
	}
	return docs
}

// startResourceDiffSession loads the diff for a specific resource and opens the diff pager
func (m *Model) startResourceDiffSession(res ResourceIdentifier) tea.Cmd {
	if m.state.Server == nil {
		epoch := m.switchEpoch
		return func() tea.Msg {
			return model.ApiErrorMsg{Message: "No server configured", SwitchEpoch: epoch}
		}
	}
	session := resourceDiffSession{m: m, epoch: m.switchEpoch, server: m.state.Server, res: res}
	return session.run
}

type resourceDiffSession struct {
	m      *Model
	epoch  int
	server *model.Server
	res    ResourceIdentifier
}

func (s resourceDiffSession) run() tea.Msg {
	ctx, cancel := appcontext.WithMinAPITimeout(context.Background(), 45*time.Second)
	defer cancel()

	apiService := services.NewArgoApiService(s.server)
	diffs, err := apiService.GetResourceDiffs(ctx, s.server, s.res.AppName, s.res.AppNamespace)
	if err != nil {
		return model.ApiErrorMsg{Message: "Failed to load diffs: " + err.Error(), SwitchEpoch: s.epoch}
	}

	targetDiff := findResourceDiffTarget(diffs, s.res)
	if targetDiff == nil || targetDiff.Hook {
		return model.SetModeMsg{Mode: model.ModeNoDiff}
	}

	normalizedYAML, predictedYAML := resourceDiffYAML(*targetDiff)
	if normalizedYAML == predictedYAML {
		return model.SetModeMsg{Mode: model.ModeNoDiff}
	}

	docs := liveDiffDocs{epoch: s.epoch, title: resourceDiffTitle(s.res), normalized: []string{normalizedYAML}, predicted: []string{predictedYAML}}
	return s.m.showLiveDiff(docs)
}

func findResourceDiffTarget(diffs []services.ResourceDiff, res ResourceIdentifier) *services.ResourceDiff {
	for i := range diffs {
		d := &diffs[i]
		if d.Group == res.Group && d.Kind == res.Kind && d.Name == res.Name && d.Namespace == res.Namespace {
			return d
		}
	}
	return nil
}

func resourceDiffTitle(res ResourceIdentifier) string {
	if res.Namespace != "" {
		return fmt.Sprintf("%s/%s/%s", res.Namespace, res.Kind, res.Name)
	}
	return fmt.Sprintf("%s/%s", res.Kind, res.Name)
}

func resourceDiffYAML(d services.ResourceDiff) (string, string) {
	normalizedYAML := ""
	predictedYAML := ""
	if d.NormalizedLiveState != "" {
		normalizedYAML = cleanManifestToYAML(d.NormalizedLiveState)
	}
	if d.PredictedLiveState != "" {
		predictedYAML = cleanManifestToYAML(d.PredictedLiveState)
	}
	return normalizedYAML, predictedYAML
}

type liveDiffDocs struct {
	epoch      int
	title      string
	normalized []string
	predicted  []string
}

func (m *Model) showLiveDiff(docs liveDiffDocs) tea.Msg {
	leftFile, _ := writeTempYAML("current-", docs.normalized)
	rightFile, _ := writeTempYAML("predicted-", docs.predicted)

	// Build raw unified diff via git (no color so delta can format it)
	cmd := sessionGitDiffCommand(leftFile, rightFile)
	out, err := cmd.CombinedOutput()
	if err != nil && cmd.ProcessState != nil && cmd.ProcessState.ExitCode() != 1 {
		return model.ApiErrorMsg{Message: "Diff failed: " + err.Error(), SwitchEpoch: docs.epoch}
	}
	cleaned := stripDiffHeader(string(out))
	if strings.TrimSpace(cleaned) == "" {
		return model.SetModeMsg{Mode: model.ModeNoDiff}
	}

	if viewer := m.config.GetDiffViewer(); viewer != "" {
		return m.openInteractiveDiffViewer(leftFile, rightFile, viewer)
	}

	formatted := m.formatSessionDiff(cleaned, docs.title)
	title := fmt.Sprintf("%s - Live vs Desired", docs.title)
	return m.openDiffPager(title, formatted)()
}

func writeTempYAML(prefix string, docs []string) (string, error) {
	f, err := os.CreateTemp("", prefix+"*.yaml")
	if err != nil {
		return "", err
	}
	content := strings.Join(docs, "\n---\n")
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func cleanManifestToYAML(jsonOrYaml string) string {
	// Use kubectl-neat implementation to clean the manifest
	cleaned, err := neat.CleanYAMLToJSON(jsonOrYaml)
	if err != nil {
		// If cleaning fails, return original
		return jsonOrYaml
	}

	// Convert cleaned JSON back to YAML
	var obj interface{}
	if err := json.Unmarshal([]byte(cleaned), &obj); err != nil {
		return jsonOrYaml
	}

	yamlBytes, err := yaml.Marshal(obj)
	if err != nil {
		return jsonOrYaml
	}

	return string(yamlBytes)
}

// startLoadingResourceTree loads the resource tree for the given app
func (m *Model) startLoadingResourceTree(app model.App) tea.Cmd {
	if m.state.Server == nil {
		return func() tea.Msg {
			return model.ApiErrorMsg{Message: "No server configured"}
		}
	}
	load := resourceTreeLoad{app: app, epoch: m.switchEpoch, server: m.state.Server}
	return load.run
}

// resourceTreeLoad is what the tree load command captures when it is built.
type resourceTreeLoad struct {
	app    model.App
	epoch  int
	server *model.Server
}

// run fetches the tree and the resource statuses of the app and maps them
// to a message.
func (l resourceTreeLoad) run() tea.Msg {
	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	defer cancel()

	argo := services.NewArgoApiService(l.server)
	appNamespace := resourceTreeAppNamespace(l.app)
	tree, err := argo.GetResourceTree(ctx, l.server, l.app.Name, appNamespace)
	if err != nil {
		return model.ApiErrorMsg{Message: err.Error(), SwitchEpoch: l.epoch}
	}
	// Marshal to JSON to avoid import cycle in model messages
	data, merr := json.Marshal(tree)
	if merr != nil {
		return model.ApiErrorMsg{Message: merr.Error(), SwitchEpoch: l.epoch}
	}

	return model.ResourceTreeLoadedMsg{
		AppName:       l.app.Name,
		AppNamespace:  appNamespace,
		Health:        l.app.Health,
		Sync:          l.app.Sync,
		TreeJSON:      data,
		ResourcesJSON: l.resourcesJSON(ctx, argo),
		SwitchEpoch:   l.epoch,
	}
}

// resourcesJSON fetches the app details for status.resources, the sync
// status of each resource. It is nil when the fetch fails or there are none.
func (l resourceTreeLoad) resourcesJSON(ctx context.Context, argo services.ArgoApiService) []byte {
	argoApp, appErr := argo.GetApplication(ctx, l.server, l.app.Name, l.app.AppNamespace)
	var resourcesData []byte
	if appErr == nil && argoApp != nil && len(argoApp.Status.Resources) > 0 {
		resourcesData, _ = json.Marshal(argoApp.Status.Resources)
	}
	return resourcesData
}

// resourceTreeAppNamespace is the app's namespace, or "" when it has none.
func resourceTreeAppNamespace(app model.App) string {
	if app.AppNamespace != nil {
		return *app.AppNamespace
	}
	return ""
}

// startWatchingResourceTree starts a streaming watcher for resource tree updates
type treeWatchStartedMsg struct{ cleanup func() }

func (m *Model) startWatchingResourceTree(app model.App) tea.Cmd {
	if m.state.Server == nil {
		return nil
	}
	server := m.state.Server // capture at call time
	done := m.treeStreamDone // capture at call time
	return func() tea.Msg {
		ctx := context.Background()
		apiService := services.NewArgoApiService(server)
		appNamespace := resourceTreeAppNamespace(app)
		cblog.With("component", "ui").Info("Starting tree watch", "app", app.Name)
		ch, cleanup, err := apiService.WatchResourceTree(ctx, server, app.Name, appNamespace)
		if err != nil {
			cblog.With("component", "ui").Error("Tree watch failed", "err", err, "app", app.Name)
			return model.StatusChangeMsg{Status: "Tree watch failed: " + err.Error()}
		}
		fwd := &treeEventForward{appName: app.Name, appNamespace: appNamespace, ch: ch, done: done}
		go m.forwardTreeEvents(fwd)
		return treeWatchStartedMsg{cleanup: cleanup}
	}
}

// treeEventForward is the state of one tree watch goroutine: it forwards
// the trees of ch until ch closes or done is signalled.
type treeEventForward struct {
	appName      string
	appNamespace string
	ch           <-chan *api.ResourceTree
	done         chan struct{}
	eventCount   int
}

// forwardTreeEvents sends the trees of a tree watch to the tree stream.
func (m *Model) forwardTreeEvents(fwd *treeEventForward) {
	more := true
	for more {
		more = m.forwardTreeEvent(fwd)
	}
}

// forwardTreeEvent handles one tree or the done signal and reports whether
// to go on.
func (m *Model) forwardTreeEvent(fwd *treeEventForward) bool {
	select {
	case t, ok := <-fwd.ch:
		if !ok {
			cblog.With("component", "ui").Info("Tree watch channel closed", "app", fwd.appName, "events", fwd.eventCount)
			return false
		}
		m.deliverTreeEvent(fwd, t)
		return true
	case <-fwd.done:
		cblog.With("component", "ui").Info("Tree watch cancelled via done signal", "app", fwd.appName)
		return false
	}
}

// deliverTreeEvent sends one tree to the tree stream; a nil tree is skipped.
func (m *Model) deliverTreeEvent(fwd *treeEventForward, t *api.ResourceTree) {
	if t == nil {
		return
	}
	fwd.eventCount++
	cblog.With("component", "ui").Debug("Received tree event", "app", fwd.appName, "event", fwd.eventCount)
	data, _ := json.Marshal(t)
	m.watchTreeDeliver(model.ResourceTreeStreamMsg{AppName: fwd.appName, AppNamespace: fwd.appNamespace, TreeJSON: data})
}

func stripDiffHeader(out string) string {
	lines := strings.Split(out, "\n")
	start := 0
	for i, ln := range lines {
		s := strings.TrimSpace(ln)
		if s == "" {
			continue
		}
		if strings.HasPrefix(s, "@@") || strings.HasPrefix(s, "+") || strings.HasPrefix(s, "-") || strings.Contains(s, "│") {
			start = i
			break
		}
	}
	return strings.Join(lines[start:], "\n")
}

// syncSelectedApplications syncs the currently selected applications
func (m *Model) syncSelectedApplications(prune, force, dryRun bool) tea.Cmd {
	if m.state.Server == nil {
		return func() tea.Msg {
			return model.ApiErrorMsg{Message: "No server configured"}
		}
	}

	selectedApps := make([]string, 0, len(m.state.Selections.SelectedApps))
	for appName := range m.state.Selections.SelectedApps {
		selectedApps = append(selectedApps, appName)
	}

	if len(selectedApps) == 0 {
		return func() tea.Msg {
			return model.ApiErrorMsg{Message: "No applications selected"}
		}
	}

	sync := multiAppSync{
		apps:   selectedApps,
		opts:   api.SyncOptions{Prune: prune, Force: force, DryRun: dryRun},
		epoch:  m.switchEpoch,
		server: m.state.Server,
	}
	return sync.run
}

type multiAppSync struct {
	apps   []string
	opts   api.SyncOptions
	epoch  int
	server *model.Server
}

func (s multiAppSync) run() tea.Msg {
	apiService := services.NewArgoApiService(s.server)

	for _, appName := range s.apps {
		if failed := s.syncApp(apiService, appName); failed != nil {
			return failed
		}
	}

	return model.MultiSyncCompletedMsg{AppCount: len(s.apps), Success: true, SwitchEpoch: s.epoch}
}

func (s multiAppSync) syncApp(apiService services.ArgoApiService, appName string) tea.Msg {
	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	// Multi-app sync doesn't track per-app namespaces; pass nil (uses Argo CD default)
	err := apiService.SyncApplication(ctx, s.server, appName, nil, s.opts)
	cancel()
	if err != nil {
		return appSyncCall{appName: appName, epoch: s.epoch}.failed("multi-sync", err)
	}
	return nil
}

// deleteApplication deletes a specific application
func (m *Model) deleteApplication(req model.AppDeleteRequestMsg) tea.Cmd {
	if m.state.Server == nil {
		return func() tea.Msg {
			return model.AppDeleteErrorMsg{
				AppName: req.AppName,
				Error:   "No server configured",
			}
		}
	}

	call := appDeleteCall{req: req, epoch: m.switchEpoch, server: m.state.Server}
	return call.run
}

type appDeleteCall struct {
	req    model.AppDeleteRequestMsg
	epoch  int
	server *model.Server
}

func (c appDeleteCall) run() tea.Msg {
	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	defer cancel()

	deleteService := appdelete.NewAppDeleteService(c.server)
	deleteReq := c.request()

	cblog.With("component", "app-delete").Info("Starting delete", "app", c.req.AppName, "cascade", c.req.Cascade)

	response, err := deleteService.DeleteApplication(ctx, c.server, deleteReq)
	if err != nil {
		cblog.With("component", "app-delete").Error("Delete failed", "app", c.req.AppName, "err", err)
		return model.AppDeleteErrorMsg{
			AppName: c.req.AppName,
			Error:   err.Error(),
		}
	}

	return c.result(response)
}

func (c appDeleteCall) request() appdelete.AppDeleteRequest {
	return appdelete.AppDeleteRequest{
		AppName:           c.req.AppName,
		AppNamespace:      c.req.AppNamespace,
		Cascade:           c.req.Cascade,
		PropagationPolicy: c.req.PropagationPolicy,
	}
}

func (c appDeleteCall) result(response *appdelete.AppDeleteResponse) tea.Msg {
	if !response.Success {
		errorMsg := "Unknown error"
		if response.Error != nil {
			errorMsg = response.Error.Message
		}
		cblog.With("component", "app-delete").Error("Delete returned failure", "app", c.req.AppName, "error", errorMsg)
		return model.AppDeleteErrorMsg{
			AppName: c.req.AppName,
			Error:   errorMsg,
		}
	}

	cblog.With("component", "app-delete").Info("Delete completed", "app", c.req.AppName)
	return model.AppDeleteSuccessMsg{AppName: c.req.AppName, SwitchEpoch: c.epoch}
}

// syncSingleApplication syncs a specific application
func (m *Model) syncSingleApplication(appName string, appNamespace *string, prune, force, dryRun bool) tea.Cmd {
	if m.state.Server == nil {
		return func() tea.Msg {
			return model.ApiErrorMsg{Message: "No server configured"}
		}
	}

	call := appSyncCall{
		appName:      appName,
		appNamespace: appNamespace,
		opts:         api.SyncOptions{Prune: prune, Force: force, DryRun: dryRun},
		epoch:        m.switchEpoch,
		server:       m.state.Server,
	}
	return call.run
}

type appSyncCall struct {
	appName      string
	appNamespace *string
	opts         api.SyncOptions
	epoch        int
	server       *model.Server
}

func (c appSyncCall) run() tea.Msg {
	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	defer cancel()

	apiService := services.NewArgoApiService(c.server)

	cblog.With("component", "api").Info("Starting sync", "app", c.appName)
	err := apiService.SyncApplication(ctx, c.server, c.appName, c.appNamespace, c.opts)
	if err != nil {
		cblog.With("component", "api").Error("Sync failed", "app", c.appName, "err", err)
		return c.failed("sync", err)
	}

	cblog.With("component", "api").Info("Sync completed", "app", c.appName)
	return model.SyncCompletedMsg{AppName: c.appName, AppNamespace: c.appNamespace, Success: true, SwitchEpoch: c.epoch}
}

func (c appSyncCall) failed(operation string, err error) tea.Msg {
	if argErr, ok := err.(*apperrors.ArgonautError); ok {
		return model.StructuredErrorMsg{
			Error:       argErr,
			Context:     map[string]interface{}{"operation": operation, "appName": c.appName},
			Retry:       argErr.Recoverable,
			SwitchEpoch: c.epoch,
		}
	}
	errorMsg := fmt.Sprintf("Failed to sync %s: %v", c.appName, err)
	return model.StructuredErrorMsg{
		Error: apperrors.New(apperrors.ErrorAPI, "SYNC_FAILED", errorMsg).
			WithSeverity(apperrors.SeverityHigh).
			AsRecoverable().
			WithUserAction("Check your connection to ArgoCD and try again"),
		Context:     map[string]interface{}{"operation": operation, "appName": c.appName},
		Retry:       true,
		SwitchEpoch: c.epoch,
	}
}

// refreshSingleApplication refreshes a specific application
func (m *Model) refreshSingleApplication(appName string, appNamespace *string, hard bool) tea.Cmd {
	if m.state.Server == nil {
		return func() tea.Msg {
			return model.ApiErrorMsg{Message: "No server configured"}
		}
	}

	call := appRefreshCall{appName: appName, appNamespace: appNamespace, hard: hard, epoch: m.switchEpoch, server: m.state.Server}
	return call.run
}

type appRefreshCall struct {
	appName      string
	appNamespace *string
	hard         bool
	epoch        int
	server       *model.Server
}

func (c appRefreshCall) run() tea.Msg {
	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	defer cancel()

	appService := api.NewApplicationService(c.server)

	opts := &api.RefreshOptions{
		Hard:         c.hard,
		AppNamespace: c.appNamespace,
	}

	refreshType := "refresh"
	if c.hard {
		refreshType = "hard refresh"
	}

	cblog.With("component", "api").Info("Starting "+refreshType, "app", c.appName)
	err := appService.RefreshApplication(ctx, c.appName, opts)
	if err != nil {
		cblog.With("component", "api").Error("Refresh failed", "app", c.appName, "err", err)
		return c.failed(err)
	}

	cblog.With("component", "api").Info("Refresh completed", "app", c.appName, "hard", c.hard)
	return model.RefreshCompletedMsg{AppName: c.appName, Success: true, Hard: c.hard}
}

func (c appRefreshCall) failed(err error) tea.Msg {
	if argErr, ok := err.(*apperrors.ArgonautError); ok {
		return model.StructuredErrorMsg{
			Error:       argErr,
			Context:     map[string]interface{}{"operation": "refresh", "appName": c.appName, "hard": c.hard},
			Retry:       argErr.Recoverable,
			SwitchEpoch: c.epoch,
		}
	}
	errorMsg := fmt.Sprintf("Failed to refresh %s: %v", c.appName, err)
	return model.StructuredErrorMsg{
		Error: apperrors.New(apperrors.ErrorAPI, "REFRESH_FAILED", errorMsg).
			WithSeverity(apperrors.SeverityMedium).
			AsRecoverable().
			WithUserAction("Check your connection to ArgoCD and try again"),
		Context:     map[string]interface{}{"operation": "refresh", "appName": c.appName, "hard": c.hard},
		Retry:       true,
		SwitchEpoch: c.epoch,
	}
}

// refreshMultipleApplications refreshes multiple selected applications
func (m *Model) refreshMultipleApplications(hard bool) tea.Cmd {
	if m.state.Server == nil {
		return func() tea.Msg {
			return model.ApiErrorMsg{Message: "No server configured"}
		}
	}

	selectedApps := make([]string, 0, len(m.state.Selections.SelectedApps))
	for appName, selected := range m.state.Selections.SelectedApps {
		if selected {
			selectedApps = append(selectedApps, appName)
		}
	}

	if len(selectedApps) == 0 {
		return func() tea.Msg {
			return model.ApiErrorMsg{Message: "No applications selected"}
		}
	}

	refresh := multiAppRefresh{apps: selectedApps, namespaces: multiAppRefreshNamespaces(m.state.Apps), hard: hard, server: m.state.Server}
	return refresh.run
}

func multiAppRefreshNamespaces(apps []model.App) map[string]*string {
	appNamespaces := make(map[string]*string)
	for _, app := range apps {
		appNamespaces[app.Name] = app.AppNamespace
	}
	return appNamespaces
}

type multiAppRefresh struct {
	apps       []string
	namespaces map[string]*string
	hard       bool
	server     *model.Server
}

func (r multiAppRefresh) run() tea.Msg {
	appService := api.NewApplicationService(r.server)

	for _, appName := range r.apps {
		r.refreshApp(appService, appName)
	}

	return model.MultiRefreshCompletedMsg{AppCount: len(r.apps), Success: true, Hard: r.hard}
}

func (r multiAppRefresh) refreshApp(appService *api.ApplicationService, appName string) {
	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	opts := &api.RefreshOptions{
		Hard:         r.hard,
		AppNamespace: r.namespaces[appName],
	}

	err := appService.RefreshApplication(ctx, appName, opts)
	cancel()
	if err != nil {
		cblog.With("component", "api").Error("Refresh failed for app", "app", appName, "err", err)
		// Continue with other apps
	}
}

// isAuthenticationError checks if an error is related to authentication
func isAuthenticationError(errMsg string) bool {
	authIndicators := []string{
		"401", "403", "unauthorized", "forbidden", "authentication", "auth",
		"login", "token", "invalid credentials", "access denied",
	}

	for _, indicator := range authIndicators {
		if strings.Contains(strings.ToLower(errMsg), indicator) {
			return true
		}
	}
	return false
}

// hasHTTPStatusCtx checks ArgonautError.Context for specific HTTP status codes
func hasHTTPStatusCtx(err *apperrors.ArgonautError, statuses ...int) bool {
	if err == nil || err.Context == nil {
		return false
	}
	v, ok := err.Context["statusCode"]
	if !ok {
		return false
	}
	status, ok := httpStatusValue(v)
	return ok && httpStatusListed(status, statuses)
}

func httpStatusValue(v interface{}) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	}
	return 0, false
}

func httpStatusListed(status int, statuses []int) bool {
	for _, s := range statuses {
		if status == s {
			return true
		}
	}
	return false
}

// startRollbackSession loads deployment history for rollback
func (m *Model) startRollbackSession(appName string, appNamespace *string) tea.Cmd {
	if m.state.Server == nil {
		epoch := m.switchEpoch
		return func() tea.Msg {
			return model.ApiErrorMsg{Message: "No server configured", SwitchEpoch: epoch}
		}
	}
	load := rollbackHistoryLoad{epoch: m.switchEpoch, server: m.state.Server, appName: appName, appNamespace: appNamespace}
	return load.run
}

type rollbackHistoryLoad struct {
	epoch        int
	server       *model.Server
	appName      string
	appNamespace *string
}

func (l rollbackHistoryLoad) run() tea.Msg {
	ctx, cancel := appcontext.WithMinAPITimeout(context.Background(), 30*time.Second)
	defer cancel()

	apiService := services.NewArgoApiService(l.server)

	app, err := apiService.GetApplication(ctx, l.server, l.appName, l.appNamespace)
	if err != nil {
		return l.loadFailed(err)
	}

	cblog.With("component", "rollback").Info("Loaded application history", "app", l.appName, "count", len(app.Status.History))

	rows := newestFirstRollbackRows(app.Status.History)
	currentRevision := rollbackCurrentRevision(app.Status.Sync)

	cblog.With("component", "rollback").Debug("Rollback session loaded", "app", l.appName, "rows", len(rows), "currentRevision", currentRevision)

	return model.RollbackHistoryLoadedMsg{
		AppName:         l.appName,
		AppNamespace:    l.appNamespace,
		Rows:            rows,
		CurrentRevision: currentRevision,
		AutoSyncEnabled: app.Spec.AutoSyncEnabled(),
		SwitchEpoch:     l.epoch,
	}
}

func (l rollbackHistoryLoad) loadFailed(err error) tea.Msg {
	errMsg := err.Error()
	cblog.With("component", "rollback").Error("Rollback session failed", "app", l.appName, "err", err)
	if isAuthenticationError(errMsg) {
		return model.AuthErrorMsg{Error: err, SwitchEpoch: l.epoch}
	}
	return model.ApiErrorMsg{Message: "Failed to load application: " + err.Error(), SwitchEpoch: l.epoch}
}

func newestFirstRollbackRows(history []api.DeploymentHistory) []model.RollbackRow {
	// Convert history to rollback rows, newest first so index 0 is the
	// current deployment (the "redeploy" row)
	rows := api.ConvertDeploymentHistoryToRollbackRows(history)
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	return rows
}

func rollbackCurrentRevision(sync api.SyncStatus) string {
	if sync.Revision != "" {
		return sync.Revision
	}
	if len(sync.Revisions) > 0 {
		return sync.Revisions[0]
	}
	return ""
}

// loadRevisionMetadata loads git metadata for a specific rollback row
func (m *Model) loadRevisionMetadata(appName string, rowIndex int, revision string, appNamespace *string) tea.Cmd {
	if m.state.Server == nil {
		return func() tea.Msg {
			return model.ApiErrorMsg{Message: "No server configured"}
		}
	}
	load := revisionMetadataLoad{epoch: m.switchEpoch, server: m.state.Server, appName: appName, rowIndex: rowIndex, revision: revision, appNamespace: appNamespace}
	return load.run
}

type revisionMetadataLoad struct {
	epoch        int
	server       *model.Server
	appName      string
	rowIndex     int
	revision     string
	appNamespace *string
}

func (l revisionMetadataLoad) run() tea.Msg {
	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	defer cancel()

	apiService := services.NewArgoApiService(l.server)

	metadata, err := apiService.GetRevisionMetadata(ctx, l.server, l.appName, l.revision, l.appNamespace)
	if err != nil {
		return model.RollbackMetadataErrorMsg{
			RowIndex:    l.rowIndex,
			Error:       err.Error(),
			AppName:     l.appName,
			Revision:    l.revision,
			SwitchEpoch: l.epoch,
		}
	}

	return model.RollbackMetadataLoadedMsg{
		RowIndex:    l.rowIndex,
		Metadata:    *metadata,
		AppName:     l.appName,
		Revision:    l.revision,
		SwitchEpoch: l.epoch,
	}
}

// executeRollback performs the actual rollback operation. When
// disableAutoSync is set, the automated sync policy is removed first so the
// rollback isn't immediately synced back to the current target revision.
func (m *Model) executeRollback(request model.RollbackRequest, disableAutoSync bool) tea.Cmd {
	if m.state.Server == nil {
		epoch := m.switchEpoch
		return func() tea.Msg {
			return model.ApiErrorMsg{Message: "No server configured", SwitchEpoch: epoch}
		}
	}
	rollback := rollbackExecution{
		epoch:           m.switchEpoch,
		server:          m.state.Server,
		request:         request,
		disableAutoSync: disableAutoSync,
		watchAfter:      m.state.Rollback != nil && m.state.Rollback.Watch,
	}
	return rollback.run
}

type rollbackExecution struct {
	epoch           int
	server          *model.Server
	request         model.RollbackRequest
	disableAutoSync bool
	watchAfter      bool
}

func (r rollbackExecution) run() tea.Msg {
	ctx, cancel := appcontext.WithMinAPITimeout(context.Background(), 60*time.Second)
	defer cancel()

	apiService := services.NewArgoApiService(r.server)

	if r.disableAutoSync {
		if err := apiService.DisableAutoSync(ctx, r.server, r.request.Name, r.request.AppNamespace); err != nil {
			return r.rollbackFailed("Failed to disable auto-sync: ", err)
		}
	}

	err := apiService.RollbackApplication(ctx, r.server, r.request)
	if err != nil {
		return r.rollbackFailed("Failed to rollback application: ", err)
	}

	return model.RollbackExecutedMsg{
		AppName:      r.request.Name,
		AppNamespace: r.request.AppNamespace,
		Success:      true,
		Watch:        r.watchAfter,
	}
}

func (r rollbackExecution) rollbackFailed(prefix string, err error) tea.Msg {
	if isAuthenticationError(err.Error()) {
		return model.AuthErrorMsg{Error: err, SwitchEpoch: r.epoch}
	}
	return model.ApiErrorMsg{Message: prefix + err.Error(), SwitchEpoch: r.epoch}
}

// startRollbackDiffSession shows diff between current and selected revision
// startRollbackDiffSession diffs the app's rendered manifests at the selected
// historical revision against those at the currently synced revision — a
// git-terms answer to "what would this rollback change".
func (m *Model) startRollbackDiffSession(appName string, appNamespace *string, revision string, currentRevision string) tea.Cmd {
	if m.state.Server == nil {
		epoch := m.switchEpoch
		return func() tea.Msg {
			return model.ApiErrorMsg{Message: "No server configured", SwitchEpoch: epoch}
		}
	}
	session := rollbackDiffSession{
		m:               m,
		epoch:           m.switchEpoch,
		server:          m.state.Server,
		appName:         appName,
		appNamespace:    appNamespace,
		revision:        revision,
		currentRevision: currentRevision,
	}
	return session.run
}

type rollbackDiffSession struct {
	m               *Model
	epoch           int
	server          *model.Server
	appName         string
	appNamespace    *string
	revision        string
	currentRevision string
}

func (s rollbackDiffSession) run() tea.Msg {
	ctx, cancel := appcontext.WithMinAPITimeout(context.Background(), 45*time.Second)
	defer cancel()

	apiService := services.NewArgoApiService(s.server)

	selectedManifests, err := apiService.GetApplicationManifests(ctx, s.server, s.appName, s.revision, s.appNamespace)
	if err != nil {
		return model.ApiErrorMsg{Message: "Failed to load manifests at " + shortRevision(s.revision) + ": " + err.Error(), SwitchEpoch: s.epoch}
	}
	currentManifests, err := apiService.GetApplicationManifests(ctx, s.server, s.appName, s.currentRevision, s.appNamespace)
	if err != nil {
		return model.ApiErrorMsg{Message: "Failed to load manifests at " + shortRevision(s.currentRevision) + ": " + err.Error(), SwitchEpoch: s.epoch}
	}

	files, err := writeRollbackDiffFiles(currentManifests, selectedManifests)
	if err != nil {
		return model.ApiErrorMsg{Message: "Diff failed: " + err.Error(), SwitchEpoch: s.epoch}
	}
	return s.showRollbackDiff(files)
}

type rollbackDiffFiles struct {
	left, right string
}

func writeRollbackDiffFiles(currentManifests, selectedManifests []string) (rollbackDiffFiles, error) {
	leftFile, err := writeTempYAML("current-", rollbackDiffDocs(currentManifests))
	if err != nil {
		return rollbackDiffFiles{}, err
	}
	rightFile, err := writeTempYAML("rollback-", rollbackDiffDocs(selectedManifests))
	if err != nil {
		_ = os.Remove(leftFile)
		return rollbackDiffFiles{}, err
	}
	return rollbackDiffFiles{left: leftFile, right: rightFile}, nil
}

func rollbackDiffDocs(manifests []string) []string {
	docs := make([]string, 0, len(manifests))
	for _, doc := range manifests {
		if s := cleanManifestToYAML(doc); s != "" {
			docs = append(docs, s)
		}
	}
	return docs
}

func (s rollbackDiffSession) showRollbackDiff(files rollbackDiffFiles) tea.Msg {
	out, err := sessionGitDiffCommand(files.left, files.right).CombinedOutput()
	if rollbackGitDiffFailed(err) {
		files.remove()
		return model.ApiErrorMsg{Message: "Diff failed: " + err.Error(), SwitchEpoch: s.epoch}
	}

	cleaned := stripDiffHeader(string(out))
	if strings.TrimSpace(cleaned) == "" {
		files.remove()
		return rollbackDiffNoChangesMsg{switchEpoch: s.epoch, revision: shortRevision(s.revision)}
	}

	// The interactive viewer reads the files itself — leave them for it
	if viewer := s.m.config.GetDiffViewer(); viewer != "" {
		return s.m.openInteractiveDiffViewer(files.left, files.right, viewer)
	}

	title := fmt.Sprintf("%s - %s vs %s", s.appName, shortRevision(s.currentRevision), shortRevision(s.revision))
	formatted := s.m.formatSessionDiff(cleaned, s.appName)
	files.remove()
	return s.m.openDiffPager(title, formatted)()
}

func (f rollbackDiffFiles) remove() {
	_ = os.Remove(f.left)
	_ = os.Remove(f.right)
}

func rollbackGitDiffFailed(err error) bool {
	if err == nil {
		return false
	}
	// git exits 1 when the files differ; anything else — including
	// a start failure with no process state — is a real error
	var exitErr *exec.ExitError
	return !stdErrors.As(err, &exitErr) || exitErr.ExitCode() != 1
}

func sessionGitDiffCommand(leftFile, rightFile string) *exec.Cmd {
	return exec.Command("git", "--no-pager", "diff", "--no-index", "--no-color", "--", leftFile, rightFile)
}

func (m *Model) formatSessionDiff(cleaned, title string) string {
	formatted := cleaned
	if formattedOut, ferr := m.runDiffFormatterWithTitle(cleaned, title); ferr == nil && strings.TrimSpace(formattedOut) != "" {
		formatted = formattedOut
	}
	return formatted
}

// shortRevision truncates a git revision for display without panicking on
// tags or short SHAs.
func shortRevision(revision string) string {
	if len(revision) > 8 {
		return revision[:8]
	}
	return revision
}

// deleteSelectedApplications deletes the currently selected applications
func (m *Model) deleteSelectedApplications(cascade bool, propagationPolicy string) tea.Cmd {
	if m.state.Server == nil {
		return func() tea.Msg {
			return model.ApiErrorMsg{Message: "No server configured"}
		}
	}

	selectedApps := make([]string, 0, len(m.state.Selections.SelectedApps))
	for appName := range m.state.Selections.SelectedApps {
		selectedApps = append(selectedApps, appName)
	}

	if len(selectedApps) == 0 {
		return func() tea.Msg {
			return model.ApiErrorMsg{Message: "No applications selected"}
		}
	}

	multi := multiAppDelete{
		m:       m,
		server:  m.state.Server,
		names:   selectedApps,
		options: DeleteOptions{Cascade: cascade, PropagationPolicy: propagationPolicy},
	}
	return multi.run
}

type multiAppDelete struct {
	m       *Model
	server  *model.Server
	names   []string
	options DeleteOptions
}

func (d multiAppDelete) run() tea.Msg {
	cblog.With("component", "app-delete").Info("Starting sequential multi-delete", "count", len(d.names), "cascade", d.options.Cascade, "policy", d.options.PropagationPolicy)

	deleteService := appdelete.NewAppDeleteService(d.server)

	// Delete applications sequentially to avoid race conditions and dependency issues
	var failedApps []string
	successCount := 0

	for _, appName := range d.names {
		failure, failed := d.deleteApp(deleteService, appName, successCount+len(failedApps)+1)
		if failed {
			failedApps = append(failedApps, failure)
		} else {
			successCount++
		}
	}

	return d.result(failedApps, successCount)
}

func (d multiAppDelete) deleteApp(deleteService appdelete.AppDeleteService, appName string, position int) (string, bool) {
	cblog.With("component", "app-delete").Debug("Deleting app", "app", appName, "progress", fmt.Sprintf("%d/%d", position, len(d.names)))

	appNamespace := d.appNamespace(appName)

	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	err := d.m.deleteApplicationHelper(ctx, d.server, deleteService, AppDeleteParams{
		AppName:   appName,
		Namespace: appNamespace,
		Options:   d.options,
	})
	cancel()
	if err != nil {
		cblog.With("component", "app-delete").Error("Failed to delete app", "app", appName, "err", err)
		return fmt.Sprintf("%s (%v)", appName, err), true
	}
	cblog.With("component", "app-delete").Info("Successfully deleted app", "app", appName)
	return "", false
}

func (d multiAppDelete) appNamespace(appName string) *string {
	for _, app := range d.m.state.Apps {
		if app.Name == appName {
			return app.AppNamespace
		}
	}
	return nil
}

func (d multiAppDelete) result(failedApps []string, successCount int) tea.Msg {
	if len(failedApps) > 0 {
		cblog.With("component", "app-delete").Error("Multi-delete partially failed",
			"failed", len(failedApps), "succeeded", successCount, "total", len(d.names))
		errorMsg := fmt.Sprintf("Failed to delete %d/%d apps: %s",
			len(failedApps), len(d.names), strings.Join(failedApps, ", "))
		return model.AppDeleteErrorMsg{
			AppName: "multiple",
			Error:   errorMsg,
		}
	}

	cblog.With("component", "app-delete").Info("Sequential multi-delete completed successfully", "count", successCount)
	return model.MultiDeleteCompletedMsg{AppCount: successCount, Success: true}
}

// deleteApplicationHelper performs the actual deletion of a single app
func (m *Model) deleteApplicationHelper(ctx context.Context, server *model.Server, deleteService appdelete.AppDeleteService, params AppDeleteParams) error {
	deleteReq := appdelete.AppDeleteRequest{
		AppName:           params.AppName,
		AppNamespace:      params.Namespace,
		Cascade:           params.Options.Cascade,
		PropagationPolicy: params.Options.PropagationPolicy,
	}

	response, err := deleteService.DeleteApplication(ctx, server, deleteReq)
	if err != nil {
		return err
	}

	if !response.Success {
		errorMsg := "Unknown error"
		if response.Error != nil {
			errorMsg = response.Error.Message
		}
		return fmt.Errorf("delete failed: %s", errorMsg)
	}

	return nil
}

// deleteSingleApplication deletes a specific application
func (m *Model) deleteSingleApplication(params AppDeleteParams) tea.Cmd {
	if m.state.Server == nil {
		return func() tea.Msg {
			return model.AppDeleteErrorMsg{
				AppName: params.AppName,
				Error:   "No server configured",
			}
		}
	}

	epoch := m.switchEpoch   // capture at call time
	server := m.state.Server // capture at call time
	return func() tea.Msg {
		ctx, cancel := appcontext.WithAPITimeout(context.Background())
		defer cancel()

		deleteService := appdelete.NewAppDeleteService(server)

		if err := m.deleteApplicationHelper(ctx, server, deleteService, params); err != nil {
			return model.AppDeleteErrorMsg{
				AppName: params.AppName,
				Error:   fmt.Sprintf("Failed to delete application: %v", err),
			}
		}

		return model.AppDeleteSuccessMsg{AppName: params.AppName, SwitchEpoch: epoch}
	}
}

// deleteSelectedResources deletes the specified resources from the cluster
func (m *Model) deleteSelectedResources(targets []model.ResourceDeleteTarget, opts DeleteOptions) tea.Cmd {
	if m.state.Server == nil {
		return func() tea.Msg {
			return model.ResourceDeleteErrorMsg{Error: "No server configured"}
		}
	}

	if len(targets) == 0 {
		return func() tea.Msg {
			return model.ResourceDeleteErrorMsg{Error: "No resources selected"}
		}
	}

	// Map cascade/propagationPolicy to orphan parameter
	// orphan=true when cascade=false OR propagationPolicy="orphan"
	orphan := !opts.Cascade || opts.PropagationPolicy == "orphan"

	call := resourceDeleteCall{
		targets:  targets,
		opts:     opts,
		orphan:   orphan,
		appNames: resourceDeleteAppsToRefresh(targets),
		server:   m.state.Server,
	}
	return call.run
}

type resourceDeleteCall struct {
	targets  []model.ResourceDeleteTarget
	opts     DeleteOptions
	orphan   bool
	appNames []string
	server   *model.Server
}

func resourceDeleteAppsToRefresh(targets []model.ResourceDeleteTarget) []string {
	appNameSet := make(map[string]bool)
	for _, target := range targets {
		appNameSet[target.AppName] = true
	}
	appNames := make([]string, 0, len(appNameSet))
	for name := range appNameSet {
		appNames = append(appNames, name)
	}
	return appNames
}

func (c resourceDeleteCall) run() tea.Msg {
	cblog.With("component", "resource-delete").Info("Starting resource deletion",
		"count", len(c.targets), "cascade", c.opts.Cascade, "policy", c.opts.PropagationPolicy, "orphan", c.orphan, "force", c.opts.Force)

	appService := api.NewApplicationService(c.server)

	var failedResources []string
	successCount := 0

	for _, target := range c.targets {
		failure, failed := c.deleteResource(appService, target, successCount+len(failedResources)+1)
		if failed {
			failedResources = append(failedResources, failure)
		} else {
			successCount++
		}
	}

	return c.result(failedResources, successCount)
}

func (c resourceDeleteCall) deleteResource(appService *api.ApplicationService, target model.ResourceDeleteTarget, position int) (string, bool) {
	cblog.With("component", "resource-delete").Debug("Deleting resource",
		"kind", target.Kind, "name", target.Name, "namespace", target.Namespace,
		"version", target.Version, "group", target.Group,
		"progress", fmt.Sprintf("%d/%d", position, len(c.targets)))

	req := c.request(target)

	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	err := appService.DeleteResource(ctx, req)
	cancel()
	if err != nil {
		cblog.With("component", "resource-delete").Error("Failed to delete resource",
			"kind", target.Kind, "name", target.Name, "err", err)
		return fmt.Sprintf("%s/%s: %v", target.Kind, target.Name, err), true
	}
	cblog.With("component", "resource-delete").Info("Successfully deleted resource",
		"kind", target.Kind, "name", target.Name)
	return "", false
}

func (c resourceDeleteCall) request(target model.ResourceDeleteTarget) api.DeleteResourceRequest {
	return api.DeleteResourceRequest{
		AppName:      target.AppName,
		ResourceName: target.Name,
		Kind:         target.Kind,
		Namespace:    target.Namespace,
		Version:      target.Version,
		Group:        target.Group,
		Orphan:       c.orphan,
		Force:        c.opts.Force,
	}
}

func (c resourceDeleteCall) result(failedResources []string, successCount int) tea.Msg {
	if len(failedResources) > 0 {
		cblog.With("component", "resource-delete").Error("Resource deletion partially failed",
			"failed", len(failedResources), "succeeded", successCount, "total", len(c.targets))
		errorMsg := fmt.Sprintf("Failed to delete %d/%d resources: %s",
			len(failedResources), len(c.targets), strings.Join(failedResources, "; "))
		return model.ResourceDeleteErrorMsg{Error: errorMsg}
	}

	cblog.With("component", "resource-delete").Info("Resource deletion completed successfully", "count", successCount)
	return model.ResourceDeleteSuccessMsg{Count: successCount, AppNames: c.appNames}
}

// extractUserFriendlyError extracts a user-friendly error message from an error chain.
// It looks for ArgonautError in the chain and returns its Message field,
// which typically contains the ArgoCD error message parsed from the API response.
func extractUserFriendlyError(err error) string {
	if err == nil {
		return ""
	}

	var argoErr *apperrors.ArgonautError
	if stdErrors.As(err, &argoErr) {
		// The Message field contains the parsed ArgoCD error (or our default message)
		return argoErr.Message
	}

	errStr := err.Error()
	prefixes := []string{
		"failed to sync application ",
	}
	for _, prefix := range prefixes {
		if detail, ok := friendlyErrorAfterPrefix(errStr, prefix); ok {
			return detail
		}
	}

	return errStr
}

func friendlyErrorAfterPrefix(errStr, prefix string) (string, bool) {
	idx := strings.Index(errStr, prefix)
	if idx == -1 {
		return "", false
	}
	afterPrefix := errStr[idx+len(prefix):]
	colonIdx := strings.Index(afterPrefix, ": ")
	if colonIdx == -1 {
		return "", false
	}
	return strings.TrimSpace(afterPrefix[colonIdx+2:]), true
}

// syncSelectedResources syncs the specified resources via ArgoCD
// terminateOperation cancels the application's in-flight operation.
func (m *Model) terminateOperation(appName string, appNamespace *string) tea.Cmd {
	if m.state.Server == nil {
		return func() tea.Msg {
			return model.TerminateCompletedMsg{AppName: appName, Error: "No server configured", SwitchEpoch: m.switchEpoch}
		}
	}

	epoch := m.switchEpoch   // capture at call time
	server := m.state.Server // capture at call time
	return func() tea.Msg {
		cblog.With("component", "terminate").Info("Terminating operation", "app", appName)

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		if err := api.NewApplicationService(server).TerminateOperation(ctx, appName, appNamespace); err != nil {
			cblog.With("component", "terminate").Error("Terminate failed", "app", appName, "err", err)
			return model.TerminateCompletedMsg{AppName: appName, Error: err.Error(), SwitchEpoch: epoch}
		}
		return model.TerminateCompletedMsg{AppName: appName, SwitchEpoch: epoch}
	}
}

func (m *Model) syncSelectedResources(targets []model.ResourceSyncTarget, prune, force bool) tea.Cmd {
	if m.state.Server == nil {
		return func() tea.Msg {
			return model.ResourceSyncErrorMsg{Error: "No server configured"}
		}
	}

	if len(targets) == 0 {
		return func() tea.Msg {
			return model.ResourceSyncErrorMsg{Error: "No resources selected"}
		}
	}

	appResources := resourceSyncTargetsByApp(targets)

	// Collect unique app names for refresh after sync
	appNames := make([]string, 0, len(appResources))
	for name := range appResources {
		appNames = append(appNames, name)
	}

	call := resourceSyncCall{m: m, targetCount: len(targets), appResources: appResources, appNames: appNames,
		prune: prune, force: force, epoch: m.switchEpoch, server: m.state.Server}
	return call.run
}

func resourceSyncTargetsByApp(targets []model.ResourceSyncTarget) map[string][]api.SyncResourceTarget {
	// Group targets by app name (ArgoCD API requires separate calls per app)
	appResources := make(map[string][]api.SyncResourceTarget)
	for _, target := range targets {
		appResources[target.AppName] = append(appResources[target.AppName], api.SyncResourceTarget{
			Group:     target.Group,
			Kind:      target.Kind,
			Name:      target.Name,
			Namespace: target.Namespace,
		})
	}
	return appResources
}

type resourceSyncCall struct {
	m            *Model
	targetCount  int
	appResources map[string][]api.SyncResourceTarget
	appNames     []string
	prune        bool
	force        bool
	epoch        int
	server       *model.Server
}

func (c resourceSyncCall) run() tea.Msg {
	cblog.With("component", "resource-sync").Info("Starting resource sync",
		"count", c.targetCount, "apps", len(c.appResources), "prune", c.prune, "force", c.force)

	appService := api.NewApplicationService(c.server)

	var failedApps []string
	successCount := 0

	for appName, resources := range c.appResources {
		if errMsg, failed := c.syncApp(appService, appName, resources); failed {
			failedApps = append(failedApps, errMsg)
		} else {
			successCount += len(resources)
		}
	}

	return c.result(failedApps, successCount)
}

func (c resourceSyncCall) syncApp(appService *api.ApplicationService, appName string, resources []api.SyncResourceTarget) (string, bool) {
	cblog.With("component", "resource-sync").Debug("Syncing resources for app",
		"app", appName, "resourceCount", len(resources))

	opts := &api.SyncOptions{
		Prune:        c.prune,
		Force:        c.force,
		Resources:    resources,
		AppNamespace: c.appNamespace(appName),
	}

	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	err := appService.SyncApplication(ctx, appName, opts)
	cancel()
	if err != nil {
		errMsg := extractUserFriendlyError(err)
		cblog.With("component", "resource-sync").Error("Failed to sync resources for app",
			"app", appName, "err", err, "userMsg", errMsg)
		return errMsg, true
	}
	cblog.With("component", "resource-sync").Info("Successfully synced resources for app",
		"app", appName, "resourceCount", len(resources))
	return "", false
}

func (c resourceSyncCall) appNamespace(appName string) string {
	// Look up app namespace from state (required for namespaced ArgoCD installations)
	var appNamespace string
	for _, app := range c.m.state.Apps {
		if app.Name == appName && app.AppNamespace != nil {
			appNamespace = *app.AppNamespace
			break
		}
	}
	return appNamespace
}

func (c resourceSyncCall) result(failedApps []string, successCount int) tea.Msg {
	if len(failedApps) > 0 {
		cblog.With("component", "resource-sync").Error("Resource sync partially failed",
			"failed", len(failedApps), "apps", len(c.appResources))
		errorMsg := fmt.Sprintf("Failed to sync resources: %s", strings.Join(failedApps, "; "))
		return model.ResourceSyncErrorMsg{Error: errorMsg}
	}

	cblog.With("component", "resource-sync").Info("Resource sync completed successfully", "count", successCount)
	return model.ResourceSyncSuccessMsg{Count: successCount, AppNames: c.appNames, SwitchEpoch: c.epoch}
}

// loadResourceActions lists the custom actions available for a resource via ArgoCD
// loadEvents fetches events for the events pane, application- or
// resource-scoped depending on the target.
func (m *Model) loadEvents(target model.EventsTarget, loadSeq int) tea.Cmd {
	epoch := m.switchEpoch
	server := m.state.Server
	if server == nil {
		return func() tea.Msg {
			return model.EventsErrorMsg{Target: target, Error: "No server configured", SwitchEpoch: epoch, LoadSeq: loadSeq}
		}
	}

	load := eventsLoad{target: target, loadSeq: loadSeq, epoch: epoch, server: server}
	return load.run
}

type eventsLoad struct {
	target  model.EventsTarget
	loadSeq int
	epoch   int
	server  *model.Server
}

func (l eventsLoad) run() tea.Msg {
	appService := api.NewApplicationService(l.server)

	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	defer cancel()

	events, err := appService.ListEvents(ctx, l.params())
	if err != nil {
		return l.failed(err)
	}
	return model.EventsLoadedMsg{Target: l.target, Items: events, SwitchEpoch: l.epoch, LoadSeq: l.loadSeq}
}

func (l eventsLoad) params() api.ListEventsParams {
	return api.ListEventsParams{
		AppName:           l.target.AppName,
		AppNamespace:      l.target.AppNamespace,
		ResourceUID:       l.target.Resource.UID,
		ResourceName:      l.target.Resource.Name,
		ResourceNamespace: l.target.Resource.Namespace,
	}
}

func (l eventsLoad) failed(err error) tea.Msg {
	errMsg := extractUserFriendlyError(err)
	cblog.With("component", "events").Error("Failed to list events",
		"app", l.target.AppName, "kind", l.target.Resource.Kind, "name", l.target.Resource.Name, "err", err)
	return model.EventsErrorMsg{Target: l.target, Error: errMsg, SwitchEpoch: l.epoch, LoadSeq: l.loadSeq}
}

// loadSyncStatus fetches the full application (unprojected, so the complete
// syncResult is present) and converts its operation state for the pane.
func (m *Model) loadSyncStatus(target model.SyncStatusTarget, loadSeq int) tea.Cmd {
	epoch := m.switchEpoch
	server := m.state.Server
	if server == nil {
		return func() tea.Msg {
			return model.SyncStatusErrorMsg{Target: target, Error: "No server configured", SwitchEpoch: epoch, LoadSeq: loadSeq}
		}
	}

	return func() tea.Msg {
		appService := api.NewApplicationService(server)

		ctx, cancel := appcontext.WithAPITimeout(context.Background())
		defer cancel()

		var appNamespace *string
		if target.AppNamespace != "" {
			appNamespace = &target.AppNamespace
		}
		argoApp, err := appService.GetApplication(ctx, target.AppName, appNamespace)
		if err != nil {
			errMsg := extractUserFriendlyError(err)
			cblog.With("component", "sync-status").Error("Failed to get application",
				"app", target.AppName, "err", err)
			return model.SyncStatusErrorMsg{Target: target, Error: errMsg, SwitchEpoch: epoch, LoadSeq: loadSeq}
		}
		return model.SyncStatusLoadedMsg{Target: target, Details: api.ConvertOperationState(*argoApp), SwitchEpoch: epoch, LoadSeq: loadSeq}
	}
}

func (m *Model) loadResourceActions(target model.ResourceActionTarget) tea.Cmd {
	epoch := m.switchEpoch
	server := m.state.Server
	if server == nil {
		return func() tea.Msg {
			return model.ResourceActionsErrorMsg{Target: target, Error: "No server configured", SwitchEpoch: epoch}
		}
	}

	load := resourceActionsLoad{target: target, epoch: epoch, server: server}
	return load.run
}

type resourceActionsLoad struct {
	target model.ResourceActionTarget
	epoch  int
	server *model.Server
}

func (l resourceActionsLoad) run() tea.Msg {
	appService := api.NewApplicationService(l.server)

	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	defer cancel()

	actions, err := appService.ListResourceActions(ctx, l.params())
	if err != nil {
		return l.failed(err)
	}

	cblog.With("component", "resource-action").Debug("Loaded actions",
		"app", l.target.AppName, "kind", l.target.Kind, "name", l.target.Name, "count", len(actions))
	return model.ResourceActionsLoadedMsg{
		Target:      l.target,
		Actions:     actions,
		SwitchEpoch: l.epoch,
	}
}

func (l resourceActionsLoad) params() api.ListResourceActionsParams {
	return api.ListResourceActionsParams{
		AppName:      l.target.AppName,
		AppNamespace: l.target.AppNamespace,
		ResourceName: l.target.Name,
		Namespace:    l.target.Namespace,
		Kind:         l.target.Kind,
		Group:        l.target.Group,
		Version:      l.target.Version,
	}
}

func (l resourceActionsLoad) failed(err error) tea.Msg {
	errMsg := extractUserFriendlyError(err)
	cblog.With("component", "resource-action").Error("Failed to list actions",
		"app", l.target.AppName, "kind", l.target.Kind, "name", l.target.Name, "err", err)
	return model.ResourceActionsErrorMsg{Target: l.target, Error: errMsg, SwitchEpoch: l.epoch}
}

// executeResourceAction runs a custom action on the target resource via ArgoCD
func (m *Model) executeResourceAction(target model.ResourceActionTarget, action string) tea.Cmd {
	epoch := m.switchEpoch
	server := m.state.Server
	if server == nil {
		return func() tea.Msg {
			return model.ResourceActionExecuteErrorMsg{Target: target, Error: "No server configured", SwitchEpoch: epoch}
		}
	}

	run := resourceActionRun{target: target, action: action, epoch: epoch, server: server}
	return run.run
}

type resourceActionRun struct {
	target model.ResourceActionTarget
	action string
	epoch  int
	server *model.Server
}

func (r resourceActionRun) run() tea.Msg {
	appService := api.NewApplicationService(r.server)

	ctx, cancel := appcontext.WithMinAPITimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := appService.RunResourceAction(ctx, r.request()); err != nil {
		return r.failed(err)
	}
	return r.executed()
}

func (r resourceActionRun) request() api.ResourceActionRequest {
	return api.ResourceActionRequest{
		AppName:      r.target.AppName,
		AppNamespace: r.target.AppNamespace,
		ResourceName: r.target.Name,
		Namespace:    r.target.Namespace,
		Kind:         r.target.Kind,
		Group:        r.target.Group,
		Version:      r.target.Version,
		Action:       r.action,
	}
}

func (r resourceActionRun) failed(err error) tea.Msg {
	errMsg := extractUserFriendlyError(err)
	cblog.With("component", "resource-action").Error("Failed to run action",
		"app", r.target.AppName, "kind", r.target.Kind, "name", r.target.Name, "action", r.action, "err", err)
	return model.ResourceActionExecuteErrorMsg{Target: r.target, Error: errMsg, SwitchEpoch: r.epoch}
}

func (r resourceActionRun) executed() tea.Msg {
	cblog.With("component", "resource-action").Info("Action executed",
		"app", r.target.AppName, "kind", r.target.Kind, "name", r.target.Name, "action", r.action)
	return model.ResourceActionExecutedMsg{
		Target:      r.target,
		Action:      r.action,
		AppName:     r.target.AppName,
		SwitchEpoch: r.epoch,
	}
}
