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

// pagerDoneMsg signals that an external pager has closed
type pagerDoneMsg struct {
	Err  error
	Diff bool // the pager showed a diff (drives the delta tip)
}
type pauseRenderingMsg struct{}
type resumeRenderingMsg struct{}

// SetProgram stores the Bubble Tea program pointer for terminal hand-off
func (m *Model) SetProgram(p *tea.Program) { m.program = p }

// openTextPager releases the terminal and runs less -R with the given text
func (m *Model) openTextPager(title, text string) tea.Cmd {
	return func() tea.Msg {
		if m.program != nil {
			m.program.Send(pauseRenderingMsg{})
			_ = m.program.ReleaseTerminal()
		}
		defer func() {
			// Clear screen and restore terminal to Bubble Tea
			fmt.Print("\x1b[2J\x1b[H")
			time.Sleep(150 * time.Millisecond)
			if m.program != nil {
				_ = m.program.RestoreTerminal()
				m.program.Send(resumeRenderingMsg{})
			}
		}()

		// Use less -R for everything (handles ANSI codes properly)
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

// openDiffPager is openTextPager for diffs: its pagerDoneMsg says it was a
// diff, so the delta tip can follow it.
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

// openInteractiveDiffViewer replaces the terminal with an interactive diff tool
// configured via ARGONAUT_DIFF_VIEWER. The command may include {left} and {right}
// placeholders for file paths.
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

// runDiffFormatterWithTitle runs a diff formatter with optional resource name for better headers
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

	// Post-process delta's output to clean up the header if we have a resource name
	if usingDelta && resourceName != "" {
		return rewriteDeltaHeader(string(out), resourceName), nil
	}

	return string(out), nil
}

// diffFormatterCommand returns the configured formatter command, or the
// delta command when none is configured and delta is on PATH; "" when
// there is neither.
func (m *Model) diffFormatterCommand(cols int) (cmdStr string, usingDelta bool) {
	if cmdStr = m.config.GetDiffFormatter(); cmdStr != "" {
		return cmdStr, false
	}
	if path, ok := findDelta(); ok {
		return defaultDeltaCommand(path, cols), true
	}
	return "", false
}

// newDiffFormatterProcess runs cmdStr in a login shell with diffText on
// stdin. cols 0 leaves COLUMNS as inherited.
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

// rewriteDeltaHeader replaces delta's temp-file-path header line with a clean
// "<resource>: Live ⟶ Desired" header, preserving surrounding ANSI codes.
func rewriteDeltaHeader(output, resourceName string) string {
	lines := strings.Split(output, "\n")
	for i, line := range lines {
		// Delta's header typically contains "Δ" and the file paths
		if strings.Contains(line, "Δ") && strings.Contains(line, os.TempDir()) {
			lines[i] = cleanDeltaHeader(line, resourceName)
			break
		}
	}

	return strings.Join(lines, "\n")
}

// cleanDeltaHeader turns one delta header line into
// "Δ <resource>: Live ⟶ Desired", keeping the colour codes before "Δ" and
// a reset at the end.
func cleanDeltaHeader(line, resourceName string) string {
	// Delta typically uses color codes at the start and resets at the end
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

// findDelta returns the absolute path of the delta on PATH. The formatter
// runs that path, because the login shell it runs in (sh -lc) may reset PATH
// (Debian's /etc/profile does) and drop the directory delta was found in.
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

// defaultDeltaCommand is the formatter command used when delta is found and
// no formatter is configured. cols 0 leaves the width to delta.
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

// k9sResourceMap maps Kubernetes resource kinds to k9s resource aliases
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

// k9sDoneMsg signals that k9s has exited
type k9sDoneMsg struct{ Err error }
