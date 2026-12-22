package main

import (
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

func s3Quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, quits := cmd().(model.QuitMsg)
	return quits
}

func TestS3_QuitChords_NeedTheSecondKeyWithinHalfASecond(t *testing.T) {
	for _, second := range []string{"Z", "Q"} {
		for _, c := range []struct {
			gap   time.Duration
			quits bool
		}{{499 * time.Millisecond, true}, {500 * time.Millisecond, false}} {
			t.Run("Z"+second+" after "+c.gap.String(), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					m := h2Model()
					m.handleKeyMsg(charKey("Z"))
					time.Sleep(c.gap)

					_, cmd := m.handleKeyMsg(charKey(second))

					if got := s3Quits(cmd); got != c.quits {
						t.Errorf("quits = %t, want %t", got, c.quits)
					}
				})
			})
		}
	}
}

func TestS3_SecondEsc_IsDroppedWithin100MillisecondsOfTheLastOneThatPassed(t *testing.T) {
	for _, c := range []struct {
		name string
		gaps []time.Duration
		want model.View
	}{
		{"99ms", []time.Duration{99 * time.Millisecond}, model.ViewNamespaces},
		{"100ms", []time.Duration{100 * time.Millisecond}, model.ViewClusters},
		{"a dropped esc does not extend the window", []time.Duration{60 * time.Millisecond, 40 * time.Millisecond}, model.ViewClusters},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m := h2Model()
				m.state.Navigation.View = model.ViewProjects
				m.handleKeyMsg(charKey("esc"))
				for _, gap := range c.gaps {
					time.Sleep(gap)
					m.handleKeyMsg(charKey("esc"))
				}

				if got := m.state.Navigation.View; got != c.want {
					t.Errorf("view = %s, want %s", got, c.want)
				}
			})
		})
	}
}

func TestS3_TypeAhead_IsForgottenAfter800MillisecondsOfIdle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := buildResourceActionTestModel(t)
		_, cmd := m.handleResourceActionKeys(testKeyMsg("p"))
		if got := m.state.Modals.ResourceAction.Filter; got != "p" {
			t.Fatalf("setup: filter = %q, want p", got)
		}
		start := time.Now()

		msg := cmd()

		if got := time.Since(start); got != 800*time.Millisecond {
			t.Errorf("the buffer lives for %s, want 800ms", got)
		}
		m.Update(msg)
		if got := m.state.Modals.ResourceAction.Filter; got != "" {
			t.Errorf("filter = %q after the idle time, want empty", got)
		}
	})
}
