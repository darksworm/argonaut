package main

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

// moved: full-screen helpers remain in view.go

// overlaySpec describes a modal/spinner currently being shown above
// the base view. activeOverlay returns one of these (or nil) so the
// "what modal is up?" decision lives in exactly one place — both
// renderMainLayout (which does the actual composition) and row
// renderers via willDesaturateBase consult the same function.
type overlaySpec struct {
	modal       string            // primary modal content; centered on screen
	extraLayers []*lipgloss.Layer // any additional layers below the modal (e.g. a corner badge)
	desaturate  bool              // whether the base view should be dimmed under the modal
}

// activeOverlay returns the overlay currently shown above the base
// view, or nil if none. Branch order matches the original
// renderMainLayout decision tree so behaviour is preserved.
func (m *Model) activeOverlay() *overlaySpec {
	for _, rule := range overlayRules() {
		if rule.applies(m) {
			return rule.buildOverlay(m)
		}
	}
	return nil
}

type overlayRule struct {
	applies     func(m *Model) bool
	modal       func(m *Model) string
	desaturate  bool
	extraLayers func(m *Model) []*lipgloss.Layer
}

func overlayRules() []overlayRule {
	return []overlayRule{
		// Non-desaturating overlays (the modal carries its own opaque
		// content; we don't want to dim what's beneath it).
		{applies: overlayInMode(model.ModeTheme), modal: (*Model).renderThemeSelectionModal},
		{applies: overlayInMode(model.ModeK9sContextSelect), modal: (*Model).renderK9sContextSelectionModal},
		{applies: (*Model).treeLoadingOverlayShown, modal: (*Model).renderTreeLoadingSpinner, desaturate: true},
		{applies: (*Model).confirmSyncOverlayShown, modal: (*Model).confirmSyncOverlayModal, desaturate: true},
		{applies: (*Model).changelogLoadingOverlayShown, modal: (*Model).renderChangelogLoadingModal, desaturate: true},
		{applies: overlayInMode(model.ModeUpgrade, model.ModeUpgradeError, model.ModeUpgradeSuccess), modal: (*Model).upgradeOverlayModal, desaturate: true},
		{applies: overlayInMode(model.ModeNoDiff), modal: (*Model).renderNoDiffModal, desaturate: true},
		{applies: overlayInMode(model.ModeK9sError), modal: (*Model).renderK9sErrorModal, desaturate: true},
		{applies: overlayInMode(model.ModeDefaultViewWarning), modal: (*Model).renderDefaultViewWarningModal, desaturate: true},
		{applies: overlayInMode(model.ModeConfirmAppDelete), modal: (*Model).appDeleteOverlayModal, desaturate: true},
		{applies: overlayInMode(model.ModeConfirmResourceDelete), modal: (*Model).resourceDeleteOverlayModal, desaturate: true},
		{applies: overlayInMode(model.ModeConfirmTerminate), modal: (*Model).terminateOverlayModal, desaturate: true},
		{applies: overlayInMode(model.ModeConfirmSyncPolicy), modal: (*Model).syncPolicyOverlayModal, desaturate: true},
		{applies: overlayInMode(model.ModeConfirmResourceSync), modal: (*Model).resourceSyncOverlayModal, desaturate: true},
		{applies: overlayInMode(model.ModeResourceAction), modal: (*Model).resourceActionOverlayModal, desaturate: true},
		{applies: (*Model).initialLoadingOverlayShown, modal: (*Model).renderInitialLoadingModal, desaturate: true, extraLayers: (*Model).diffLoadingBadgeOverlayLayers},
		{applies: (*Model).noServerOverlayShown, modal: (*Model).renderNoServerModal, desaturate: true},
		{applies: (*Model).diffLoadingOverlayShown, modal: (*Model).renderDiffLoadingSpinner, desaturate: true},
	}
}

func (r overlayRule) buildOverlay(m *Model) *overlaySpec {
	spec := &overlaySpec{modal: r.modal(m), desaturate: r.desaturate}
	if r.extraLayers != nil {
		spec.extraLayers = r.extraLayers(m)
	}
	return spec
}

func overlayInMode(modes ...model.Mode) func(m *Model) bool {
	return func(m *Model) bool {
		for _, mode := range modes {
			if m.state.Mode == mode {
				return true
			}
		}
		return false
	}
}

