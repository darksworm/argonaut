package main

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/tui/listnav"
)

// NavigatorContext provides navigation configuration for the current mode/view.
// It encapsulates the navigator instance, sizing functions, and post-navigation
// callbacks that handle view-specific side effects.
type NavigatorContext struct {
	// Navigator to use (nil for direct offset modes like Diff)
	Navigator *listnav.ListNavigator

	// Item count function - called before each navigation operation
	GetItemCount func() int

	// Viewport height function - called before each navigation operation
	GetViewportHeight func() int

	// Post-navigation callback - called after navigation to handle side effects
	// The 'changed' parameter indicates whether the cursor actually moved
	OnNavigate func(changed bool)

	// AfterNavigate optionally returns a follow-up command (e.g. the side
	// pane's debounced refetch when the selection changed)
	AfterNavigate func(changed bool) tea.Cmd

	// Whether this context supports navigation (false for Search, Command modes)
	SupportsNavigation bool

	// For direct offset modes (Diff view, Help) that don't use a navigator
	DirectOffset *int
	PageSize     func() int
	// MaxOffset optionally caps DirectOffset after each key (nil: the
	// renderer clamps instead)
	MaxOffset func() int
}

// isNavigationKey returns true if the key is a list navigation key.
// These keys are handled centrally by the navigation router.
func isNavigationKey(msg tea.KeyMsg) bool {
	switch msg.String() {
	case "up", "k", "down", "j", "pgup", "pgdown", "g", "G":
		return true
	default:
		return false
	}
}

// treeNavigatorContext is the tree view's navigation wiring, shared by
// normal mode and the side panes (which navigate the tree beneath them).
func (m *Model) treeNavigatorContext() *NavigatorContext {
	if m.treeView == nil {
		return &NavigatorContext{SupportsNavigation: false}
	}
	// The selection may have been set outside the navigator (search jumps,
	// direct SetSelectedIndex) — start from where the tree actually is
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
				// The side pane is a lens over the selection
				return m.retargetOpenPane()
			}
			return nil
		},
		SupportsNavigation: true,
	}
}

// getNavigatorContext returns the appropriate NavigatorContext based on current mode and view.
// This is the single source of truth for "which navigator handles navigation in this state".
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
		// Check for tree view first
		if m.state.Navigation.View == model.ViewTree {
			return m.treeNavigatorContext()
		}
		// Default: list navigation (apps, clusters, namespaces, projects)
		return m.listNavigatorContext()

	default:
		// ModeSearch, ModeCommand, ModeConfirmSync, etc.
		// These modes don't support list navigation
		return &NavigatorContext{SupportsNavigation: false}
	}
}

// themeNavigatorContext moves through the theme picker and previews the
// theme under the cursor.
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

// rollbackNavigatorContext moves through the rollback history list.
func (m *Model) rollbackNavigatorContext() *NavigatorContext {
	// The confirm modal pins its target — no list navigation beneath it
	if m.state.Rollback == nil || m.state.Rollback.Loading || m.state.Rollback.Mode == "confirm" {
		return &NavigatorContext{SupportsNavigation: false}
	}
	// The navigator outlives rollback sessions — start from where the
	// state actually is, not where the last session left the cursor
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
				// The detail pane is a lens over the selection
				return m.retargetRollbackPane()
			}
			return nil
		},
		SupportsNavigation: true,
	}
}

// helpNavigatorContext scrolls the help modal's body when it is taller
// than the terminal. The offset is clamped first, so a terminal that grew
// since the last key does not leave it past the end.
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

// diffNavigatorContext scrolls the diff view by its offset.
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

// listNavigatorContext moves through the apps, clusters, namespaces or
// projects list.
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

// executeNavigation handles navigation key presses using the provided context.
// It updates the navigator state and invokes the OnNavigate callback for side effects.
func (m *Model) executeNavigation(ctx *NavigatorContext, msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if !ctx.SupportsNavigation {
		return m, nil
	}

	// Handle DirectOffset mode (Diff view)
	if ctx.DirectOffset != nil {
		return m.executeDirectOffsetNavigation(ctx, msg)
	}

	// Sync navigator with current item count and viewport
	ctx.Navigator.SetItemCount(ctx.GetItemCount())
	ctx.Navigator.SetViewportHeight(ctx.GetViewportHeight())

	if msg.String() == "g" && !m.doubleGPressed() {
		// Don't invoke OnNavigate for first 'g' press
		return m, nil
	}
	changed := moveListNavigator(ctx.Navigator, msg.String())

	// Invoke post-navigation callback for side effects
	if ctx.OnNavigate != nil {
		ctx.OnNavigate(changed)
	}
	if ctx.AfterNavigate != nil {
		return m, ctx.AfterNavigate(changed)
	}

	return m, nil
}

// doubleGPressed reports whether this g completes a gg (go to top). A
// first g only records when it was pressed.
func (m *Model) doubleGPressed() bool {
	now := time.Now().UnixMilli()
	if m.state.Navigation.LastGPressed > 0 && now-m.state.Navigation.LastGPressed < 500 {
		m.state.Navigation.LastGPressed = 0
		return true
	}
	m.state.Navigation.LastGPressed = now
	return false
}

// moveListNavigator moves the navigator for a navigation key and reports
// whether the cursor moved. A g here is the second of a gg.
func moveListNavigator(nav *listnav.ListNavigator, key string) bool {
	switch key {
	case "up", "k":
		return nav.MoveUp()
	case "down", "j":
		return nav.MoveDown()
	case "pgup":
		return nav.PageUp()
	case "pgdown":
		return nav.PageDown()
	case "g":
		return nav.GoToTop()
	case "G":
		return nav.GoToBottom()
	}
	return false
}

// executeDirectOffsetNavigation handles navigation for views using direct offset (Diff, Help).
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
		// Set to large value; clamped on render
		*ctx.DirectOffset = 1 << 30
	}
	if ctx.MaxOffset != nil {
		*ctx.DirectOffset = min(*ctx.DirectOffset, ctx.MaxOffset())
	}
	return m, nil
}
