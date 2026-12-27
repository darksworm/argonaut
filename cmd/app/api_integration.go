package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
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

func (m *Model) startLoadingApplications() tea.Cmd {
	cblog.With("component", "api_integration").Info("startLoadingApplications called")
	if m.state.Server == nil {
		epoch := m.switchEpoch
		return func() tea.Msg {
			return model.AuthErrorMsg{Error: fmt.Errorf("no server configured"), SwitchEpoch: epoch}
		}
	}

	epoch := m.switchEpoch
	server := m.state.Server
	return func() tea.Msg {
		cblog.With("component", "api_integration").Info("startLoadingApplications: executing load")
		return loadApplicationsMsg(server, epoch)
	}
}

func loadApplicationsMsg(server *model.Server, epoch int) tea.Msg {
	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	defer cancel()

	apiService := services.NewArgoApiService(server)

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

func appsLoadErrorMsg(err error, epoch int) tea.Msg {
	var argErr *apperrors.ArgonautError
	if stdErrors.As(err, &argErr) {
		if argErr.IsCategory(apperrors.ErrorAuth) || argErr.Code == "UNAUTHORIZED" || argErr.Code == "AUTHENTICATION_FAILED" || hasHTTPStatusCtx(argErr, 401, 403) {
			return model.AuthErrorMsg{Error: argErr, SwitchEpoch: epoch}
		}
		return model.StructuredErrorMsg{Error: argErr, SwitchEpoch: epoch}
	}
	if isAuthenticationError(err.Error()) {
		return model.AuthErrorMsg{Error: err, SwitchEpoch: epoch}
	}
	return model.ApiErrorMsg{Message: err.Error(), SwitchEpoch: epoch}
}

type watchStartedMsg struct {
	eventChan        <-chan services.ArgoApiEvent
	cleanup          func()
	generation       int
	scopeProjects    []string
	startSequenceNum int
}

var watchScopeDebounce = func() time.Duration {
	if v := os.Getenv("ARGONAUT_WATCH_SCOPE_DEBOUNCE"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= 0 {
			return d
		}
	}
	return 500 * time.Millisecond
}()

var watchBatchDrain = func() time.Duration {
	if v := os.Getenv("ARGONAUT_WATCH_BATCH_DRAIN"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= 0 {
			return d
		}
	}
	return 500 * time.Millisecond
}()

type watchScopeDebounceMsg struct {
	version int
}

type watchEndedMsg struct {
	startSequenceNum int
	switchEpoch      int
}

type watchReconnectMsg struct {
	startSequenceNum int
	switchEpoch      int
}

var watchReconnectDelay = func() time.Duration {
	if v := os.Getenv("ARGONAUT_WATCH_RECONNECT_DELAY"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= 0 {
			return d
		}
	}
	return time.Second
}()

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

type appWatchRequest struct {
	startSeq        int
	resourceVersion string
	projects        []string
	generation      int
	epoch           int
	server          *model.Server
}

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

	cblog.With("component", "watch").Info("Watch started successfully, returning watchStartedMsg")
	return watchStartedMsg{
		eventChan:        eventChan,
		cleanup:          cleanup,
		generation:       r.generation,
		scopeProjects:    r.projects,
		startSequenceNum: r.startSeq,
	}
}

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

