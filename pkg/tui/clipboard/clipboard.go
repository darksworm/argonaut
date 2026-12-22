package clipboard

import (
	"encoding/base64"
	"os/exec"
	"runtime"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
)

var (
	customCopyCmd string
	customCopyMu  sync.RWMutex
)

func SetCopyCommand(cmd string) {
	customCopyMu.Lock()
	defer customCopyMu.Unlock()
	customCopyCmd = cmd
}

func GetCopyCommand() string {
	customCopyMu.RLock()
	defer customCopyMu.RUnlock()
	return customCopyCmd
}

type CopyMsg struct {
	Success bool
	Text    string
	Method  string
}

func CopyCmd(text string) tea.Cmd {
	if text == "" {
		return func() tea.Msg {
			return CopyMsg{Success: false}
		}
	}

	if err := copyNative(text); err == nil {
		cblog.Info("Copied to clipboard via native method", "len", len(text))
		return func() tea.Msg {
			return CopyMsg{Success: true, Text: text, Method: "native"}
		}
	}

	cblog.Info("Native clipboard failed, trying OSC 52")
	encoded := base64.StdEncoding.EncodeToString([]byte(text))
	sequence := "\x1b]52;c;" + encoded + "\x07"
	return tea.Batch(
		tea.Printf("%s", sequence),
		func() tea.Msg {
			return CopyMsg{Success: true, Text: text, Method: "osc52"}
		},
	)
}

func CopyWithOSC52(text string) tea.Cmd {
	if text == "" {
		return nil
	}

	encoded := base64.StdEncoding.EncodeToString([]byte(text))
	sequence := "\x1b]52;c;" + encoded + "\x07"

	return tea.Printf("%s", sequence)
}

func copyNative(text string) error {
	if customCmd := GetCopyCommand(); customCmd != "" {
		return runCustomCopyCommand(customCmd, text)
	}

	cmd, err := detectCopyCommand()
	if err != nil {
		return err
	}
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

func runCustomCopyCommand(customCmd, text string) error {
	parts := strings.Fields(customCmd)
	if len(parts) == 0 {
		return exec.ErrNotFound
	}
	cmd := exec.Command(parts[0], parts[1:]...)
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

func detectCopyCommand() (*exec.Cmd, error) {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("pbcopy"), nil
	case "linux":
		return detectLinuxCopyCommand()
	default:
		return nil, exec.ErrNotFound
	}
}

func detectLinuxCopyCommand() (*exec.Cmd, error) {
	if _, err := exec.LookPath("xclip"); err == nil {
		return exec.Command("xclip", "-selection", "clipboard"), nil
	}
	if _, err := exec.LookPath("xsel"); err == nil {
		return exec.Command("xsel", "--clipboard", "--input"), nil
	}
	return nil, exec.ErrNotFound
}

func Copy(text string) CopyMsg {
	if text == "" {
		return CopyMsg{Success: false}
	}
	if err := copyNative(text); err == nil {
		return CopyMsg{Success: true, Text: text, Method: "native"}
	}
	return CopyMsg{Success: false}
}