func (m *Model) treeLoadingOverlayShown() bool {
	return m.state.Navigation.View == model.ViewTree && m.treeLoading
}

func (m *Model) confirmSyncOverlayShown() bool {
	return m.state.Mode == model.ModeConfirmSync || m.state.Modals.ConfirmSyncLoading
}

func (m *Model) changelogLoadingOverlayShown() bool {
	return m.state.Modals.ChangelogLoading
}

func (m *Model) initialLoadingOverlayShown() bool {
	return m.state.Mode == model.ModeLoading && m.state.Navigation.View != model.ViewContexts
}

func (m *Model) noServerOverlayShown() bool {
	return len(m.state.Apps) == 0 && m.state.Mode == model.ModeNormal && m.state.Navigation.View != model.ViewContexts
}

func (m *Model) diffLoadingOverlayShown() bool {
	return m.state.Diff != nil && m.state.Diff.Loading
}

func (m *Model) confirmSyncOverlayModal() string {
	modal := m.renderConfirmSyncModal()
	if m.state.Modals.ConfirmSyncLoading {
		modal = m.renderSyncLoadingModal()
	}
	return modal
}

func (m *Model) upgradeOverlayModal() string {
	switch {
	case m.state.Mode == model.ModeUpgradeError:
		return m.renderUpgradeErrorModal()
	case m.state.Mode == model.ModeUpgradeSuccess:
		return m.renderUpgradeSuccessModal()
	case m.state.Modals.UpgradeLoading:
		return m.renderUpgradeLoadingModal()
	default:
		return m.renderUpgradeConfirmModal()
	}
}

func (m *Model) appDeleteOverlayModal() string {
	modal := m.renderAppDeleteConfirmModal()
	if m.state.Modals.DeleteLoading {
		modal = m.renderAppDeleteLoadingModal()
	}
	return modal
}

func (m *Model) resourceDeleteOverlayModal() string {
	modal := m.renderResourceDeleteConfirmModal()
	if m.state.Modals.ResourceDeleteLoading {
		modal = m.renderResourceDeleteLoadingModal()
	}
	return modal
}

func (m *Model) terminateOverlayModal() string {
	modal := m.renderTerminateConfirmModal()
	if st := m.state.Modals.Terminate; st != nil && st.Loading {
		modal = m.renderTerminateLoadingModal()
	}
	return modal
}

func (m *Model) syncPolicyOverlayModal() string {
	modal := m.renderSyncPolicyConfirmModal()
	if st := m.state.Modals.SyncPolicy; st != nil && st.Loading {
		modal = m.renderSyncPolicyLoadingModal()
	}
	return modal
}

func (m *Model) resourceSyncOverlayModal() string {
	modal := m.renderResourceSyncConfirmModal()
	if m.state.Modals.ResourceSyncLoading {
		modal = m.renderResourceSyncLoadingModal()
	}
	return modal
}

func (m *Model) resourceActionOverlayModal() string {
	st := m.state.Modals.ResourceAction
	switch {
	case st == nil || st.Loading:
		return m.renderResourceActionLoadingModal()
	case st.Executing:
		return m.renderResourceActionExecutingModal()
	case len(st.Actions) == 0:
		return m.renderResourceActionInfoModal()
	default:
		return m.renderResourceActionModal()
	}
}

func (m *Model) diffLoadingBadgeOverlayLayers() []*lipgloss.Layer {
	if m.state.Diff == nil || !m.state.Diff.Loading {
		return nil
	}
	// Diff loading badge in the top-left corner, layered below the
	// loading modal but above the desaturated base.
	badge := m.renderSmallBadge(true, m.state.Terminal.Cols >= 72)
	return []*lipgloss.Layer{lipgloss.NewLayer(badge).X(1).Y(1).Z(1)}
}

// willDesaturateBase reports whether the base view will be rendered
// behind a desaturating overlay. Row renderers consult this so the
// cursor's bg highlight is suppressed while a modal is up — otherwise
// the bg-styled segment survives the per-segment desaturation pass
// and the cursor row leaks through. Single source of truth: derived
// directly from activeOverlay so it can never drift from the actual
// composition.
func (m *Model) willDesaturateBase() bool {
	ov := m.activeOverlay()
	return ov != nil && ov.desaturate
}

