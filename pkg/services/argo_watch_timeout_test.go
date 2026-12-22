package services

import (
	"strings"
	"testing"
	"time"

	appcontext "github.com/darksworm/argonaut/pkg/context"
)

func TestS6_ApplicationWatchOutlivesEveryRequestTimeout(t *testing.T) {
	const requestTimeout = 20 * time.Millisecond
	previous := appcontext.DefaultTimeouts
	t.Cleanup(func() { appcontext.DefaultTimeouts = previous })
	appcontext.DefaultTimeouts = appcontext.TimeoutConfig{
		Default:  requestTimeout,
		API:      requestTimeout,
		Auth:     requestTimeout,
		Sync:     requestTimeout,
		Resource: requestTimeout,
		UI:       requestTimeout,
	}
	feed := make(chan string, 1)
	a := p7NewAPI(t, p7Feed(feed))
	events, cleanup, err := NewArgoApiService(a.server()).WatchApplicationsWithOptions(p7Cancelled(t), a.server(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	a.waitHits(t, 1)

	time.Sleep(5 * requestTimeout)
	feed <- p7AppEvent("MODIFIED", "payments", "team-b", "Synced")

	if got := p7Receive(t, events); !strings.HasPrefix(got, "event type=app-updated") {
		t.Errorf("the watch did not deliver an event after %v: %s", 5*requestTimeout, got)
	}
}
