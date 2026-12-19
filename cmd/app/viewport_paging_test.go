package main

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func bu3Tree(t *testing.T, size tandemSize, mode string) *Model {
	t.Helper()
	m := tandemSized(size)
	tandemTreeOf(m, 3*size.rows)
	tandemEnterMode(m, mode)
	return m
}

func bu3DrawnTreeRows(t *testing.T, m *Model) int {
	t.Helper()
	lines := tandemPlainView(m)
	top, bottom := tandemBoxHolding(lines, "Application [api]")
	if top < 0 || bottom <= top+1 {
		t.Fatalf("no tree rows rendered:\n%s", strings.Join(lines, "\n"))
	}
	return bottom - top - 1
}

func TestViewport_BarsUseDrawnRows(t *testing.T) {
	tandemKeepTheme(t)
	for _, mode := range []string{"search", "command"} {
		t.Run(mode, func(t *testing.T) {
			bu3CheckTreeSizes(t, mode)
		})
	}
}

func bu3CheckTreeSizes(t *testing.T, mode string) {
	t.Helper()
	for _, size := range tandemSizes {
		m := bu3Tree(t, size, mode)
		if drawn, budget := bu3DrawnTreeRows(t, m), m.viewportRowBudget(); budget != drawn {
			t.Errorf("%s: viewport budget %d, drawn rows %d", size, budget, drawn)
		}
	}
}

func TestViewport_ThemePageUsesDrawnRows(t *testing.T) {
	tandemKeepTheme(t)
	tandemTempHome(t)
	for _, size := range tandemSizes {
		m := tandemThemeModal(t, size)
		names := map[string]bool{}
		for _, opt := range m.themeOptions {
			names[opt.Name] = true
		}
		drawn := tandemCountNames(tandemPlainView(m), names)
		if drawn < 1 || m.themePageSize() != drawn {
			t.Errorf("%s: theme page size %d, drawn themes %d", size, m.themePageSize(), drawn)
		}
	}
}

func TestViewport_ThemePageDownReachesLast(t *testing.T) {
	tandemKeepTheme(t)
	tandemTempHome(t)
	m := tandemThemeModal(t, tandemSize{100, 30})
	if len(m.themeOptions) != 20 {
		t.Fatalf("theme count %d, want 20", len(m.themeOptions))
	}
	m.themeNav.SetCursor(0)
	m.syncThemeNavToState()
	m.handleKeyMsg(charKey("pgdown"))
	if got, want := m.themeNav.Cursor(), len(m.themeOptions)-1; got != want {
		t.Errorf("theme cursor %d, want last theme %d", got, want)
	}
	want := "► " + m.themeOptions[len(m.themeOptions)-1].Name
	if view := stripANSI(m.View().Content); !strings.Contains(view, want) {
		t.Errorf("last theme %q is off screen:\n%s", want, view)
	}
}

func bu3CursorOnScreen(t *testing.T, m *Model) {
	t.Helper()
	_, _, _, name, ok := m.treeView.SelectedResource()
	if !ok {
		t.Fatalf("cursor %d has no resource", m.treeView.SelectedIndex())
	}
	if view := stripANSI(m.View().Content); !strings.Contains(view, name) {
		t.Errorf("cursor row %s is off screen:\n%s", name, view)
	}
}

func TestViewport_TreePageDownWithBars(t *testing.T) {
	tandemKeepTheme(t)
	for _, mode := range []string{"search", "command"} {
		for _, size := range tandemSizes {
			t.Run(fmt.Sprintf("%s/%s", mode, size), func(t *testing.T) {
				bu3PageTree(t, bu3Tree(t, size, mode))
			})
		}
	}
}

func bu3PageTree(t *testing.T, m *Model) {
	t.Helper()
	page := bu3DrawnTreeRows(t, m)
	if m.treeView.VisibleCount() <= page {
		t.Fatal("tree must contain more than one page")
	}
	for i := 0; i < 2; i++ {
		before := m.treeView.SelectedIndex()
		m.executeNavigation(m.treeNavigatorContext(), charKey("pgdown"))
		if got := m.treeView.SelectedIndex() - before; got != page {
			t.Errorf("page down moved %d rows, want %d drawn rows", got, page)
		}
		bu3CursorOnScreen(t, m)
	}
	for _, key := range []string{"down", "up", "pgup", "pgdown"} {
		m.executeNavigation(m.treeNavigatorContext(), charKey(key))
		bu3CursorOnScreen(t, m)
	}
}