// renderTreePanel renders the resource tree view inside a bordered container
// with scrolling. boxWidth is the outer rendered width of the bordered box
// (the terminal width normally; narrower while a side pane is open).
func (m *Model) renderTreePanel(availableRows int, boxWidth int) string {
	contentWidth := max(0, boxWidth-6)
	lines := strings.Split(m.treePanelContent(contentWidth, availableRows), "\n")
	vp := treePanelViewport{cursor: m.treePanelCursorLine(), height: availableRows, total: len(lines)}
	vp.offset = m.treeNav.ScrollOffset()
	vp.clampCursor()
	vp.scrollToCursor()
	vp.clampOffset()

	m.treeNav.SetItemCount(vp.total)
	m.treeNav.SetViewportHeight(vp.height)
	// Note: We don't call SetCursor here because tree view manages its own cursor
	// The scroll offset adjustment is handled by ensuring cursor is visible above

	visibleContent := normalizeLinesToWidth(strings.Join(vp.visibleLines(lines), "\n"), contentWidth)
	// We'll add this to the border title or status line
	_ = vp.scrollInfo()

	return m.treePanelBorderStyle().Width(max(0, boxWidth-2)).Height(availableRows + 1).AlignVertical(lipgloss.Top).Render(visibleContent)
}

type treePanelViewport struct {
	cursor, offset, height, total int
}

func (m *Model) treePanelContent(contentWidth, rows int) string {
	if m.treeView == nil {
		return "(no data)"
	}
	m.treeView.SetSize(contentWidth, rows)
	return m.treeView.Render()
}

func (m *Model) treePanelCursorLine() int {
	if m.treeView == nil {
		return 0
	}
	// Account for blank separator lines inserted between app roots
	if s, ok := interface{}(m.treeView).(interface{ SelectedLineIndex() int }); ok {
		return s.SelectedLineIndex()
	}
	return m.treeView.SelectedIndex()
}

func (vp *treePanelViewport) clampCursor() {
	if vp.cursor >= vp.total {
		vp.cursor = max(0, vp.total-1)
	}
}

func (vp *treePanelViewport) scrollToCursor() {
	if vp.cursor < vp.offset {
		vp.offset = vp.cursor
	} else if vp.cursor >= vp.offset+vp.height {
		vp.offset = vp.cursor - vp.height + 1
	}
}

func (vp *treePanelViewport) clampOffset() {
	if vp.offset < 0 {
		vp.offset = 0
	}
	if vp.offset > max(0, vp.total-vp.height) {
		vp.offset = max(0, vp.total-vp.height)
	}
}

func (vp treePanelViewport) visibleLines(lines []string) []string {
	visibleLines := []string{}
	for i := vp.offset; i < min(vp.offset+vp.height, vp.total); i++ {
		visibleLines = append(visibleLines, lines[i])
	}
	return visibleLines
}

func (vp treePanelViewport) scrollInfo() string {
	if vp.total <= vp.height {
		return ""
	}
	return fmt.Sprintf(" [Line %d/%d, View %d-%d] ",
		vp.cursor+1,
		vp.total,
		vp.offset+1,
		min(vp.offset+vp.height, vp.total))
}

func (m *Model) treePanelBorderStyle() lipgloss.Style {
	style := contentBorderStyle
	if m.paneOpen() {
		// The pane owns the input; the dimmed border says so at a glance
		style = style.BorderForeground(currentPalette.Dim)
	}
	return style
}

// contentInnerWidth computes inner content width inside the bordered box
func (m *Model) contentInnerWidth() int {
	return max(0, m.state.Terminal.Cols-6)
}

// Main layout
func (m *Model) renderMainLayout() string {
	header := m.renderBanner()
	bars := m.renderMainLayoutBars()
	listRows := m.mainLayoutListRows(header, bars)
	sections := m.mainLayoutTopSections(header, bars)
	m.syncTreeDesaturateModeToOverlay()
	sections = append(sections, m.renderMainLayoutBody(listRows)...)
	sections = append(sections, m.renderStatusLine())

	baseView := mainContainerStyle.Render(strings.Join(sections, "\n"))
	ov := m.activeOverlay()
	if ov == nil {
		return baseView
	}
	return m.composeMainLayoutOverlay(baseView, ov)
}

