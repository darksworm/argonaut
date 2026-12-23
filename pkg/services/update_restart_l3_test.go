//go:build unix

package services

import (
	"errors"
	"fmt"
	"strings"
	"syscall"
	"testing"
)

const l3StillRunning = "L3 child is still running"

func l3RequireNoChildProcess(t *testing.T) {
	t.Helper()
	pid, err := syscall.Wait4(-1, nil, syscall.WNOHANG, nil)
	if !errors.Is(err, syscall.ECHILD) {
		t.Fatalf("a process was started: wait gives pid %d and error %v, want ECHILD", pid, err)
	}
}

func TestL3_RestartApplicationChild(t *testing.T) {
	l3RequireCopiedTestBinary(t)
	l3RequireNoChildProcess(t)
	if err := (&UpdateServiceImpl{}).RestartApplication(); err != nil {
		t.Fatal(err)
	}
	l3RequireNoChildProcess(t)
	fmt.Println(l3StillRunning)
}

func TestL3_RestartApplicationLeavesTheRestartToTheUserSoTheTerminalStaysIntact(t *testing.T) {
	_, output, starts := l3RunCopiedTestBinary(t, "bin", "TestL3_RestartApplicationChild")
	if starts != "started\n" {
		t.Errorf("the application started %d times, want once", strings.Count(starts, "started"))
	}
	if !strings.Contains(output, l3StillRunning) || !strings.Contains(output, "Please restart argonaut manually.") {
		t.Errorf("want a running process that asks for a manual restart, got:\n%s", output)
	}
}
