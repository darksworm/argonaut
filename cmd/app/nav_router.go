package main

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/tui/listnav"
)

type NavigatorContext struct {
	Navigator *listnav.ListNavigator

	GetItemCount func() int

	GetViewportHeight func() int

	OnNavigate func(changed bool)

	AfterNavigate func(changed bool) tea.Cmd

	SupportsNavigation bool

	DirectOffset *int
	PageSize     func() int
	MaxOffset    func() int
}

func isNavigationKey(msg tea.KeyMsg) bool {
	switch msg.String() {
	case "up", "k", "down", "j", "pgup", "pgdown", "g", "G":
		return true
	default:
		return false
	}
}

type pendingMotion struct {
	count              int
	servesUnfinishedGG bool
}

const largestMotionCount = 99999

func (p *pendingMotion) takesDigit(key string) bool {
	if len(key) != 1 || key[0] < '0' || key[0] > '9' {
		return false
	}
	return key != "0" || p.count > 0
}

func (p *pendingMotion) addDigit(key string) {
	p.count = min(p.count*10+int(key[0]-'0'), largestMotionCount)
}

var modesOfOtherCountedLists = map[model.Mode]bool{
	model.ModeTheme:    true,
	model.ModeRollback: true,
}

func (m *Model) countsMoves() bool {
	if m.state.Mode == model.ModeNormal {
		return true
	}
	return modesOfOtherCountedLists[m.state.Mode] && m.getNavigatorContext().SupportsNavigation
}

func (m *Model) waitsForSecondG(key string) bool {
	return key == "g" && m.state.Navigation.LastGPressed > 0
}

func (m *Model) motionCountKey(key string) bool {
	if m.motion.servesUnfinishedGG && key != "g" {
		m.motion = pendingMotion{}
	}
	if !m.motion.takesDigit(key) || !m.countsMoves() {
		return false
	}
	m.motion.addDigit(key)
	return true
}

func (m *Model) treeNavigatorContext() *NavigatorContext {
	if m.treeView == nil {
		return &NavigatorContext{SupportsNavigation: false}
	}
	m.treeNav.SetItemCount(m.treeView.VisibleCount())
	m.treeNav.SetCursor(m.treeView.SelectedIndex())
	return &NavigatorContext{
		Navigator:         m.treeNav,
		GetItemCount:      func() int { return m.treeView.VisibleCount() },
		GetViewportHeight: m.treeViewportHeight,
		OnNavigate: func(changed bool) {
			if changed {
				m.treeView.SetSelectedIndex(m.treeNav.Cursor())
			}
		},
		AfterNavigate: func(changed bool) tea.Cmd {
			if changed {
				return m.retargetOpenPane()
			}
			return nil
		},
		SupportsNavigation: true,
	}
}

func (m *Model) getNavigatorContext() *NavigatorContext {
	switch m.state.Mode {
	case model.ModeTheme:
		return m.themeNavigatorContext()

	case model.ModeRollback:
		return m.rollbackNavigatorContext()

	case model.ModeHelp:
		return m.helpNavigatorContext()

	case model.ModeDiff:
		return m.diffNavigatorContext()

	case model.ModeNormal:
		if m.state.Navigation.View == model.ViewTree {
			return m.treeNavigatorContext()
		}
		return m.listNavigatorContext()

	default:
		return &NavigatorContext{SupportsNavigation: false}
	}
}

func (m *Model) themeNavigatorContext() *NavigatorContext {
	m.ensureThemeOptionsLoaded()
	if len(m.themeOptions) == 0 {
		return &NavigatorContext{SupportsNavigation: false}
	}
	return &NavigatorContext{
		Navigator:         m.themeNav,
		GetItemCount:      func() int { return len(m.themeOptions) },
		GetViewportHeight: m.themePageSize,
		OnNavigate: func(changed bool) {
			if changed {
				m.syncThemeNavToState()
				m.applyThemePreview(m.themeOptions[m.themeNav.Cursor()].Name)
			}
		},
		SupportsNavigation: true,
	}
}

func (m *Model) rollbackNavigatorContext() *NavigatorContext {
	if m.state.Rollback == nil || m.state.Rollback.Loading || m.state.Rollback.Mode == "confirm" {
		return &NavigatorContext{SupportsNavigation: false}
	}
	m.rollbackNav.SetItemCount(len(m.state.Rollback.Rows))
	m.rollbackNav.SetCursor(m.state.Rollback.SelectedIdx)
	return &NavigatorContext{
		Navigator:         m.rollbackNav,
		GetItemCount:      func() int { return len(m.state.Rollback.Rows) },
		GetViewportHeight: m.rollbackPageSize,
		OnNavigate: func(changed bool) {
			if changed {
				m.state.Rollback.SelectedIdx = m.rollbackNav.Cursor()
			}
		},
		AfterNavigate: func(changed bool) tea.Cmd {
			if changed {
				return m.retargetRollbackPane()
			}
			return nil
		},
		SupportsNavigation: true,
	}
}