type mainLayoutBars struct {
	search, command string
}

func (m *Model) renderMainLayoutBars() mainLayoutBars {
	var bars mainLayoutBars
	if m.state.Mode == model.ModeSearch {
		bars.search = m.renderEnhancedSearchBar()
	}
	if m.state.Mode == model.ModeCommand {
		bars.command = m.renderEnhancedCommandBar()
	}
	return bars
}

func (m *Model) mainLayoutListRows(header string, bars mainLayoutBars) int {
	const (
		BORDER_LINES       = 2
		TABLE_HEADER_LINES = 0
		TAG_LINE           = 0
		STATUS_LINES       = 1
	)
	headerLines := countLines(header)
	searchLines := countLines(bars.search)
	commandLines := countLines(bars.command)
	overhead := BORDER_LINES + headerLines + searchLines + commandLines + TABLE_HEADER_LINES + TAG_LINE + STATUS_LINES
	availableRows := max(0, m.state.Terminal.Rows-overhead)
	return max(0, availableRows)
}

func (m *Model) mainLayoutTopSections(header string, bars mainLayoutBars) []string {
	sections := []string{header}
	// Add a subtle vertical gap only in wide layout. The narrow banner
	// already includes spacing, so avoid doubling it.
	if m.state.Terminal.Cols > 100 {
		sections = append(sections, "")
	}
	if bars.search != "" {
		sections = append(sections, bars.search)
	}
	if bars.command != "" {
		sections = append(sections, bars.command)
	}
	return sections
}

func (m *Model) syncTreeDesaturateModeToOverlay() {
	if m.treeView != nil && m.state.Navigation.View == model.ViewTree {
		// This makes the tree view only highlight selected items (not cursor) with scoped highlights
		m.treeView.SetDesaturateMode(m.willDesaturateBase())
	}
}

func (m *Model) renderMainLayoutBody(listRows int) []string {
	if m.state.Navigation.View != model.ViewTree {
		return []string{m.renderListView(listRows)}
	}
	if !m.paneOpen() {
		return []string{m.renderTreePanel(listRows, m.state.Terminal.Cols)}
	}
	return m.renderMainLayoutTreeWithPane(listRows)
}

func (m *Model) renderMainLayoutTreeWithPane(listRows int) []string {
	l := m.paneLayout(listRows)
	pane := m.renderSidePane(l)
	tree := m.renderTreePanel(l.treeBodyRows, l.treeBoxWidth)
	if l.side {
		return []string{lipgloss.JoinHorizontal(lipgloss.Top, tree, pane)}
	}
	return []string{tree, pane}
}

func (m *Model) composeMainLayoutOverlay(baseView string, ov *overlaySpec) string {
	base := baseView
	if ov.desaturate {
		base = desaturateANSI(baseView)
	}
	layers := []*lipgloss.Layer{lipgloss.NewLayer(base)}
	layers = append(layers, ov.extraLayers...)
	layers = append(layers, m.mainLayoutModalLayer(ov))
	return m.composeOverlay(layers...)
}

func (m *Model) mainLayoutModalLayer(ov *overlaySpec) *lipgloss.Layer {
	modalX := (m.state.Terminal.Cols - lipgloss.Width(ov.modal)) / 2
	modalY := (m.state.Terminal.Rows - lipgloss.Height(ov.modal)) / 2
	// Modal sits above any extra layers (badges, etc.) the spec carries.
	modalZ := 1
	if len(ov.extraLayers) > 0 {
		modalZ = 2
	}
	return lipgloss.NewLayer(ov.modal).X(modalX).Y(modalY).Z(modalZ)
}

// composeOverlay composites the given layers onto a full-screen canvas and
// returns the rendered string. Layers are drawn in the order provided; use
// .Z() on individual layers to control their stacking order.
func (m *Model) composeOverlay(layers ...*lipgloss.Layer) string {
	canvas := lipgloss.NewCanvas(m.state.Terminal.Cols, m.state.Terminal.Rows)
	canvas.Compose(lipgloss.NewCompositor(layers...))
	return canvas.Render()
}
