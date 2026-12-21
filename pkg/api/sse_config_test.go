package api

import "testing"

func TestDefaultSSEConfig_GrowthStrategyIsAdaptive(t *testing.T) {
	if got := DefaultSSEConfig().GrowthStrategy; got != "adaptive" {
		t.Errorf("GrowthStrategy = %q, want adaptive", got)
	}
}
