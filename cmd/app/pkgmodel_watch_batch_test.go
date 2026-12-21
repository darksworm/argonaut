package main

import (
	"testing"
	"time"
)

func TestPkgModel_WatchBatchWindowMatchesThe500msOfTheArgoCDWebUI(t *testing.T) {
	if watchBatchDrain != 500*time.Millisecond {
		t.Errorf("the watch batches events for %v, want 500ms", watchBatchDrain)
	}
}
