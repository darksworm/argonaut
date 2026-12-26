package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/theme"
)

var v10Now = time.Date(2026, 8, 8, 12, 0, 0, 0, time.UTC)

type v10Size struct{ cols, rows int }

// v10Keep saves a package variable and returns the function that restores it.
func v10Keep[T any](p *T) func() {
	saved := *p
	return func() { *p = saved }
}

// v10Theme applies the default theme to every global that applyTheme sets
// and restores them all afterwards, so the raw goldens do not depend on
// which test ran before.
func v10Theme(t *testing.T) {
	t.Helper()
	restores := []func(){
		v10Keep(&currentPalette), v10Keep(&magentaBright), v10Keep(&yellowBright), v10Keep(&dimColor),
		v10Keep(&syncedColor), v10Keep(&outOfSyncColor), v10Keep(&progressColor), v10Keep(&unknownColor),
		v10Keep(&cyanBright), v10Keep(&whiteBright), v10Keep(&redColor),
		v10Keep(&helpTitleColor), v10Keep(&helpSectionColor), v10Keep(&helpHighlightColor),
		v10Keep(&helpTextColor), v10Keep(&helpDimColor), v10Keep(&helpUrlColor),
		v10Keep(&mutedBG), v10Keep(&textOnSelected), v10Keep(&textOnCursorSelected),
		v10Keep(&keycapBG), v10Keep(&neutralBG), v10Keep(&inactiveBG),
		v10Keep(&tableBorderColor), v10Keep(&tableSelectedFG), v10Keep(&tableSelectedBG),
		v10Keep(&textOnAccent), v10Keep(&textOnInfo), v10Keep(&textOnDanger),
		v10Keep(&contentBorderStyle), v10Keep(&headerStyle), v10Keep(&selectedStyle),
		v10Keep(&statusStyle), v10Keep(&cursorOnSelectedStyle), v10Keep(&refreshFlashStyle),
	}
	applyTheme(theme.Default())
	t.Cleanup(func() {
		for _, restore := range restores {
			restore()
		}
	})
}

func v10Ptr[T any](v T) *T { return &v }

func v10At(day, hour, minute int) *time.Time {
	return v10Ptr(time.Date(2026, 8, day, hour, minute, 0, 0, time.UTC))
}

// v10Rows is a 12-entry history, more than the list's 10-row cap, so the
// window scrolls. It covers every initiator kind (the viewer, another user,
// automated, nobody), every metadata state (loaded, loading, failed, partly
// missing) and rows without timestamps.
func v10Rows() []model.RollbackRow {
	short := "fix: retry the watch stream"
	multi := "feat: add the deployment history pane with a much longer subject line than fits\n\nThe body explains why.\nSecond body line."
	long := "chore: bump every dependency in the monorepo to its latest minor version"
	metaErr := "rpc error: code = NotFound desc = commit 5566778 not found in https://github.com/corp/example-apps"
	src := &model.RollbackSource{RepoURL: "https://github.com/corp/example-apps-with-a-really-long-repository-name", Path: "apps/demo/overlays/production", TargetRevision: "main"}
	rows := []model.RollbackRow{
		{ID: 41, Revision: "a1b2c3d4e5f60718", DeployedAt: v10At(8, 10, 2), DeployStartedAt: v10At(8, 10, 0), InitiatedBy: "alice",
			Author: v10Ptr("Alice Example"), Date: v10At(8, 9, 40), Message: v10Ptr(multi), Source: src},
		{ID: 40, Revision: "1122334455aa", DeployedAt: v10At(7, 14, 2), InitiatedBy: "bob.smith",
			Author: v10Ptr("Bob Smith"), Message: v10Ptr(long)},
		{ID: 39, Revision: "deadbeef0011", DeployedAt: v10At(6, 9, 2), Automated: true},
		{ID: 38, Revision: "5566778899bb", InitiatedBy: "", MetaError: v10Ptr(metaErr)},
		{ID: 37, Revision: "abcdef123456", DeployedAt: v10At(4, 16, 30), InitiatedBy: "alice",
			Author: v10Ptr("Alice Example"), Date: v10At(4, 16, 0), Message: v10Ptr(short),
			Source: &model.RollbackSource{RepoURL: "https://github.com/corp/apps", Path: "demo", TargetRevision: "v1.2.3"}},
	}
	for id := 36; id >= 30; id-- {
		rows = append(rows, model.RollbackRow{ID: id, Revision: fmt.Sprintf("%02dcafe%06d", id, id), DeployedAt: v10At(3, id-20, 0),
			Automated: id%2 == 0, Author: v10Ptr("Bot"), Message: v10Ptr(short)})
	}
	return rows
}

