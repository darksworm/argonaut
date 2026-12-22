package main

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestPaneAgeTick_RefreshesTheAgeEverySecond(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := buildBaseModel(100, 30)
		m.config.Events.RefreshInterval = "10s"
		m.switchEpoch = 4
		start := time.Now()

		msg := m.schedulePaneAgeTick(7)()

		if got := time.Since(start); got != time.Second {
			t.Errorf("tick after %s, want 1s", got)
		}
		if want := (paneAgeTickMsg{switchEpoch: 4, loadSeq: 7}); msg != want {
			t.Errorf("tick = %+v, want %+v", msg, want)
		}
	})
}

func TestPaneWatchRefresh_TickCarriesTheLoadThatArmedIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := openEventsPane(t, buildEventsPaneTestModel())
		m.switchEpoch = 4

		msg := m.armPaneWatchRefresh()()

		want := paneWatchRefreshDueMsg{switchEpoch: 4, loadSeq: m.state.Events.LoadSeq}
		if msg != want {
			t.Errorf("tick = %+v, want %+v", msg, want)
		}
	})
}

func TestPaneRetarget_WaitsLongerThanAKeyRepeatBeforeFetching(t *testing.T) {
	const keyRepeat = 50 * time.Millisecond
	synctest.Test(t, func(t *testing.T) {
		m := buildBaseModel(100, 30)
		start := time.Now()

		m.schedulePaneFetch(1)()

		if got := time.Since(start); got <= keyRepeat {
			t.Errorf("fetch due after %s, want longer than a held key's repeat of %s", got, keyRepeat)
		}
	})
}