type bu3ThemeExpect struct {
	rows   int
	offset int
}

type bu3ThemeGrowthCase struct {
	name      string
	from, to  tandemSize
	scrollEnd bool
	want      bu3ThemeExpect
}

func bu3DrawnThemes(m *Model) int {
	names := map[string]bool{}
	for _, opt := range m.themeOptions {
		names[opt.Name] = true
	}
	return tandemCountNames(tandemPlainView(m), names)
}

func bu3Resize(m *Model, size tandemSize) *Model {
	next, _ := m.Update(tea.WindowSizeMsg{Width: size.cols, Height: size.rows})
	return next.(*Model)
}

func bu3AssertThemeWindow(t *testing.T, m *Model, want bu3ThemeExpect) {
	t.Helper()
	if got := m.themePageSize(); got != want.rows {
		t.Errorf("theme page size %d, want %d", got, want.rows)
	}
	if got := bu3DrawnThemes(m); got != want.rows {
		t.Errorf("drawn themes %d, want %d", got, want.rows)
	}
	if got := m.state.UI.ThemeScrollOffset; got != want.offset {
		t.Errorf("theme scroll offset %d, want %d", got, want.offset)
	}
}

func bu3RunThemeReopen(t *testing.T, tc bu3ThemeGrowthCase) {
	t.Helper()
	m := tandemThemeModal(t, tc.from)
	if tc.scrollEnd {
		m.handleKeyMsg(charKey("G"))
	}
	m.handleKeyMsg(charKey("esc"))
	m = bu3Resize(m, tc.to)
	m, _ = tandemTypeCommand(t, m, "theme")
	bu3AssertThemeWindow(t, m, tc.want)
}

func bu3RunThemeResizeOpen(t *testing.T, tc bu3ThemeGrowthCase) {
	t.Helper()
	m := tandemThemeModal(t, tc.from)
	if tc.scrollEnd {
		m.handleKeyMsg(charKey("G"))
	}
	m = bu3Resize(m, tc.to)
	m.handleKeyMsg(charKey("k"))
	bu3AssertThemeWindow(t, m, tc.want)
}

func TestViewport_ThemeGrowthAfterScroll(t *testing.T) {
	tandemKeepTheme(t)
	tandemTempHome(t)
	reopen := []bu3ThemeGrowthCase{
		{"reopen_80x24_to_100x30", tandemSize{80, 24}, tandemSize{100, 30}, false, bu3ThemeExpect{20, 0}},
		{"reopen_80x14_to_120x40", tandemSize{80, 14}, tandemSize{120, 40}, true, bu3ThemeExpect{20, 0}},
	}
	for _, tc := range reopen {
		t.Run(tc.name, func(t *testing.T) { bu3RunThemeReopen(t, tc) })
	}
	resizeOpen := []bu3ThemeGrowthCase{
		{"resize_open_80x24_to_120x40", tandemSize{80, 24}, tandemSize{120, 40}, true, bu3ThemeExpect{20, 0}},
		{"resize_open_80x14_to_80x24", tandemSize{80, 14}, tandemSize{80, 24}, true, bu3ThemeExpect{13, 7}},
	}
	for _, tc := range resizeOpen {
		t.Run(tc.name, func(t *testing.T) { bu3RunThemeResizeOpen(t, tc) })
	}
}

func TestViewport_ThemePageSizeIgnoresScrollOffsetWhenEmpty(t *testing.T) {
	m := tandemSized(tandemSize{100, 30})
	m.themeOptions = nil
	m.state.UI.ThemeScrollOffset = 7
	if got := m.themePageSize(); got != 0 {
		t.Errorf("theme page size %d with empty options and offset 7, want 0", got)
	}
}