// v10Model builds a rollback-view model with a fixed clock and viewer. The
// app shares its name with an app in another namespace, as ADR-0004 asks of
// fixtures; the renderers only show the name.
func v10Model(cols, rows int) *Model {
	m := buildBaseModel(cols, rows)
	m.now = func() time.Time { return v10Now }
	m.currentUsername = "alice"
	teamA, teamB := "team-a", "team-b"
	m.state.Apps = []model.App{{Name: "demo-app", AppNamespace: &teamA}, {Name: "demo-app", AppNamespace: &teamB}}
	m.state.Mode = model.ModeRollback
	m.state.Rollback = &model.RollbackState{
		AppName:         "demo-app",
		AppNamespace:    &teamA,
		CurrentRevision: "a1b2c3d4e5f60718",
		Rows:            v10Rows(),
		SelectedIdx:     1,
		Mode:            "list",
		Watch:           true,
		AutoSyncEnabled: true,
	}
	return m
}

// v10Layout is the pane split under a fixed 3-line banner, so the goldens do
// not depend on the banner renderer.
func v10Layout(m *Model) paneLayout {
	return m.rollbackPaneLayout("banner\nline 2\nline 3")
}

// v10Golden compares the raw output (ANSI kept) and its stripped text.
func v10Golden(t *testing.T, name, out string) {
	t.Helper()
	if !strings.Contains(out, "\x1b[") {
		t.Fatalf("%s: expected styled output, got no ANSI codes", name)
	}
	compareWithGolden(t, name+"_raw", out)
	compareWithGolden(t, name, stripANSI(out))
}

// v10Scenario is one rollback state; edit changes the model before rendering.
type v10Scenario struct {
	name string
	edit func(m *Model)
}

func v10Select(idx int) func(m *Model) {
	return func(m *Model) { m.state.Rollback.SelectedIdx = idx }
}

func v10PaneScenarios() []v10Scenario {
	return append(v10StateScenarios(), v10DetailScenarios()...)
}

// v10StateScenarios cover the list states and the row under the cursor.
func v10StateScenarios() []v10Scenario {
	return []v10Scenario{
		{"no rollback state", func(m *Model) { m.state.Rollback = nil }},
		{"loading", func(m *Model) { m.state.Rollback.Loading = true }},
		{"load error", func(m *Model) {
			m.state.Rollback.Error = "failed to load history: Get \"https://argo.example.com/api/v1/applications/demo-app\": dial tcp 10.0.0.1:443: connect: connection refused"
		}},
		{"empty history", func(m *Model) { m.state.Rollback.Rows = nil }},
		{"current row selected (the viewer deployed it)", v10Select(0)},
		{"other user, no commit date", v10Select(1)},
		{"automated, metadata loading", v10Select(2)},
		{"no initiator, no timestamp, metadata error", v10Select(3)},
		{"viewer row below the current one", v10Select(4)},
		{"last row selected: window scrolled", v10Select(11)},
		{"middle row selected", v10Select(7)},
		{"newer row has no timestamp", func(m *Model) {
			m.state.Rollback.Rows[1].DeployedAt = nil
			m.state.Rollback.SelectedIdx = 2
		}},
	}
}

// v10DetailScenarios cover the detail pane: timestamps, notice and scrolling.
func v10DetailScenarios() []v10Scenario {
	return []v10Scenario{
		{"started time without deployed time", func(m *Model) {
			m.state.Rollback.Rows[0].DeployedAt = nil
			m.state.Rollback.SelectedIdx = 0
		}},
		{"notice", func(m *Model) {
			m.state.Rollback.SelectedIdx = 0
			m.state.Rollback.Notice = "Revision a1b2c3d is already deployed: confirming redeploys it and the watch shows the new sync."
		}},
		{"detail offset negative", func(m *Model) {
			m.state.Rollback.SelectedIdx = 0
			m.state.Rollback.DetailOffset = -5
		}},
		{"detail offset 1", func(m *Model) {
			m.state.Rollback.SelectedIdx = 0
			m.state.Rollback.DetailOffset = 1
		}},
		{"detail offset in the middle", func(m *Model) {
			m.state.Rollback.SelectedIdx = 0
			m.state.Rollback.DetailOffset = 2
		}},
		{"detail offset past the end", func(m *Model) {
			m.state.Rollback.SelectedIdx = 0
			m.state.Rollback.DetailOffset = 999
		}},
	}
}

func v10Modals() []v10Scenario {
	return []v10Scenario{
		{"rollback, auto-sync on, action button, watch on", func(m *Model) {}},
		{"redeploy, auto-sync off, cancel button, prune on", func(m *Model) {
			rb := m.state.Rollback
			rb.SelectedIdx, rb.AutoSyncEnabled, rb.ConfirmSelected, rb.Prune, rb.Watch = 0, false, 1, true, false
		}},
		{"no timestamp, no subject", v10Select(3)},
		{"automated row without metadata", v10Select(2)},
		{"long subject", func(m *Model) {
			m.state.Rollback.Rows[1].Message = v10Ptr(strings.Repeat("a very long commit subject ", 6))
		}},
		{"selection out of range", v10Select(12)},
	}
}

