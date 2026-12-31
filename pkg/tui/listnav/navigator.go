package listnav

type ListNavigator struct {
	cursor         int
	scrollOffset   int
	itemCount      int
	viewportHeight int
}

func New() *ListNavigator {
	return &ListNavigator{
		cursor:         0,
		scrollOffset:   0,
		itemCount:      0,
		viewportHeight: 10,
	}
}

func (n *ListNavigator) Cursor() int {
	return n.cursor
}

func (n *ListNavigator) ScrollOffset() int {
	return n.scrollOffset
}

func (n *ListNavigator) SetItemCount(count int) {
	n.itemCount = count
	n.clampCursor()
	n.clampScrollOffset()
}

func (n *ListNavigator) SetViewportHeight(h int) {
	if h < 1 {
		h = 1
	}
	n.viewportHeight = h
	n.clampScrollOffset()
}

func (n *ListNavigator) MoveUp() bool {
	if n.cursor <= 0 {
		return false
	}
	n.cursor--
	if n.cursor < n.scrollOffset {
		n.scrollOffset = n.cursor
	}
	return true
}

func (n *ListNavigator) MoveDown() bool {
	if n.itemCount == 0 || n.cursor >= n.itemCount-1 {
		return false
	}
	n.cursor++
	if n.cursor >= n.scrollOffset+n.viewportHeight {
		n.scrollOffset = n.cursor - n.viewportHeight + 1
	}
	return true
}

func (n *ListNavigator) PageUp() bool {
	if n.itemCount == 0 {
		return false
	}
	oldCursor := n.cursor
	oldScroll := n.scrollOffset

	newIdx := n.scrollOffset - n.viewportHeight
	if newIdx < 0 {
		newIdx = 0
	}
	n.cursor = newIdx
	n.scrollOffset = newIdx

	return n.cursor != oldCursor || n.scrollOffset != oldScroll
}

func (n *ListNavigator) PageDown() bool {
	if n.itemCount == 0 {
		return false
	}
	oldCursor := n.cursor
	oldScroll := n.scrollOffset

	maxIdx := n.itemCount - 1

	newIdx := n.scrollOffset + n.viewportHeight
	if newIdx > maxIdx {
		newIdx = maxIdx
	}
	n.cursor = newIdx
	n.scrollOffset = newIdx

	n.clampScrollOffset()

	return n.cursor != oldCursor || n.scrollOffset != oldScroll
}

func (n *ListNavigator) GoToTop() bool {
	if n.cursor == 0 && n.scrollOffset == 0 {
		return false
	}
	n.cursor = 0
	n.scrollOffset = 0
	return true
}

func (n *ListNavigator) GoToBottom() bool {
	if n.itemCount == 0 {
		return false
	}
	lastIdx := n.itemCount - 1
	if n.cursor == lastIdx {
		oldScroll := n.scrollOffset
		n.scrollOffset = max(0, n.itemCount-n.viewportHeight)
		return n.scrollOffset != oldScroll
	}
	n.cursor = lastIdx
	n.scrollOffset = max(0, n.itemCount-n.viewportHeight)
	return true
}

func (n *ListNavigator) SetCursor(idx int) {
	n.cursor = idx
	n.clampCursor()
	n.ensureCursorVisible()
}

func (n *ListNavigator) Reset() {
	n.cursor = 0
	n.scrollOffset = 0
}

func (n *ListNavigator) clampCursor() {
	if n.itemCount == 0 {
		n.cursor = 0
		return
	}
	if n.cursor < 0 {
		n.cursor = 0
	}
	if n.cursor >= n.itemCount {
		n.cursor = n.itemCount - 1
	}
}

func (n *ListNavigator) clampScrollOffset() {
	if n.itemCount == 0 || n.viewportHeight <= 0 {
		n.scrollOffset = 0
		return
	}
	maxScroll := max(0, n.itemCount-n.viewportHeight)
	if n.scrollOffset < 0 {
		n.scrollOffset = 0
	}
	if n.scrollOffset > maxScroll {
		n.scrollOffset = maxScroll
	}
}

func (n *ListNavigator) ensureCursorVisible() {
	if n.cursor < n.scrollOffset {
		n.scrollOffset = n.cursor
	}
	if n.cursor >= n.scrollOffset+n.viewportHeight {
		n.scrollOffset = n.cursor - n.viewportHeight + 1
	}
	n.clampScrollOffset()
}

func (n *ListNavigator) MoveBy(rows int) bool {
	if n.itemCount == 0 {
		return false
	}
	oldCursor := n.cursor
	n.cursor += rows
	n.clampCursor()
	n.ensureCursorVisible()
	return n.cursor != oldCursor
}
