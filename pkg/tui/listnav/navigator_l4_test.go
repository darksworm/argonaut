package listnav

import "testing"

type l4Position struct{ cursor, scroll int }

func l4At(t *testing.T, n *ListNavigator, want l4Position) {
	t.Helper()
	if got := (l4Position{n.Cursor(), n.ScrollOffset()}); got != want {
		t.Errorf("position = %+v, want %+v", got, want)
	}
}

func l4Navigator(items, height int) *ListNavigator {
	n := New()
	n.SetItemCount(items)
	n.SetViewportHeight(height)
	return n
}

func TestL4_NewNavigatorShowsTenRowsUntilToldOtherwise(t *testing.T) {
	n := New()
	n.SetItemCount(20)
	n.SetCursor(9)
	l4At(t, n, l4Position{9, 0})
	n.MoveDown()
	l4At(t, n, l4Position{10, 1})
}

func TestL4_MoveUpScrollsWhenTheCursorLeavesTheTop(t *testing.T) {
	n := l4Navigator(20, 5)
	n.GoToBottom()
	for range 4 {
		n.MoveUp()
	}
	l4At(t, n, l4Position{15, 15})
	n.MoveUp()
	l4At(t, n, l4Position{14, 14})
}

func TestL4_GoToBottomOnTheLastItemStillFixesTheScroll(t *testing.T) {
	n := l4Navigator(20, 5)
	n.GoToBottom()
	n.SetViewportHeight(3)
	l4At(t, n, l4Position{19, 15})
	if !n.GoToBottom() {
		t.Error("the scroll moved, want true")
	}
	l4At(t, n, l4Position{19, 17})
	if n.GoToBottom() {
		t.Error("nothing moved, want false")
	}
}

func TestL4_ShrinkingTheListPullsTheScrollBack(t *testing.T) {
	n := l4Navigator(20, 5)
	n.GoToBottom()
	n.SetItemCount(8)
	l4At(t, n, l4Position{7, 3})
}

func TestL4_PagingReportsWhetherAnythingMoved(t *testing.T) {
	n := l4Navigator(8, 5)
	if n.PageUp() {
		t.Error("page up at the top, want false")
	}
	for _, cursor := range []int{5, 7} {
		if !n.PageDown() || n.Cursor() != cursor {
			t.Errorf("page down went to %d, want true and %d", n.Cursor(), cursor)
		}
	}
	if n.PageDown() {
		t.Error("page down at the end, want false")
	}
}