// v10Render runs each scenario on a fresh model at one size and joins the
// outputs under a header line per scenario.
func v10Render(size v10Size, scenarios []v10Scenario, render func(m *Model) string) string {
	var out []string
	for _, sc := range scenarios {
		m := v10Model(size.cols, size.rows)
		sc.edit(m)
		out = append(out, "=== "+sc.name+" ===", render(m))
	}
	return strings.Join(out, "\n")
}

// v10RenderPanes renders the list and detail panes and the detail offset
// that the detail renderer clamps and stores back into the state.
func v10RenderPanes(m *Model) string {
	l := v10Layout(m)
	list := m.renderRollbackList(l)
	detail := m.renderRollbackDetail(l)
	offset := "DetailOffset=<nil state>"
	if m.state.Rollback != nil {
		offset = fmt.Sprintf("DetailOffset=%d", m.state.Rollback.DetailOffset)
	}
	return list + "\n" + detail + "\n" + offset
}

func v10RenderModal(m *Model) string {
	if modal := m.renderRollbackConfirmModal(); modal != "" {
		return modal
	}
	return "<empty modal>"
}

// The list and detail panes, plus the detail offset the detail renderer
// clamps and stores back into the state.
func TestChar_V10_Panes(t *testing.T) {
	v10Theme(t)
	v10Golden(t, "char_v10_panes_100x30", v10Render(v10Size{100, 30}, v10PaneScenarios(), v10RenderPanes))
	compareWithGolden(t, "char_v10_panes_40x24", stripANSI(v10Render(v10Size{40, 24}, v10PaneScenarios(), v10RenderPanes)))
	smallestPanes := v10Render(v10Size{16, 12}, v10PaneScenarios(), v10RenderPanes)
	compareWithGolden(t, "char_v10_panes_16x12", stripANSI(smallestPanes))
}

func TestChar_V10_ConfirmModal(t *testing.T) {
	v10Theme(t)
	v10Golden(t, "char_v10_modal_100x30", v10Render(v10Size{100, 30}, v10Modals(), v10RenderModal))
	compareWithGolden(t, "char_v10_modal_40x24", stripANSI(v10Render(v10Size{40, 24}, v10Modals(), v10RenderModal)))
	noRoomForTheSubject := v10Render(v10Size{16, 12}, v10Modals(), v10RenderModal)
	compareWithGolden(t, "char_v10_modal_16x12", stripANSI(noRoomForTheSubject))
}

// The list at the widths where the subject column is 6, 7 and 8 cells wide:
// under 8 cells the subject is dropped.
func TestChar_V10_ListSubjectThreshold(t *testing.T) {
	v10Theme(t)
	var out []string
	for _, cols := range []int{56, 57, 58} {
		m := v10Model(cols, 24)
		out = append(out, fmt.Sprintf("=== %d columns ===", cols), m.renderRollbackList(v10Layout(m)))
	}
	compareWithGolden(t, "char_v10_list_subject_threshold", stripANSI(strings.Join(out, "\n")))
}

// The detail body on its own, at widths around the label column (15 cells),
// pins the value wrapping and the 1-cell clamp.
func TestChar_V10_DetailBodyWidths(t *testing.T) {
	v10Theme(t)
	var out []string
	for _, width := range []int{0, 15, 16, 30, 120} {
		for _, idx := range []int{0, 1, 2, 3, 4} {
			m := v10Model(100, 30)
			m.state.Rollback.SelectedIdx = idx
			lines := m.renderRollbackDetailBody(width)
			out = append(out, fmt.Sprintf("=== width %d, row %d: %d lines ===", width, idx, len(lines)))
			out = append(out, lines...)
		}
	}
	compareWithGolden(t, "char_v10_detail_body", stripANSI(strings.Join(out, "\n")))
}

// The modal reads the theme globals (dimColor, whiteBright, ...) and the panes
// read currentPalette. Here the two differ, so a swap of one for the other
// shows in the raw golden.
func TestChar_V10_PaletteSplit(t *testing.T) {
	v10Theme(t)
	currentPalette = theme.FromName("dracula")
	scenarios := []v10Scenario{
		{"rollback", func(m *Model) {}},
		{"redeploy, cancel selected, prune on", func(m *Model) {
			rb := m.state.Rollback
			rb.SelectedIdx, rb.ConfirmSelected, rb.Prune = 0, 1, true
		}},
	}
	render := func(m *Model) string { return v10RenderPanes(m) + "\n" + v10RenderModal(m) }
	v10Golden(t, "char_v10_palette_split", v10Render(v10Size{100, 30}, scenarios, render))
}
