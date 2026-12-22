//go:build unix

package main

import (
	"io"
	"os"
	"os/exec"
	"runtime/pprof"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

func s7UseTerminal(t *testing.T) {
	t.Helper()
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Fatalf("open pty: %v", err)
	}
	stdin, stdout := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = tty, tty
	t.Cleanup(func() {
		os.Stdin, os.Stdout = stdin, stdout
		tty.Close()
		ptmx.Close()
	})
}

func s7StacksThroughK9sLaunch() int {
	var stacks strings.Builder
	_ = pprof.Lookup("goroutine").WriteTo(&stacks, 2)
	return strings.Count(stacks.String(), ".runK9sInPTY")
}

func TestS7_ResizeWatcherEndsWithTheK9sSession(t *testing.T) {
	s7UseTerminal(t)
	before := s7StacksThroughK9sLaunch()
	if msg := runK9sInPTY("true", nil, K9sResourceParams{}); msg != (k9sDoneMsg{}) {
		t.Fatalf("session ended with %+v", msg)
	}
	deadline := time.Now().Add(5 * time.Second)
	for s7StacksThroughK9sLaunch() > before {
		if time.Now().After(deadline) {
			t.Fatal("the resize watcher still runs after the session")
		}
		time.Sleep(time.Millisecond)
	}
}

func s7Pipe(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	t.Cleanup(func() {
		r.Close()
		w.Close()
	})
	return r, w
}

func TestS7_K9sSessionCancelsTheStdinForwarderAndWaitsForIt(t *testing.T) {
	output, k9sEnd := s7Pipe(t)
	k9sEnd.Close()
	cancelR, cancelW := s7Pipe(t)
	cmd := exec.Command("true")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	forwarderEnded := false
	stdinDone := make(chan struct{})
	go func() {
		defer close(stdinDone)
		_, _ = io.ReadAll(cancelR)
		time.Sleep(50 * time.Millisecond)
		forwarderEnded = true
	}()
	finishK9sSession(&k9sSession{cmd: cmd, ptmx: output, size: &k9sScreenSize{rows: 24, cols: 80}}, cancelW, stdinDone)
	if !forwarderEnded {
		t.Error("the session returned while the stdin forwarder still ran")
	}
}