func (m *Model) helpNavigatorContext() *NavigatorContext {
	offset := &m.state.Modals.HelpScrollOffset
	*offset = min(*offset, m.helpMaxScroll())
	return &NavigatorContext{
		SupportsNavigation: true,
		DirectOffset:       offset,
		PageSize:           m.helpPageSize,
		MaxOffset:          m.helpMaxScroll,
	}
}

func (m *Model) diffNavigatorContext() *NavigatorContext {
	if m.state.Diff == nil {
		return &NavigatorContext{SupportsNavigation: false}
	}
	return &NavigatorContext{
		SupportsNavigation: true,
		DirectOffset:       &m.state.Diff.Offset,
		PageSize:           m.diffPageSize,
	}
}

func (m *Model) listNavigatorContext() *NavigatorContext {
	return &NavigatorContext{
		Navigator:         m.listNav,
		GetItemCount:      func() int { return len(m.getVisibleItemsForCurrentView()) },
		GetViewportHeight: m.listViewportHeight,
		OnNavigate: func(changed bool) {
			if changed {
				m.state.Navigation.SelectedIdx = m.listNav.Cursor()
			}
		},
		SupportsNavigation: true,
	}
}

func (m *Model) executeNavigation(ctx *NavigatorContext, msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if !ctx.SupportsNavigation {
		return m, nil
	}

	if ctx.DirectOffset != nil {
		return m.executeDirectOffsetNavigation(ctx, msg)
	}

	ctx.Navigator.SetItemCount(ctx.GetItemCount())
	ctx.Navigator.SetViewportHeight(ctx.GetViewportHeight())

	if msg.String() == "g" && !m.doubleGPressed() {
		return m, nil
	}
	changed := moveListNavigator(ctx.Navigator, msg.String(), m.motion.count)

	if ctx.OnNavigate != nil {
		ctx.OnNavigate(changed)
	}
	if ctx.AfterNavigate != nil {
		return m, ctx.AfterNavigate(changed)
	}

	return m, nil
}

func (m *Model) doubleGPressed() bool {
	now := time.Now().UnixMilli()
	if m.state.Navigation.LastGPressed > 0 && now-m.state.Navigation.LastGPressed < 500 {
		m.state.Navigation.LastGPressed = 0
		return true
	}
	m.state.Navigation.LastGPressed = now
	return false
}

func moveListNavigator(nav *listnav.ListNavigator, key string, count int) bool {
	if count > 0 && (key == "g" || key == "G") {
		return goToRow(nav, count)
	}
	repeat := max(1, count)
	switch key {
	case "up", "k":
		return nav.MoveBy(-repeat)
	case "down", "j":
		return nav.MoveBy(repeat)
	case "pgup":
		return turnPages(nav.PageUp, repeat)
	case "pgdown":
		return turnPages(nav.PageDown, repeat)
	case "g":
		return nav.GoToTop()
	case "G":
		return nav.GoToBottom()
	}
	return false
}

func goToRow(nav *listnav.ListNavigator, row int) bool {
	before := nav.Cursor()
	nav.SetCursor(row - 1)
	return nav.Cursor() != before
}

func turnPages(turnPage func() bool, pages int) bool {
	changed := false
	for page := 0; page < pages; page++ {
		changed = turnPage() || changed
	}
	return changed
}

func (m *Model) executeDirectOffsetNavigation(ctx *NavigatorContext, msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up", "k":
		*ctx.DirectOffset = max(0, *ctx.DirectOffset-1)
	case "down", "j":
		*ctx.DirectOffset = *ctx.DirectOffset + 1
	case "pgup":
		*ctx.DirectOffset = max(0, *ctx.DirectOffset-ctx.PageSize())
	case "pgdown":
		*ctx.DirectOffset = *ctx.DirectOffset + ctx.PageSize()
	case "g":
		now := time.Now().UnixMilli()
		if m.state.Navigation.LastGPressed > 0 && now-m.state.Navigation.LastGPressed < 500 {
			*ctx.DirectOffset = 0
			m.state.Navigation.LastGPressed = 0
		} else {
			m.state.Navigation.LastGPressed = now
		}
	case "G":
		*ctx.DirectOffset = 1 << 30
	}
	if ctx.MaxOffset != nil {
		*ctx.DirectOffset = min(*ctx.DirectOffset, ctx.MaxOffset())
	}
	return m, nil
}
