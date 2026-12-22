package main

import (
	"strings"
	"testing"
)

func TestPkgModel_WatchBatchWindowMatchesThe500msOfTheArgoCDWebUI(t *testing.T) {
	delays := s2WatchDelaysOfNewProcess(t, nil)
	if !strings.Contains(delays, "batch 500ms,") {
		t.Errorf("without overrides the watch delays are %q, want batch 500ms", delays)
	}
}