func (m *Model) fetchAPIVersion() tea.Cmd {
	epoch := m.switchEpoch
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

type eventResult struct {
	update    *model.AppUpdatedMsg
	delete    *model.AppDeletedMsg
	immediate tea.Msg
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

func appUpdatedResult(ev services.ArgoApiEvent) eventResult {
	return eventResult{update: &model.AppUpdatedMsg{App: *ev.App, ResourcesJSON: encodeResourcesJSON(ev.Resources)}}
}

func encodeResourcesJSON(resources []api.ResourceStatus) []byte {
	if len(resources) == 0 {
		return nil
	}
	data, _ := json.Marshal(resources)
	return data
}

func decodeResourcesJSON(data []byte) ([]api.ResourceStatus, bool) {
	var resources []api.ResourceStatus
	err := json.Unmarshal(data, &resources)
	return resources, err == nil
}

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

type appWatchConsumer struct {
	ch          chan services.ArgoApiEvent
	gen         int
	done        chan struct{}
	epoch       int
	seq         int
	streamEnded *atomic.Bool
}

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

func (w appWatchConsumer) first() (ev services.ArgoApiEvent, ok bool, endMsg tea.Msg) {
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

func (w appWatchConsumer) firstAfterDone() (services.ArgoApiEvent, bool, tea.Msg) {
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
		return services.ArgoApiEvent{}, false, nil
	}
}

func (w appWatchConsumer) drain(batch *appWatchBatch) {
	timer := time.NewTimer(watchBatchDrain)
	defer timer.Stop()

	more := true
	for more {
		more = w.drainOne(batch, timer.C)
	}
}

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

type appWatchBatch struct {
	updates    []model.AppUpdatedMsg
	deletes    []model.AppDeletedMsg
	operations []model.AppBatchOperation
	immediate  tea.Msg
}

func (b *appWatchBatch) addOrEnd(result eventResult) bool {
	if result.immediate != nil {
		b.immediate = result.immediate
		return false
	}
	b.add(result)
	return true
}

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

func (m *Model) maybeRestartWatchForScope() tea.Cmd {
	newProjects := sortedScopeProjects(m.state.Selections.ScopeProjects)
	if stringSlicesEqual(newProjects, m.watchScopeProjects) {
		return nil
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

func (m *Model) restartWatchWithScope() tea.Cmd {
	newProjects := sortedScopeProjects(m.state.Selections.ScopeProjects)
	targetGeneration := m.watchGeneration + 1
	cblog.With("component", "watch").Info("restartWatchWithScope: restarting watch",
		"projects", newProjects,
		"target_generation", targetGeneration)

	return m.startWatchingApplicationsWithConfig(newProjects, targetGeneration)
}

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
		if d.Hook {
			continue
		}

		normalizedYAML, predictedYAML := resourceDiffYAML(d)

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
	cleaned, err := neat.CleanYAMLToJSON(jsonOrYaml)
	if err != nil {
		return jsonOrYaml
	}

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

func (m *Model) startLoadingResourceTree(app model.App) tea.Cmd {
	if m.state.Server == nil {
		return func() tea.Msg {
			return model.ApiErrorMsg{Message: "No server configured"}
		}
	}
	load := resourceTreeLoad{app: app, epoch: m.switchEpoch, server: m.state.Server}
	return load.run
}

type resourceTreeLoad struct {
	app    model.App
	epoch  int
	server *model.Server
}

func (l resourceTreeLoad) run() tea.Msg {
	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	defer cancel()

	argo := services.NewArgoApiService(l.server)
	appNamespace := resourceTreeAppNamespace(l.app)
	tree, err := argo.GetResourceTree(ctx, l.server, l.app.Name, appNamespace)
	if err != nil {
		return l.failed(err)
	}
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

func (l resourceTreeLoad) failed(err error) tea.Msg {
	if tokenRejected(err) {
		return model.AuthErrorMsg{Error: err, SwitchEpoch: l.epoch}
	}
	return model.ApiErrorMsg{Message: err.Error(), SwitchEpoch: l.epoch}
}

func (l resourceTreeLoad) resourcesJSON(ctx context.Context, argo services.ArgoApiService) []byte {
	argoApp, appErr := argo.GetApplication(ctx, l.server, l.app.Name, l.app.AppNamespace)
	if appErr != nil || argoApp == nil {
		return nil
	}
	return encodeResourcesJSON(argoApp.Status.Resources)
}

func resourceTreeAppNamespace(app model.App) string {
	if app.AppNamespace != nil {
		return *app.AppNamespace
	}
	return ""
}

type treeWatchStartedMsg struct{ cleanup func() }

func (m *Model) startWatchingResourceTree(app model.App) tea.Cmd {
	if m.state.Server == nil {
		return nil
	}
	server := m.state.Server
	done := m.treeStreamDone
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

type treeEventForward struct {
	appName      string
	appNamespace string
	ch           <-chan *api.ResourceTree
	done         chan struct{}
	eventCount   int
}

func (m *Model) forwardTreeEvents(fwd *treeEventForward) {
	more := true
	for more {
		more = m.forwardTreeEvent(fwd)
	}
}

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

func (m *Model) syncSelectedApplications(prune, force, dryRun bool) tea.Cmd {
	if m.state.Server == nil {
		return func() tea.Msg {
			return model.ApiErrorMsg{Message: "No server configured"}
		}
	}

	selectedApps := make([]string, 0, len(m.state.Selections.SelectedApps))
	for checkKey := range m.state.Selections.SelectedApps {
		selectedApps = append(selectedApps, checkKey)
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

	started := model.NewStringSet()
	var busy []model.AppActionTarget
	for _, checkKey := range s.apps {
		app := model.CheckedAppTarget(checkKey)
		err := s.syncApp(apiService, app)
		switch {
		case err == nil:
			started = model.AddToStringSet(started, checkKey)
		case api.IsAnotherOperationInProgress(err):
			busy = append(busy, app)
		default:
			return appSyncCall{appName: app.AppName, epoch: s.epoch}.failed("multi-sync", err)
		}
	}

	return model.MultiSyncCompletedMsg{AppCount: len(s.apps), StartedCheckKeys: started, BusyApps: busy, Success: len(busy) == 0, SwitchEpoch: s.epoch}
}

func (s multiAppSync) syncApp(apiService services.ArgoApiService, app model.AppActionTarget) error {
	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	defer cancel()

	return apiService.SyncApplication(ctx, s.server, app.AppName, app.AppNamespace, s.opts)
}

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
	return model.AppDeleteSuccessMsg{AppName: c.req.AppName, AppNamespace: c.req.AppNamespace, SwitchEpoch: c.epoch}
}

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
		if api.IsAnotherOperationInProgress(err) {
			return c.refusedAsBusy()
		}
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
	return model.RefreshCompletedMsg{AppName: c.appName, AppNamespace: c.appNamespace, Success: true, Hard: c.hard}
}

func (c appRefreshCall) failed(err error) tea.Msg {
	if tokenRejected(err) {
		return model.AuthErrorMsg{Error: err, SwitchEpoch: c.epoch}
	}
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

func (m *Model) refreshMultipleApplications(hard bool) tea.Cmd {
	if m.state.Server == nil {
		return func() tea.Msg {
			return model.ApiErrorMsg{Message: "No server configured"}
		}
	}

	selectedApps := make([]string, 0, len(m.state.Selections.SelectedApps))
	for checkKey, selected := range m.state.Selections.SelectedApps {
		if selected {
			selectedApps = append(selectedApps, checkKey)
		}
	}

	if len(selectedApps) == 0 {
		return func() tea.Msg {
			return model.ApiErrorMsg{Message: "No applications selected"}
		}
	}

	refresh := multiAppRefresh{apps: selectedApps, hard: hard, epoch: m.switchEpoch, server: m.state.Server}
	return refresh.run
}

type multiAppRefresh struct {
	apps   []string
	hard   bool
	epoch  int
	server *model.Server
}

func (r multiAppRefresh) run() tea.Msg {
	appService := api.NewApplicationService(r.server)

	for _, checkKey := range r.apps {
		if err := r.refreshApp(appService, model.CheckedAppTarget(checkKey)); tokenRejected(err) {
			return model.AuthErrorMsg{Error: err, SwitchEpoch: r.epoch}
		}
	}

	return model.MultiRefreshCompletedMsg{AppCount: len(r.apps), Success: true, Hard: r.hard}
}

func (r multiAppRefresh) refreshApp(appService *api.ApplicationService, app model.AppActionTarget) error {
	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	defer cancel()
	opts := &api.RefreshOptions{
		Hard:         r.hard,
		AppNamespace: app.AppNamespace,
	}

	err := appService.RefreshApplication(ctx, app.AppName, opts)
	if err != nil {
		cblog.With("component", "api").Error("Refresh failed for app", "app", app.AppName, "err", err)
	}
	return err
}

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

func (m *Model) startRollbackSession(appName string, appNamespace *string) tea.Cmd {
	if m.state.Server == nil {
		epoch := m.switchEpoch
		return func() tea.Msg {
			return model.ApiErrorMsg{Message: "No server configured", SwitchEpoch: epoch}
		}
	}
	load := rollbackHistoryLoad{
		epoch:        m.switchEpoch,
		server:       m.state.Server,
		appName:      appName,
		appNamespace: appNamespace,
		screen:       m.state.Rollback,
	}
	return load.run
}

type rollbackHistoryLoad struct {
	epoch        int
	server       *model.Server
	appName      string
	appNamespace *string
	screen       *model.RollbackState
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
		AskedRollback:   l.screen,
	}
}

func (l rollbackHistoryLoad) loadFailed(err error) tea.Msg {
	errMsg := err.Error()
	cblog.With("component", "rollback").Error("Rollback session failed", "app", l.appName, "err", err)
	if isAuthenticationError(errMsg) {
		return model.AuthErrorMsg{Error: err, SwitchEpoch: l.epoch, AskedRollback: l.screen}
	}
	return model.ApiErrorMsg{Message: "Failed to load application: " + err.Error(), SwitchEpoch: l.epoch, RollbackHistoryOf: l.screen}
}

func newestFirstRollbackRows(history []api.DeploymentHistory) []model.RollbackRow {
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
		screen:          m.state.Rollback,
	}
	return rollback.run
}

type rollbackExecution struct {
	epoch           int
	server          *model.Server
	request         model.RollbackRequest
	disableAutoSync bool
	watchAfter      bool
	screen          *model.RollbackState
}

func (r rollbackExecution) run() tea.Msg {
	ctx, cancel := appcontext.WithMinAPITimeout(context.Background(), 60*time.Second)
	defer cancel()

	apiService := services.NewArgoApiService(r.server)

	if r.disableAutoSync {
		if err := apiService.DisableAutoSync(ctx, r.server, r.request.Name, r.request.AppNamespace); err != nil {
			return r.rollbackFailed("Failed to disable auto-sync: ", ": auto-sync could not be turned off", err)
		}
	}

	err := apiService.RollbackApplication(ctx, r.server, r.request)
	if err != nil {
		return r.rollbackFailed("Failed to rollback application: ", r.effectOnAutoSync(), err)
	}

	return model.RollbackExecutedMsg{
		AppName:      r.request.Name,
		AppNamespace: r.request.AppNamespace,
		Success:      true,
		Watch:        r.watchAfter,
		SentRollback: r.screen,
	}
}

func (r rollbackExecution) effectOnAutoSync() string {
	if r.disableAutoSync {
		return ", auto-sync is now off"
	}
	return ""
}

func (r rollbackExecution) rollbackFailed(prefix, effectOnAutoSync string, err error) tea.Msg {
	if isAuthenticationError(err.Error()) {
		return model.AuthErrorMsg{Error: err, SwitchEpoch: r.epoch, AskedRollback: r.screen, SentRollback: r.screen, EffectOnAutoSync: effectOnAutoSync}
	}
	return model.ApiErrorMsg{Message: prefix + err.Error(), SwitchEpoch: r.epoch, SentRollback: r.screen, EffectOnAutoSync: effectOnAutoSync}
}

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

func shortRevision(revision string) string {
	if len(revision) > 8 {
		return revision[:8]
	}
	return revision
}

func (m *Model) deleteSelectedApplications(cascade bool, propagationPolicy string) tea.Cmd {
	if m.state.Server == nil {
		return func() tea.Msg {
			return model.ApiErrorMsg{Message: "No server configured"}
		}
	}

	selectedApps := make([]string, 0, len(m.state.Selections.SelectedApps))
	for checkKey := range m.state.Selections.SelectedApps {
		selectedApps = append(selectedApps, checkKey)
	}

	if len(selectedApps) == 0 {
		return func() tea.Msg {
			return model.ApiErrorMsg{Message: "No applications selected"}
		}
	}

	multi := multiAppDelete{
		m:       m,
		server:  m.state.Server,
		apps:    selectedApps,
		options: DeleteOptions{Cascade: cascade, PropagationPolicy: propagationPolicy},
	}
	return multi.run
}

type multiAppDelete struct {
	m       *Model
	server  *model.Server
	apps    []string
	options DeleteOptions
}

func (d multiAppDelete) run() tea.Msg {
	cblog.With("component", "app-delete").Info("Starting sequential multi-delete", "count", len(d.apps), "cascade", d.options.Cascade, "policy", d.options.PropagationPolicy)

	deleteService := appdelete.NewAppDeleteService(d.server)

	var failedApps []string
	successCount := 0

	for _, checkKey := range d.apps {
		failure, failed := d.deleteApp(deleteService, model.CheckedAppTarget(checkKey), successCount+len(failedApps)+1)
		if failed {
			failedApps = append(failedApps, failure)
		} else {
			successCount++
		}
	}

	return d.result(failedApps, successCount)
}

func (d multiAppDelete) deleteApp(deleteService appdelete.AppDeleteService, app model.AppActionTarget, position int) (string, bool) {
	cblog.With("component", "app-delete").Debug("Deleting app", "app", app.AppName, "progress", fmt.Sprintf("%d/%d", position, len(d.apps)))

	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	err := d.m.deleteApplicationHelper(ctx, d.server, deleteService, AppDeleteParams{
		AppName:   app.AppName,
		Namespace: app.AppNamespace,
		Options:   d.options,
	})
	cancel()
	if err != nil {
		cblog.With("component", "app-delete").Error("Failed to delete app", "app", app.AppName, "err", err)
		return fmt.Sprintf("%s (%v)", app.AppName, err), true
	}
	cblog.With("component", "app-delete").Info("Successfully deleted app", "app", app.AppName)
	return "", false
}

func (d multiAppDelete) result(failedApps []string, successCount int) tea.Msg {
	if len(failedApps) > 0 {
		cblog.With("component", "app-delete").Error("Multi-delete partially failed",
			"failed", len(failedApps), "succeeded", successCount, "total", len(d.apps))
		errorMsg := fmt.Sprintf("Failed to delete %d/%d apps: %s",
			len(failedApps), len(d.apps), strings.Join(failedApps, ", "))
		return model.AppDeleteErrorMsg{
			AppName: "multiple",
			Error:   errorMsg,
		}
	}

	cblog.With("component", "app-delete").Info("Sequential multi-delete completed successfully", "count", successCount)
	return model.MultiDeleteCompletedMsg{AppCount: successCount, Success: true}
}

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

func (m *Model) deleteSingleApplication(params AppDeleteParams) tea.Cmd {
	if m.state.Server == nil {
		return func() tea.Msg {
			return model.AppDeleteErrorMsg{
				AppName: params.AppName,
				Error:   "No server configured",
			}
		}
	}

	epoch := m.switchEpoch
	server := m.state.Server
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

		return model.AppDeleteSuccessMsg{AppName: params.AppName, AppNamespace: params.Namespace, SwitchEpoch: epoch}
	}
}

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
		AppNamespace: target.AppNamespace,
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

func extractUserFriendlyError(err error) string {
	if err == nil {
		return ""
	}

	var argoErr *apperrors.ArgonautError
	if stdErrors.As(err, &argoErr) {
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
	appNames := slices.Sorted(maps.Keys(appResources))
	if refusal := m.refuseSyncOfGoneApp(appNames); refusal != nil {
		return refusal
	}

	call := resourceSyncCall{targetCount: len(targets), appResources: appResources, appNames: appNames,
		appNamespaces: m.shownAppNamespaces(appNames), prune: prune, force: force, epoch: m.switchEpoch, server: m.state.Server}
	return call.run
}

func (m *Model) refuseSyncOfGoneApp(appNames []string) tea.Cmd {
	for _, name := range appNames {
		if m.treeShowsAppWithoutNamespace(name) && m.watchAppIndex(name, nil) < 0 {
			return func() tea.Msg {
				return model.ResourceSyncErrorMsg{Error: "Application " + name + " is no longer in the list"}
			}
		}
	}
	return nil
}

func (m *Model) treeShowsAppWithoutNamespace(appName string) bool {
	if treeApp := m.state.UI.TreeApp; treeApp != nil && treeApp.Name == appName {
		return appNamespaceOrEmpty(treeApp.AppNamespace) == ""
	}
	if m.treeView == nil {
		return false
	}
	appNamespace, shown := m.treeView.AppNamespace(appName)
	return shown && appNamespace == ""
}

func (m *Model) shownAppNamespaces(appNames []string) map[string]string {
	namespaces := make(map[string]string, len(appNames))
	for _, name := range appNames {
		namespaces[name] = appNamespaceOrEmpty(m.shownOrFirstListedAppNamespace(name))
	}
	return namespaces
}

func resourceSyncTargetsByApp(targets []model.ResourceSyncTarget) map[string][]api.SyncResourceTarget {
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
	targetCount   int
	appResources  map[string][]api.SyncResourceTarget
	appNames      []string
	appNamespaces map[string]string
	prune         bool
	force         bool
	epoch         int
	server        *model.Server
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
		AppNamespace: c.appNamespaces[appName],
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
	if tokenRejected(err) {
		return model.AuthErrorMsg{Error: err, SwitchEpoch: l.epoch}
	}
	errMsg := extractUserFriendlyError(err)
	cblog.With("component", "events").Error("Failed to list events",
		"app", l.target.AppName, "kind", l.target.Resource.Kind, "name", l.target.Resource.Name, "err", err)
	return model.EventsErrorMsg{Target: l.target, Error: errMsg, SwitchEpoch: l.epoch, LoadSeq: l.loadSeq}
}

func (m *Model) loadSyncStatus(target model.SyncStatusTarget, loadSeq int) tea.Cmd {
	epoch := m.switchEpoch
	server := m.state.Server
	if server == nil {
		return func() tea.Msg {
			return model.SyncStatusErrorMsg{Target: target, Error: "No server configured", SwitchEpoch: epoch, LoadSeq: loadSeq}
		}
	}

	load := syncStatusLoad{target: target, loadSeq: loadSeq, epoch: epoch, server: server}
	return load.run
}

type syncStatusLoad struct {
	target  model.SyncStatusTarget
	loadSeq int
	epoch   int
	server  *model.Server
}

func (l syncStatusLoad) run() tea.Msg {
	appService := api.NewApplicationService(l.server)

	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	defer cancel()

	var appNamespace *string
	if l.target.AppNamespace != "" {
		appNamespace = &l.target.AppNamespace
	}
	argoApp, err := appService.GetApplication(ctx, l.target.AppName, appNamespace)
	if err != nil {
		return l.failed(err)
	}
	return model.SyncStatusLoadedMsg{Target: l.target, Details: api.ConvertOperationState(*argoApp), SwitchEpoch: l.epoch, LoadSeq: l.loadSeq}
}

func (l syncStatusLoad) failed(err error) tea.Msg {
	if tokenRejected(err) {
		return model.AuthErrorMsg{Error: err, SwitchEpoch: l.epoch}
	}
	errMsg := extractUserFriendlyError(err)
	cblog.With("component", "sync-status").Error("Failed to get application",
		"app", l.target.AppName, "err", err)
	return model.SyncStatusErrorMsg{Target: l.target, Error: errMsg, SwitchEpoch: l.epoch, LoadSeq: l.loadSeq}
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
