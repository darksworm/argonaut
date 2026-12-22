package treeview

import (
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

func pruneWaitTreeView() *TreeView {
	v := p5OneApp(100, 30)
	v.SetAppSyncSummary("demo", &model.SyncOpSummary{Phase: "Running", StartedAt: p5Now.Add(-3 * time.Minute), AwaitingPruneConfirmation: true})
	return v
}

func TestSyncSummary_WaitOnPruneConfirmationReplacesSyncing(t *testing.T) {
	v := pruneWaitTreeView()

	got := stripANSI(v.compactSyncSummary(v.rootByApp["demo"], nil))

	if want := "· ‖ waiting on prune confirmation"; got != want {
		t.Errorf("summary = %q, want %q", got, want)
	}
}

func TestSyncSummary_WaitGlyphIsWarningColoured(t *testing.T) {
	v := pruneWaitTreeView()
	v.palette.Warning, v.palette.Progress = lipgloss.Color("#010203"), lipgloss.Color("#040506")
	root := v.rootByApp["demo"]

	glyph := lipgloss.NewStyle().Foreground(v.palette.Warning).Render("‖")
	if got := v.compactSyncSummary(root, nil); !strings.Contains(got, glyph) {
		t.Errorf("summary %q does not hold the glyph in the warning colour %q", got, glyph)
	}
	if got := stripANSI(v.compactSyncSummary(root, v.palette.Info)); got != "· ‖ waiting on prune confirmation" {
		t.Errorf("highlighted summary = %q, want the same words", got)
	}
}
