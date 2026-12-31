package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

const (
	motionCountRows    = 100
	motionCountLastRow = -1
)

func motionCountPress(m *Model, keys ...string) {
	for _, key := range keys {
		m.handleKeyMsg(charKey(key))
	}
}

func motionCountListModel() *Model {
	m := h2Model()
	m.state.Navigation.View = model.ViewApps
	m.state.Apps = make([]model.App, motionCountRows)
	for i := range m.state.Apps {
		m.state.Apps[i] = model.App{Name: fmt.Sprintf("app-%03d", i)}
	}
	return m
}

func motionCountTreeModel() *Model {
	m := h2Model()
	m.state.Navigation.View = model.ViewTree
	m.treeView = treeview.NewTreeView(100, 30)
	nodes := make([]api.ResourceNode, motionCountRows-1)
	for i := range nodes {
		nodes[i] = api.ResourceNode{UID: fmt.Sprintf("cm-%03d", i), Kind: "ConfigMap", Name: fmt.Sprintf("cm-%03d", i)}
	}
	m.treeView.UpsertAppTree("api", &api.ResourceTree{Nodes: nodes})
	return m
}

func motionCountThemeModel() *Model {
	m := h2Model()
	m.state.Mode = model.ModeTheme
	m.themeOptions = buildThemeOptions()
	return m
}

func motionCountRollbackModel() *Model {
	m := h2Model()
	m.state.Mode = model.ModeRollback
	m.state.Rollback = &model.RollbackState{AppName: "api", Mode: "list", Rows: make([]model.RollbackRow, motionCountRows)}
	return m
}

type motionCountView struct {
	start  func() *Model
	cursor func(m *Model) int
	rows   int
}

var motionCountViews = map[string]motionCountView{
	"list":     {motionCountListModel, func(m *Model) int { return m.state.Navigation.SelectedIdx }, motionCountRows},
	"tree":     {motionCountTreeModel, func(m *Model) int { return m.treeView.SelectedIndex() }, motionCountRows},
	"theme":    {motionCountThemeModel, func(m *Model) int { return m.themeNav.Cursor() }, len(buildThemeOptions())},
	"rollback": {motionCountRollbackModel, func(m *Model) int { return m.state.Rollback.SelectedIdx }, motionCountRows},
}

func motionCountEachView(t *testing.T, check func(t *testing.T, v motionCountView, m *Model)) {
	t.Helper()
	charKeepTheme(t)
	for name, v := range motionCountViews {
		t.Run(name, func(t *testing.T) { check(t, v, v.start()) })
	}
}

func motionCountCheck(t *testing.T, keys string, want int) {
	t.Helper()
	motionCountEachView(t, func(t *testing.T, v motionCountView, m *Model) {
		wantRow := want
		if want == motionCountLastRow {
			wantRow = v.rows - 1
		}
		motionCountPress(m, strings.Fields(keys)...)
		if got := v.cursor(m); got != wantRow {
			t.Errorf("keys %q: cursor on row %d, want %d", keys, got, wantRow)
		}
	})
}

func TestMotionCount_EveryCountedListHasRowsForTheseTests(t *testing.T) {
	for name, v := range motionCountViews {
		if v.rows < 20 {
			t.Errorf("%s has %d rows, want at least 20", name, v.rows)
		}
	}
}

func TestMotionCount_ACountRepeatsTheMove(t *testing.T) {
	motionCountCheck(t, "5 j", 5)
	motionCountCheck(t, "1 2 j", 12)
	motionCountCheck(t, "1 0 down 3 k", 7)
	motionCountCheck(t, "1 5 j 3 up", 12)
}

func TestMotionCount_ACountBeforeGGoesToThatRow(t *testing.T) {
	motionCountCheck(t, "1 7 G", 16)
	motionCountCheck(t, "1 G", 0)
	motionCountCheck(t, "9 9 9 G", motionCountLastRow)
	motionCountCheck(t, "G", motionCountLastRow)
}

func TestMotionCount_ACountBeforeGGGoesToThatRowAsBeforeG(t *testing.T) {
	motionCountCheck(t, "5 g g", 4)
	motionCountCheck(t, "1 7 g g", 16)
	motionCountCheck(t, "9 9 9 g g", motionCountLastRow)
	motionCountCheck(t, "G g g", 0)
}

func TestMotionCount_ACountBeforeGGServesThatJumpOnly(t *testing.T) {
	motionCountCheck(t, "5 g g j", 5)
	motionCountCheck(t, "5 g g g g", 0)
}

func TestMotionCount_AnUnfinishedGGTakesItsCountWithIt(t *testing.T) {
	motionCountCheck(t, "5 g j", 1)
	motionCountCheck(t, "5 g 3 j", 3)
	motionCountCheck(t, "5 g G", motionCountLastRow)
}

func TestMotionCount_AGGThatComesTooLateAfterACountedGGoesToTheFirstRow(t *testing.T) {
	motionCountEachView(t, func(t *testing.T, v motionCountView, m *Model) {
		motionCountPress(m, "8", "j", "5", "g")
		m.state.Navigation.LastGPressed = time.Now().Add(-time.Minute).UnixMilli()

		motionCountPress(m, "g", "g")

		if v.cursor(m) != 0 {
			t.Errorf("cursor on row %d, want the first row", v.cursor(m))
		}
	})
}

