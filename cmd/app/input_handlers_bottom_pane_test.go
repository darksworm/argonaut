package main

import (
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestS3_BottomPane_TreePagesByTheRowsThatAreDrawn(t *testing.T) {
	tandemKeepTheme(t)
	for _, size := range []tandemSize{{80, 24}, {80, 40}, {60, 30}} {
		t.Run(size.String(), func(t *testing.T) {
			m := bu3Tree(t, size, "normal")
			m.state.Events = &model.EventsState{Target: model.EventsTarget{AppName: "api"}}
			if m.paneLayout(m.viewportRowBudget()).side {
				t.Fatal("setup: the pane should be below the tree")
			}

			drawn := bu3DrawnTreeRows(t, m)

			if drawn >= m.viewportRowBudget() {
				t.Fatalf("the pane took no rows: %d drawn", drawn)
			}
			if got := m.treeViewportHeight(); got != drawn {
				t.Errorf("tree viewport %d, drawn rows %d", got, drawn)
			}
		})
	}
}
