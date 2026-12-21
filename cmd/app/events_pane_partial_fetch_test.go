package main

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

const eventsReply, detailsReply = "model.EventsErrorMsg", "model.SyncStatusErrorMsg"

func TestPaneFetches_AskOnlyForWhatThePaneLacks(t *testing.T) {
	fetch, refresh := (*Model).paneFetchCmds, (*Model).paneRefreshCmds
	for _, tc := range []struct {
		name  string
		state model.EventsState
		cmds  func(m *Model) tea.Cmd
		want  []string
	}{
		{"both loading", model.EventsState{Loading: true, DetailsLoading: true}, fetch, []string{eventsReply, detailsReply}},
		{"details loading", model.EventsState{DetailsLoading: true}, fetch, []string{detailsReply}},
		{"events loading", model.EventsState{Loading: true}, fetch, []string{eventsReply}},
		{"nothing loading", model.EventsState{}, fetch, nil},
		{"refresh", model.EventsState{}, refresh, []string{detailsReply, eventsReply}},
		{"refresh of a missing resource", model.EventsState{Notice: "No events"}, refresh, []string{detailsReply}},
	} {
		if got := paneReplies(t, tc.state, tc.cmds); fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("%s: fetched %v, want %v", tc.name, got, tc.want)
		}
	}
}

func paneReplies(t *testing.T, st model.EventsState, cmds func(m *Model) tea.Cmd) []string {
	t.Helper()
	m := buildBaseModel(100, 30)
	m.state.Server = nil
	st.Target.AppName = "demo-app"
	m.state.Events = &st
	var replies []string
	for _, msg := range collectMsgs(t, cmds(m)) {
		replies = append(replies, fmt.Sprintf("%T", msg))
	}
	return replies
}
