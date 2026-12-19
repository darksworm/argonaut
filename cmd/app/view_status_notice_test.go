package main

import (
	"testing"
	"time"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestUpgradeNotice_ShortensStepByStepToFitTheRoom(t *testing.T) {
	cases := []struct {
		room int
		want string
	}{
		{100, "New version available, run :upgrade • "},
		{37, "New version available, run :upgrade • "},
		{36, "please :upgrade • "},
		{17, "please :upgrade • "},
		{16, "pls :upgrade • "},
		{14, "pls :upgrade • "},
		{13, ":upgrade • "},
		{10, ":upgrade • "},
		{9, ""},
		{0, ""},
	}
	for _, c := range cases {
		if got := stripANSI(upgradeNoticeText(c.room)); got != c.want {
			t.Errorf("upgradeNoticeText(%d) = %q, want %q", c.room, got, c.want)
		}
	}
}

func TestWhatsNewNotice_ShortensStepByStepToFitTheRoom(t *testing.T) {
	cases := []struct {
		room int
		want string
	}{
		{100, "Upgraded! Run :changelog to see what's new • "},
		{39, "Upgraded! Run :changelog to see what's new • "},
		{38, "What's new: :changelog • "},
		{27, "What's new: :changelog • "},
		{26, ":changelog • "},
		{15, ":changelog • "},
		{14, ""},
		{0, ""},
	}
	for _, c := range cases {
		if got := stripANSI(whatsNewNoticeText(c.room)); got != c.want {
			t.Errorf("whatsNewNoticeText(%d) = %q, want %q", c.room, got, c.want)
		}
	}
}

func TestStatusNoticeRoom_KeepsReadyTheLeftTextAndThePositionClear(t *testing.T) {
	m := &Model{state: model.NewAppState()}
	m.state.Terminal.Cols = 100
	if got := m.statusNoticeRoom("abc", ""); got != 80 {
		t.Errorf("room without position = %d, want 80", got)
	}
	if got := m.statusNoticeRoom("abc", "1/12"); got != 73 {
		t.Errorf("room with position = %d, want 73", got)
	}
}

func TestUpgradeNotice_HidesOnceShownLongerThanItsTimeout(t *testing.T) {
	m := &Model{state: model.NewAppState()}
	if !m.shouldShowUpgradeNotification() {
		t.Error("without update info the notice should show")
	}
	m.state.UI.UpdateInfo = &model.UpdateInfo{}
	if !m.shouldShowUpgradeNotification() {
		t.Error("before the notice was first shown it should show")
	}
	recent := time.Now().Add(-upgradeNotificationTimeout / 2)
	m.state.UI.UpdateInfo.NotificationShownAt = &recent
	if !m.shouldShowUpgradeNotification() {
		t.Error("within its timeout the notice should show")
	}
	old := time.Now().Add(-2 * upgradeNotificationTimeout)
	m.state.UI.UpdateInfo.NotificationShownAt = &old
	if m.shouldShowUpgradeNotification() {
		t.Error("past its timeout the notice should hide")
	}
}
