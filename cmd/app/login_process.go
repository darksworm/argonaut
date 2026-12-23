package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"

	cblog "github.com/charmbracelet/log"
	"golang.org/x/term"
)

const argocdBinary = "argocd"

func newArgocdCommand(ctx context.Context, args []string) *exec.Cmd {
	command := exec.CommandContext(ctx, argocdBinary, args...)
	command.Env = slices.DeleteFunc(os.Environ(), overridesArgocdSession)
	return command
}

func overridesArgocdSession(entry string) bool {
	name, _, _ := strings.Cut(entry, "=")
	return name == "ARGOCD_AUTH_TOKEN" || name == "ARGOCD_SERVER"
}

type loginProcess struct {
	command *exec.Cmd
}

func (p *loginProcess) SetStdin(r io.Reader)  { p.command.Stdin = r }
func (p *loginProcess) SetStdout(w io.Writer) { p.command.Stdout = w }
func (p *loginProcess) SetStderr(w io.Writer) { p.command.Stderr = w }

func (p *loginProcess) Run() error {
	restoreTerminal := rememberTerminal(p.command.Stdin)
	err := p.command.Run()
	restoreTerminal()
	logArgocdResult(p.command, p.command.Args[1])
	if err != nil {
		p.waitForEnter()
	}
	return err
}

func rememberTerminal(input io.Reader) (restore func()) {
	terminal, isFile := input.(*os.File)
	if !isFile {
		return func() {}
	}
	state, err := term.GetState(int(terminal.Fd()))
	if err != nil {
		return func() {}
	}
	return func() { _ = term.Restore(int(terminal.Fd()), state) }
}

func logArgocdResult(command *exec.Cmd, subcommand string) {
	cblog.With("component", "login").Info("argocd ended",
		"command", subcommand, "exitCode", command.ProcessState.ExitCode())
}

func (p *loginProcess) waitForEnter() {
	_, _ = fmt.Fprint(p.command.Stdout, "\nLogin did not finish. Press Enter to return.")
	key := make([]byte, 1)
	for {
		n, err := p.command.Stdin.Read(key)
		if err != nil || (n > 0 && key[0] == '\n') {
			return
		}
	}
}
