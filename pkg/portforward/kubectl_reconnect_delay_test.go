package portforward

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

const (
	s6DelayChild  = "S6_RECONNECT_DELAY_CHILD"
	s6DelayPrefix = "reconnect delay: "
)

func TestS6_ReconnectDelayIsTwoSecondsUnlessAValidOverrideIsSet(t *testing.T) {
	if os.Getenv(s6DelayChild) == "1" {
		fmt.Println(s6DelayPrefix + reconnectDelay.String())
		return
	}
	wantByOverride := map[string]string{
		"":      "2s",
		"200ms": "200ms",
		"0s":    "0s",
		"-1s":   "2s",
		"soon":  "2s",
	}
	for override, want := range wantByOverride {
		t.Run("override="+override, func(t *testing.T) {
			if got := s6DelayInNewProcess(t, override); got != want {
				t.Errorf("reconnect delay is %q, want %q", got, want)
			}
		})
	}
}

func s6DelayInNewProcess(t *testing.T, override string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.Command(exe, "-test.run=^TestS6_ReconnectDelayIsTwoSecondsUnlessAValidOverrideIsSet$")
	child.Env = append(os.Environ(), s6DelayChild+"=1", "ARGONAUT_PF_RECONNECT_DELAY="+override)
	out, err := child.CombinedOutput()
	if err != nil {
		t.Fatalf("child process: %v\n%s", err, out)
	}
	_, rest, _ := strings.Cut(string(out), s6DelayPrefix)
	delay, _, _ := strings.Cut(rest, "\n")
	return delay
}
