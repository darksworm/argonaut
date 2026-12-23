package main

import (
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestL7_TreeEventReaderKeepsTheStreamItWasBuiltWith(t *testing.T) {
	m := NewModel(nil)
	read := m.consumeTreeEvent()
	m.watchTreeDeliver(model.ResourceTreeStreamMsg{AppName: "old stream"})
	m.treeStream = make(chan model.ResourceTreeStreamMsg, 1)
	m.watchTreeDeliver(model.ResourceTreeStreamMsg{AppName: "new stream"})

	if got, ok := read().(model.ResourceTreeStreamMsg); !ok || got.AppName != "old stream" {
		t.Errorf("read %+v, want the event of the old stream", got)
	}
}

func TestL7_TreeEventReaderEndsWithTheTreeSessionItWasBuiltIn(t *testing.T) {
	m := NewModel(nil)
	read := m.consumeTreeEvent()
	m.cleanupTreeWatchers()

	if got := charRunWithTimeout(t, read); got != nil {
		t.Errorf("read %+v after the session ended, want nothing", got)
	}
}

func TestL7_EndOfATreeSessionWinsOverAPendingEvent(t *testing.T) {
	const enoughToMeetBothChoicesOfARandomSelect = 200
	for range enoughToMeetBothChoicesOfARandomSelect {
		m := &Model{
			treeStream:     make(chan model.ResourceTreeStreamMsg, 1),
			treeStreamDone: make(chan struct{}),
		}
		m.watchTreeDeliver(model.ResourceTreeStreamMsg{AppName: "pending"})
		read := m.consumeTreeEvent()
		close(m.treeStreamDone)
		if got := read(); got != nil {
			t.Fatalf("read %+v after the session ended, want nothing", got)
		}
	}
}
