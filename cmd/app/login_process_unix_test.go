//go:build unix

package main

import (
	"context"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
	"golang.org/x/term"
)

type loginTerminal struct {
	user   *os.File
	child  *os.File
	output *lockedBuffer
}

func openLoginTerminal(t *testing.T) loginTerminal {
	t.Helper()
	user, child, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = user.Close(); _ = child.Close() })
	output := &lockedBuffer{}
	go func() { _, _ = io.Copy(output, user) }()
	return loginTerminal{user: user, child: child, output: output}
}

func (terminal loginTerminal) start(args ...string) <-chan error {
	process := &loginProcess{command: newArgocdCommand(context.Background(), args)}
	process.SetStdin(terminal.child)
	process.SetStdout(terminal.child)
	process.SetStderr(terminal.child)
	done := make(chan error, 1)
	go func() { done <- process.Run() }()
	return done
}

func (terminal loginTerminal) waitFor(t *testing.T, text string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(terminal.output.String(), text) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("no %q in %q", text, terminal.output)
}

func requireResult(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("the login did not end")
		return nil
	}
}

const loginDidNotFinish = "Login did not finish. Press Enter to return."

func TestAFailedLoginWaitsForEnterSoTheErrorCanBeRead(t *testing.T) {
	putFakeArgocdOnPath(t, "echo 'rpc error: wrong password'; exit 20")
	logs := captureDebugLogs(t)
	terminal := openLoginTerminal(t)
	done := terminal.start("login", "prod.example.com", "--username", loginMarker)
	terminal.waitFor(t, "rpc error: wrong password")
	terminal.waitFor(t, loginDidNotFinish)
	select {
	case <-done:
		t.Fatal("the login ended before Enter")
	case <-time.After(50 * time.Millisecond):
	}
	_, _ = terminal.user.Write([]byte("\r"))
	if err := requireResult(t, done); err == nil {
		t.Error("a failed login gave no error")
	}
	if got := logs.String(); !strings.Contains(got, "command=login") || !strings.Contains(got, "exitCode=20") || strings.Contains(got, loginMarker) {
		t.Errorf("log %q, want only the subcommand and the exit code", got)
	}
}

func TestASuccessfulLoginReturnsAtOnce(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	terminal := openLoginTerminal(t)
	if err := requireResult(t, terminal.start("relogin")); err != nil {
		t.Errorf("got %v", err)
	}
	if strings.Contains(terminal.output.String(), "Press Enter") {
		t.Errorf("output %q asks for Enter", terminal.output)
	}
}

func TestALoginKilledAtThePasswordPromptLeavesTheTerminalAsItWas(t *testing.T) {
	putFakeArgocdOnPath(t, "stty -echo; kill -INT $$")
	terminal := openLoginTerminal(t)
	before, err := term.GetState(int(terminal.child.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	done := terminal.start("relogin")
	terminal.waitFor(t, loginDidNotFinish)
	_, _ = terminal.user.Write([]byte("\r"))
	_ = requireResult(t, done)
	after, err := term.GetState(int(terminal.child.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Error("the terminal kept the settings of the password prompt")
	}
}

func TestAMissingArgocdIsAFailedLogin(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	terminal := openLoginTerminal(t)
	done := terminal.start("relogin")
	terminal.waitFor(t, loginDidNotFinish)
	_, _ = terminal.user.Write([]byte("\r"))
	if err := requireResult(t, done); err == nil {
		t.Error("a missing argocd gave no error")
	}
}
