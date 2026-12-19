package api

import (
	"fmt"
	"testing"
	"time"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestSortEventsNewestFirst_EqualTimestampsKeepServerOrder(t *testing.T) {
	older := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	newer := older.Add(time.Minute)
	var events []model.ResourceEvent
	for i := 0; i < 100; i++ {
		seen := older
		if i%2 == 0 {
			seen = newer
		}
		events = append(events, model.ResourceEvent{Reason: fmt.Sprintf("r%03d", i), LastSeen: seen})
	}

	SortEventsNewestFirst(events)

	var want []string
	for i := 0; i < 100; i += 2 {
		want = append(want, fmt.Sprintf("r%03d", i))
	}
	for i := 1; i < 100; i += 2 {
		want = append(want, fmt.Sprintf("r%03d", i))
	}
	for i, event := range events {
		if event.Reason != want[i] {
			t.Fatalf("position %d holds %s, want %s", i, event.Reason, want[i])
		}
	}
}
