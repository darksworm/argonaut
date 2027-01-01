package listnav

import "testing"

func moveByNav(cursor, scroll int) *ListNavigator {
	n := New()
	n.SetItemCount(100)
	n.SetViewportHeight(20)
	n.cursor, n.scrollOffset = cursor, scroll
	return n
}

func TestMoveBy_MovesTheCursorSeveralRowsAndScrollsOnlyToKeepItShown(t *testing.T) {
	cases := []struct {
		name                                         string
		cursor, scroll, rows, wantCursor, wantScroll int
	}{
		{"down inside the page", 5, 0, 5, 10, 0},
		{"down past the page", 5, 0, 30, 35, 16},
		{"up past the page", 50, 45, -10, 40, 40},
		{"down past the last row", 95, 80, 30, 99, 80},
		{"up past the first row", 3, 0, -30, 0, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			n := moveByNav(c.cursor, c.scroll)
			n.MoveBy(c.rows)
			if n.Cursor() != c.wantCursor || n.ScrollOffset() != c.wantScroll {
				t.Errorf("cursor %d scroll %d, want cursor %d scroll %d", n.Cursor(), n.ScrollOffset(), c.wantCursor, c.wantScroll)
			}
		})
	}
}

func TestMoveBy_ReportsWhetherTheCursorMoved(t *testing.T) {
	if n := moveByNav(99, 80); n.MoveBy(5) {
		t.Error("moved below the last row")
	}
	if n := moveByNav(5, 0); !n.MoveBy(5) {
		t.Error("did not move inside the list")
	}
	if n := New(); n.MoveBy(5) {
		t.Error("moved in an empty list")
	}
}
