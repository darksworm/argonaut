package main

import "github.com/darksworm/argonaut/pkg/model"

func (m *Model) cleanupAppWatcher() *Model {
	if m.appWatchCleanup != nil {
		m.appWatchCleanup()
		m.appWatchCleanup = nil
	}
	return m
}

func (m *Model) cleanupTreeWatchers() *Model {
	for _, c := range m.treeWatchCleanups {
		if c != nil {
			c()
		}
	}
	m.treeWatchCleanups = nil
	if m.treeStreamDone != nil {
		close(m.treeStreamDone)
		m.treeStreamDone = make(chan struct{})
	}
	m.closePane()
	return m
}

func (m *Model) safeChangeView(newView model.View) *Model {
	if m.state.Navigation.View == model.ViewTree && newView != model.ViewTree {
		m = m.cleanupTreeWatchers()
	}
	m.state.Navigation.View = newView
	m.listNav.Reset()
	return m
}