func TestMotionCount_APlainGLeavesNoPendingMotion(t *testing.T) {
	motionCountEachView(t, func(t *testing.T, v motionCountView, m *Model) {
		motionCountPress(m, "g")

		if m.motion != (pendingMotion{}) {
			t.Errorf("pending motion %+v, want none", m.motion)
		}
	})
}

func TestMotionCount_ACountRepeatsAPageTurn(t *testing.T) {
	motionCountEachView(t, func(t *testing.T, v motionCountView, m *Model) {
		oneByOne := v.start()
		motionCountPress(oneByOne, "pgdown", "pgdown")

		motionCountPress(m, "2", "pgdown")

		if v.cursor(m) != v.cursor(oneByOne) || v.cursor(m) == 0 {
			t.Errorf("cursor on row %d, want %d as after the same page turns one by one", v.cursor(m), v.cursor(oneByOne))
		}
	})
}

func TestMotionCount_MorePageTurnsThanPagesEndOnTheLastRow(t *testing.T) {
	motionCountCheck(t, "9 9 pgdown", motionCountLastRow)
	motionCountCheck(t, "G 9 9 pgup", 0)
}

func TestMotionCount_AVeryLongNumberStopsAtTheLargestCount(t *testing.T) {
	motionCountEachView(t, func(t *testing.T, v motionCountView, m *Model) {
		motionCountPress(m, strings.Split(strings.Repeat("9", 30), "")...)
		if m.motion.count != largestMotionCount {
			t.Errorf("count %d, want the largest, %d", m.motion.count, largestMotionCount)
		}

		motionCountPress(m, "j")

		if v.cursor(m) != v.rows-1 {
			t.Errorf("cursor on row %d, want the last row, %d", v.cursor(m), v.rows-1)
		}
	})
}

func TestMotionCount_ACountServesOneMoveOnly(t *testing.T) {
	motionCountCheck(t, "5 j j", 6)
}

func TestMotionCount_AZeroAloneIsNotACount(t *testing.T) {
	motionCountCheck(t, "0 j", 1)
}

func TestMotionCount_ACountIsForgottenWhenAKeyThatDoesNotMoveComes(t *testing.T) {
	motionCountCheck(t, "5 x j", 1)
}

func TestMotionCount_EscOnlyCancelsAPendingCount(t *testing.T) {
	m := motionCountListModel()
	m.state.UI.ActiveFilter = "app-0"
	m.state.Selections.SelectedApps = model.StringSetFromSlice([]string{"app-001"})

	motionCountPress(m, "5", "esc", "j")

	if m.state.Navigation.SelectedIdx != 1 {
		t.Errorf("cursor on row %d, want 1", m.state.Navigation.SelectedIdx)
	}
	if m.state.UI.ActiveFilter != "app-0" || len(m.state.Selections.SelectedApps) != 1 || m.state.Navigation.View != model.ViewApps {
		t.Errorf("filter %q, %d checked apps, view %s: want the filter, the checked app and the view kept",
			m.state.UI.ActiveFilter, len(m.state.Selections.SelectedApps), m.state.Navigation.View)
	}
}

func TestMotionCount_EscCancelsAPendingCountAndLeavesTheListOpen(t *testing.T) {
	motionCountEachView(t, func(t *testing.T, v motionCountView, m *Model) {
		mode, view := m.state.Mode, m.state.Navigation.View

		motionCountPress(m, "5", "esc", "j")

		if v.cursor(m) != 1 || m.state.Mode != mode || m.state.Navigation.View != view {
			t.Errorf("cursor on row %d in mode %s, view %s: want row 1 in %s, %s", v.cursor(m), m.state.Mode, m.state.Navigation.View, mode, view)
		}
	})
}

func TestMotionCount_EscWithoutACountStillLeavesTheList(t *testing.T) {
	m := motionCountThemeModel()
	charKeepTheme(t)

	motionCountPress(m, "esc")

	if m.state.Mode != model.ModeNormal {
		t.Errorf("mode %s, want normal", m.state.Mode)
	}
}

func TestMotionCount_AnEscapeInsideTheDebounceWindowStillForgetsTheCount(t *testing.T) {
	motionCountEachView(t, func(t *testing.T, v motionCountView, m *Model) {
		m.state.Navigation.LastEscPressed = time.Now().UnixMilli()

		motionCountPress(m, "5", "esc", "j")

		if v.cursor(m) != 1 {
			t.Errorf("cursor on row %d, want 1", v.cursor(m))
		}
	})
}

func TestMotionCount_DigitsStillTypeIntoTheSearchAndTheCommandBar(t *testing.T) {
	for _, open := range []string{"/", ":"} {
		m := motionCountListModel()

		motionCountPress(m, open, "5", "2")

		typed := m.inputComponents.GetSearchValue() + m.inputComponents.GetCommandValue()
		if typed != "52" || m.motion != (pendingMotion{}) {
			t.Errorf("after %q: typed %q with pending motion %+v, want 52 and none", open, typed, m.motion)
		}
	}
}

func TestMotionCount_ADigitInTheRollbackConfirmationIsNotACount(t *testing.T) {
	m := motionCountRollbackModel()
	m.state.Rollback.Mode = "confirm"

	motionCountPress(m, "5")

	if m.motion != (pendingMotion{}) {
		t.Errorf("pending motion %+v, want none", m.motion)
	}
}
