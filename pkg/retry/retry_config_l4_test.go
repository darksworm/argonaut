package retry

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestL4_EnvIntAcceptsOnlyPositiveIntegers(t *testing.T) {
	for value, want := range map[string]int{"": 7, "3": 3, "1": 1, "0": 7, "-2": 7, "many": 7} {
		t.Setenv("L4_INT", value)
		if got := envInt("L4_INT", 7); got != want {
			t.Errorf("envInt(%q) = %d, want %d", value, got, want)
		}
	}
}

func TestL4_EnvDurationAcceptsZeroButNoNegativeDuration(t *testing.T) {
	def := 7 * time.Second
	for value, want := range map[string]time.Duration{
		"": def, "50ms": 50 * time.Millisecond, "0": 0, "-1s": def, "50": def,
	} {
		t.Setenv("L4_DURATION", value)
		if got := envDuration("L4_DURATION", def); got != want {
			t.Errorf("envDuration(%q) = %v, want %v", value, got, want)
		}
	}
}

func TestL4_NetworkConfigIsOverridableFromTheEnvironment(t *testing.T) {
	if os.Getenv("L4_PRINT_NETWORK_CONFIG") != "" {
		fmt.Printf("network config: %d %v\n", NetworkConfig.MaxAttempts, NetworkConfig.InitialDelay)
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestL4_NetworkConfigIsOverridableFromTheEnvironment$", "-test.count=1")
	cmd.Env = append(os.Environ(), "L4_PRINT_NETWORK_CONFIG=1",
		"ARGONAUT_RETRY_MAX_ATTEMPTS=9", "ARGONAUT_RETRY_INITIAL_DELAY=42ms")
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "network config: 9 42ms\n") {
		t.Errorf("child printed %q, %v; want 9 attempts and 42ms", out, err)
	}
}

func TestL4_JitterAddsUpToTenPercentSoClientsDoNotRetryTogether(t *testing.T) {
	config := RetryConfig{InitialDelay: time.Second, MaxDelay: time.Minute, Multiplier: 2}
	if got := calculateDelay(1, config); got != time.Second {
		t.Errorf("delay without jitter = %v, want 1s", got)
	}
	config.Jitter = true
	low, high := time.Hour, time.Duration(0)
	for range 2000 {
		delay := calculateDelay(1, config)
		low, high = min(low, delay), max(high, delay)
	}
	if low < time.Second || high >= 1100*time.Millisecond {
		t.Errorf("jittered delays span %v to %v, want within [1s, 1.1s)", low, high)
	}
	if low > 1040*time.Millisecond || high < 1060*time.Millisecond {
		t.Errorf("jittered delays span only %v to %v", low, high)
	}
}
