package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

const motionCountRows = 100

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

type motionCountView struct {
	start  func() *Model
	cursor func(m *Model) int
}

var motionCountViews = map[string]motionCountView{
	"list": {motionCountListModel, func(m *Model) int { return m.state.Navigation.SelectedIdx }},
	"tree": {motionCountTreeModel, func(m *Model) int { return m.treeView.SelectedIndex() }},
}

func motionCountCheck(t *testing.T, keys []string, want int) {
	t.Helper()
	for name, v := range motionCountViews {
		m := v.start()
		motionCountPress(m, keys...)
		if got := v.cursor(m); got != want {
			t.Errorf("%s, keys %q: cursor on row %d, want %d", name, keys, got, want)
		}
	}
}

func TestMotionCount_ACountRepeatsTheMove(t *testing.T) {
	motionCountCheck(t, []string{"5", "j"}, 5)
	motionCountCheck(t, []string{"1", "2", "j"}, 12)
	motionCountCheck(t, []string{"1", "0", "down", "3", "k"}, 7)
	motionCountCheck(t, []string{"2", "0", "j", "3", "up"}, 17)
}

func TestMotionCount_ACountBeforeGGoesToThatRow(t *testing.T) {
	motionCountCheck(t, []string{"4", "2", "G"}, 41)
	motionCountCheck(t, []string{"1", "G"}, 0)
	motionCountCheck(t, []string{"9", "9", "9", "G"}, motionCountRows-1)
	motionCountCheck(t, []string{"G"}, motionCountRows-1)
}

func TestMotionCount_ACountBeforeGGGoesToThatRowAsBeforeG(t *testing.T) {
	motionCountCheck(t, []string{"5", "g", "g"}, 4)
	motionCountCheck(t, []string{"4", "2", "g", "g"}, 41)
	motionCountCheck(t, []string{"9", "9", "9", "g", "g"}, motionCountRows-1)
	motionCountCheck(t, []string{"G", "g", "g"}, 0)
}

func TestMotionCount_ACountBeforeGGServesThatJumpOnly(t *testing.T) {
	motionCountCheck(t, []string{"5", "g", "g", "j"}, 5)
	motionCountCheck(t, []string{"5", "g", "g", "g", "g"}, 0)
}

func TestMotionCount_AnUnfinishedGGTakesItsCountWithIt(t *testing.T) {
	motionCountCheck(t, []string{"5", "g", "j"}, 1)
	motionCountCheck(t, []string{"5", "g", "3", "j"}, 3)
	motionCountCheck(t, []string{"5", "g", "G"}, motionCountRows-1)
}

func TestMotionCount_AnEscapeInsideTheDebounceWindowStillForgetsTheCount(t *testing.T) {
	for name, v := range motionCountViews {
		m := v.start()
		m.state.Navigation.LastEscPressed = time.Now().UnixMilli()

		motionCountPress(m, "5", "esc", "j")

		if v.cursor(m) != 1 || m.state.Navigation.View != v.start().state.Navigation.View {
			t.Errorf("%s: cursor on row %d in view %s, want row 1 in the same view", name, v.cursor(m), m.state.Navigation.View)
		}
	}
}

func TestMotionCount_ACountRepeatsAPageTurn(t *testing.T) {
	for name, v := range motionCountViews {
		twice, counted := v.start(), v.start()
		motionCountPress(twice, "pgdown", "pgdown", "pgdown", "pgup")

		motionCountPress(counted, "3", "pgdown", "1", "pgup")

		if v.cursor(counted) != v.cursor(twice) || v.cursor(counted) == 0 {
			t.Errorf("%s: cursor on row %d, want %d as after the same page turns one by one", name, v.cursor(counted), v.cursor(twice))
		}
	}
}

func TestMotionCount_ACountServesOneMoveOnly(t *testing.T) {
	motionCountCheck(t, []string{"5", "j", "j"}, 6)
}

func TestMotionCount_AZeroAloneIsNotACount(t *testing.T) {
	motionCountCheck(t, []string{"0", "j"}, 1)
}

func TestMotionCount_ACountIsForgottenWhenAKeyThatDoesNotMoveComes(t *testing.T) {
	for name, v := range motionCountViews {
		m := v.start()
		motionCountPress(m, "5", "?")
		m.state.Mode = model.ModeNormal

		motionCountPress(m, "j")

		if v.cursor(m) != 1 {
			t.Errorf("%s: cursor on row %d, want 1", name, v.cursor(m))
		}
	}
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
