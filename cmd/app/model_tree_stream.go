package main

import (
	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/model"
)

func (m *Model) watchTreeDeliver(msg model.ResourceTreeStreamMsg) {
	select {
	case m.treeStream <- msg:
		cblog.With("component", "ui").Debug("Tree event delivered to channel", "app", msg.AppName)
	default:
		cblog.With("component", "ui").Warn("Tree channel full, dropping event", "app", msg.AppName)
	}
}

func (m *Model) consumeTreeEvent() tea.Cmd {
	ch := m.treeStream
	done := m.treeStreamDone
	return func() tea.Msg {
		if ch == nil {
			return nil
		}
		select {
		case <-done:
			return nil
		default:
		}
		select {
		case ev, ok := <-ch:
			if !ok {
				cblog.With("component", "ui").Debug("Tree stream channel closed")
				return nil
			}
			cblog.With("component", "ui").Debug("Consumed tree event", "app", ev.AppName)
			return ev
		case <-done:
			return nil
		}
	}
}
