//go:build !unix

package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
)

func (m *Model) openK9s(params K9sResourceParams) tea.Cmd {
	return func() tea.Msg {
		if m.program != nil {
			m.program.Send(pauseRenderingMsg{})
			_ = m.program.ReleaseTerminal()
		}
		defer func() {
			fmt.Print("\x1b[2J\x1b[H")
			time.Sleep(150 * time.Millisecond)
			if m.program != nil {
				_ = m.program.RestoreTerminal()
				m.program.Send(resumeRenderingMsg{})
			}
		}()

		k9sCmd := m.config.GetK9sCommand()
		if !inPath(k9sCmd) {
			cblog.With("component", "k9s").Error("k9s not found in PATH")
			return k9sDoneMsg{Err: fmt.Errorf("k9s not found in PATH")}
		}

		resourceAlias := params.Kind
		if alias, ok := k9sResourceMap[params.Kind]; ok {
			resourceAlias = alias
		} else {
			resourceAlias = strings.ToLower(params.Kind)
		}

		var args []string
		if params.Name != "" {
			args = []string{"-c", fmt.Sprintf("%s /%s", resourceAlias, params.Name)}
		} else {
			args = []string{"-c", resourceAlias}
		}
		if params.Namespace != "" {
			args = append(args, "-n", params.Namespace)
		}

		context := params.Context
		if cfgCtx := m.config.GetK9sContext(); cfgCtx != "" {
			context = cfgCtx
		}
		if context != "" {
			args = append(args, "--context", context)
		}

		cblog.With("component", "k9s").Info("Launching k9s", "args", args)

		c := exec.Command(k9sCmd, args...)
		c.Stdin = os.Stdin
		c.Stdout = os.Stdout
		c.Stderr = os.Stderr
		if err := c.Run(); err != nil {
			cblog.With("component", "k9s").Error("k9s exited with error", "err", err)
			return k9sDoneMsg{Err: err}
		}
		return k9sDoneMsg{Err: nil}
	}
}
