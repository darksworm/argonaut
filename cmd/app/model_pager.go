package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
)

type pagerDoneMsg struct {
	Err  error
	Diff bool
}
type pauseRenderingMsg struct{}
type resumeRenderingMsg struct{}

func (m *Model) SetProgram(p *tea.Program) { m.program = p }

func (m *Model) openTextPager(title, text string) tea.Cmd {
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

		c := exec.Command("less", "-R")
		c.Stdin = strings.NewReader(text)
		c.Stdout = os.Stdout
		c.Stderr = os.Stderr
		if err := c.Run(); err != nil {
			cblog.With("component", "pager").Error("Failed to run less", "err", err)
			return pagerDoneMsg{Err: err}
		}
		return pagerDoneMsg{Err: nil}
	}
}

func (m *Model) openDiffPager(title, text string) tea.Cmd {
	pager := m.openTextPager(title, text)
	return func() tea.Msg {
		msg := pager()
		if done, ok := msg.(pagerDoneMsg); ok {
			done.Diff = true
			return done
		}
		return msg
	}
}

func (m *Model) openInteractiveDiffViewer(leftFile, rightFile, cmdStr string) tea.Msg {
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

	cmdStr = strings.ReplaceAll(cmdStr, "{left}", shellEscape(leftFile))
	cmdStr = strings.ReplaceAll(cmdStr, "{right}", shellEscape(rightFile))
	c := exec.Command("sh", "-lc", cmdStr)
	c.Stdin = os.Stdin
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	if err := c.Run(); err != nil {
		cblog.With("component", "diff").Error("interactive diff viewer failed", "err", err)
		return pagerDoneMsg{Err: err}
	}
	return pagerDoneMsg{Err: nil}
}

func (m *Model) runDiffFormatterWithTitle(diffText string, resourceName string) (string, error) {
	cols := 0
	if m.state != nil {
		cols = m.state.Terminal.Cols
	}
	cmdStr, usingDelta := m.diffFormatterCommand(cols)
	if cmdStr == "" {
		return diffText, nil
	}
	out, err := newDiffFormatterProcess(cmdStr, cols, diffText).CombinedOutput()
	if err != nil {
		return diffText, err
	}

	if usingDelta && resourceName != "" {
		return rewriteDeltaHeader(string(out), resourceName), nil
	}

	return string(out), nil
}

func (m *Model) diffFormatterCommand(cols int) (cmdStr string, usingDelta bool) {
	if cmdStr = m.config.GetDiffFormatter(); cmdStr != "" {
		return cmdStr, false
	}
	if path, ok := findDelta(); ok {
		return defaultDeltaCommand(path, cols), true
	}
	return "", false
}

func newDiffFormatterProcess(cmdStr string, cols int, diffText string) *exec.Cmd {
	c := exec.Command("sh", "-lc", cmdStr)
	if cols > 0 {
		c.Env = append(os.Environ(), fmt.Sprintf("COLUMNS=%d", cols), "DELTA_PAGER=cat")
	} else {
		c.Env = append(os.Environ(), "DELTA_PAGER=cat")
	}
	c.Stdin = strings.NewReader(diffText)
	return c
}

func rewriteDeltaHeader(output, resourceName string) string {
	lines := strings.Split(output, "\n")
	for i, line := range lines {
		if strings.Contains(line, "Δ") && strings.Contains(line, os.TempDir()) {
			lines[i] = cleanDeltaHeader(line, resourceName)
			break
		}
	}

	return strings.Join(lines, "\n")
}

func cleanDeltaHeader(line, resourceName string) string {
	ansiPrefix := ""
	if idx := strings.Index(line, "Δ"); idx > 0 {
		ansiPrefix = line[:idx]
	}
	ansiSuffix := ""
	if strings.HasSuffix(line, "\x1b[0m") || strings.HasSuffix(line, "[0m") {
		ansiSuffix = "\x1b[0m"
	}
	return fmt.Sprintf("%sΔ %s: Live ⟶ Desired%s", ansiPrefix, resourceName, ansiSuffix)
}

func findDelta() (string, bool) {
	path, err := exec.LookPath("delta")
	if err != nil {
		return "", false
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return path, true
}

func defaultDeltaCommand(deltaPath string, cols int) string {
	cmd := shellEscape(deltaPath) + " --side-by-side --line-numbers --navigate --paging=never"
	if cols > 0 {
		cmd += fmt.Sprintf(" --width=%d", cols)
	}
	return cmd
}

func inPath(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}
func shellEscape(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }

var k9sResourceMap = map[string]string{
	"Pod":                     "pod",
	"Deployment":              "deploy",
	"Service":                 "svc",
	"Ingress":                 "ing",
	"ConfigMap":               "cm",
	"Secret":                  "secret",
	"ReplicaSet":              "rs",
	"StatefulSet":             "sts",
	"DaemonSet":               "ds",
	"Job":                     "job",
	"CronJob":                 "cj",
	"PersistentVolumeClaim":   "pvc",
	"PersistentVolume":        "pv",
	"ServiceAccount":          "sa",
	"Namespace":               "ns",
	"Node":                    "node",
	"Event":                   "event",
	"Endpoints":               "ep",
	"HorizontalPodAutoscaler": "hpa",
	"NetworkPolicy":           "netpol",
	"Role":                    "role",
	"RoleBinding":             "rolebinding",
	"ClusterRole":             "clusterrole",
	"ClusterRoleBinding":      "clusterrolebinding",
	"Application":             "applications.argoproj.io",
}

type k9sDoneMsg struct{ Err error }
