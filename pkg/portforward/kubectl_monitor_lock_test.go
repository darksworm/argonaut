//go:build linux

package portforward

import (
	"fmt"
	"os/exec"
	"testing"
	"time"
)

func TestS6_StopRequestKillsThePortForwardBeforeWaitingForItsExit(t *testing.T) {
	fake := p11NewFake(t, []string{"none"}, []string{"hang"})
	m := NewManager(Options{})
	cmd, _, err := m.launchPortForwardCmd("pod-a")
	p11Must(t, err)
	fake.waitCalls(t, 1)
	m.cmd = cmd
	close(m.stopCh)

	var stopRequested bool
	returned := make(chan struct{})
	go func() {
		stopRequested = m.portForwardStopRequested()
		close(returned)
	}()

	p11Within(t, "portForwardStopRequested", returned)
	p11Check(t, fmt.Sprint(stopRequested, p11Gone(fake.pid(t, 0))), "true true")
}

func TestS6_WaitForExitReadsTheCommandUnderTheLock(t *testing.T) {
	p11CaptureLog(t)
	m := NewManager(Options{})
	m.cmd = &exec.Cmd{}
	m.mu.Lock()

	returned := make(chan struct{})
	go func() {
		m.waitForPortForwardExit()
		close(returned)
	}()

	select {
	case <-returned:
		t.Error("waitForPortForwardExit read m.cmd while another goroutine held the lock")
	case <-time.After(200 * time.Millisecond):
	}
	m.mu.Unlock()
	p11Within(t, "waitForPortForwardExit", returned)
}
