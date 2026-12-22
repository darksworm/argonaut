//go:build unix

package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
	"unsafe"

	tea "charm.land/bubbletea/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/creack/pty"
	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

func (m *Model) openK9s(params K9sResourceParams) tea.Cmd {
	return func() tea.Msg {
		m.releaseTerminalForK9s()
		defer m.restoreTerminalAfterK9s()

		k9sCmd := m.config.GetK9sCommand()
		if !inPath(k9sCmd) {
			cblog.With("component", "k9s").Error("k9s not found in PATH")
			return k9sDoneMsg{Err: fmt.Errorf("k9s not found in PATH")}
		}

		args := m.k9sLaunchArgs(params)
		cblog.With("component", "k9s").Info("Launching k9s sandboxed", "args", args)

		return runK9sInPTY(k9sCmd, args, params)
	}
}

func (m *Model) releaseTerminalForK9s() {
	if m.program != nil {
		m.program.Send(pauseRenderingMsg{})
		_ = m.program.ReleaseTerminal()
	}
}

func (m *Model) restoreTerminalAfterK9s() {
	fmt.Print("\x1b[2J\x1b[H")
	time.Sleep(150 * time.Millisecond)
	if m.program != nil {
		_ = m.program.RestoreTerminal()
		m.program.Send(resumeRenderingMsg{})
	}
}

func (m *Model) k9sLaunchArgs(params K9sResourceParams) []string {
	args := k9sResourceFilterArgs(params)
	if params.Namespace != "" {
		args = append(args, "-n", params.Namespace)
	}

	context := m.k9sContextWithConfigOverride(params)
	if context != "" {
		args = append(args, "--context", context)
	}
	return args
}

func k9sResourceFilterArgs(params K9sResourceParams) []string {
	resourceAlias := k9sResourceAlias(params.Kind)
	if params.Name != "" {
		return []string{"-c", fmt.Sprintf("%s /%s", resourceAlias, params.Name)}
	}
	return []string{"-c", resourceAlias}
}

func k9sResourceAlias(kind string) string {
	if alias, ok := k9sResourceMap[kind]; ok {
		return alias
	}
	return strings.ToLower(kind)
}

func (m *Model) k9sContextWithConfigOverride(params K9sResourceParams) string {
	if cfgCtx := m.config.GetK9sContext(); cfgCtx != "" {
		return cfgCtx
	}
	return params.Context
}

type k9sScreenSize struct {
	mu   sync.Mutex
	rows int
	cols int
}

type k9sSession struct {
	cmd       *exec.Cmd
	ptmx      *os.File
	size      *k9sScreenSize
	params    K9sResourceParams
	startRows int
	startCols int
}

func runK9sInPTY(k9sCmd string, args []string, params K9sResourceParams) tea.Msg {
	rows, cols := k9sTerminalSize()
	cmd := exec.Command(k9sCmd, args...)
	ptmx, err := startK9sPTY(cmd, rows, cols)
	if err != nil {
		cblog.With("component", "k9s").Error("Failed to start k9s PTY", "err", err)
		return k9sDoneMsg{Err: err}
	}
	size := &k9sScreenSize{rows: rows, cols: cols}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGWINCH)
	defer signal.Stop(sigCh)
	defer close(sigCh)

	go watchK9sResize(sigCh, ptmx, size)

	return relayK9sSession(&k9sSession{cmd: cmd, ptmx: ptmx, size: size, params: params, startRows: rows, startCols: cols})
}

func k9sTerminalSize() (int, int) {
	rows, cols := getTerminalSize()
	if rows < 3 {
		rows = 24
	}
	if cols < 10 {
		cols = 80
	}
	return rows, cols
}

func startK9sPTY(cmd *exec.Cmd, rows, cols int) (*os.File, error) {
	k9sRows := rows - 1

	cmd.Env = os.Environ()
	return pty.StartWithSize(cmd, &pty.Winsize{
		Rows: uint16(k9sRows),
		Cols: uint16(cols),
	})
}

func watchK9sResize(sigCh chan os.Signal, ptmx *os.File, size *k9sScreenSize) {
	for range sigCh {
		newRows, newCols := getTerminalSize()
		if newRows >= 3 && newCols >= 10 {
			size.mu.Lock()
			size.rows = newRows
			size.cols = newCols
			size.mu.Unlock()

			k9sRows := newRows - 1
			_ = pty.Setsize(ptmx, &pty.Winsize{
				Rows: uint16(k9sRows),
				Cols: uint16(newCols),
			})
		}
	}
}

func relayK9sSession(s *k9sSession) tea.Msg {
	oldState, err := makeRaw(int(os.Stdin.Fd()))
	if err != nil {
		cblog.With("component", "k9s").Error("Failed to set raw mode", "err", err)
		return k9sDoneMsg{Err: err}
	}
	defer restoreTerminal(int(os.Stdin.Fd()), oldState)

	drawK9sFirstFrame(s)

	cancelW, stdinDone, err := startK9sStdinForwarder(s.ptmx)
	if err != nil {
		cblog.With("component", "k9s").Error("Failed to create cancel pipe", "err", err)
		s.ptmx.Close()
		return k9sDoneMsg{Err: fmt.Errorf("failed to create cancel pipe: %w", err)}
	}

	return finishK9sSession(s, cancelW, stdinDone)
}

func drawK9sFirstFrame(s *k9sSession) {
	fmt.Print("\x1b[2J\x1b[H")
	drawStatusBarBottom(s.startRows, s.startCols, s.params)
}

func startK9sStdinForwarder(ptmx *os.File) (*os.File, chan struct{}, error) {
	// why: select() with a cancel pipe stops the forwarder and leaves stdin alone.
	// SetNonblock changes the file description that stdin shares with other processes,
	// and SetReadDeadline does not work on dup'd terminal fds on macOS.
	cancelR, cancelW, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}

	stdinDone := make(chan struct{})
	go forwardStdinToK9s(ptmx, cancelR, stdinDone)
	return cancelW, stdinDone, nil
}

func forwardStdinToK9s(ptmx, cancelR *os.File, stdinDone chan struct{}) {
	defer close(stdinDone)
	defer cancelR.Close()
	stdinFd := int(os.Stdin.Fd())
	cancelFd := int(cancelR.Fd())
	buf := make([]byte, 1024)
	for {
		rfds, err := selectK9sInput(stdinFd, cancelFd)
		if err == syscall.EINTR {
			continue
		}
		if err != nil || rfds.IsSet(cancelFd) {
			return
		}
		if rfds.IsSet(stdinFd) && !copyK9sKeystrokes(stdinFd, ptmx, buf) {
			return
		}
	}
}

func selectK9sInput(stdinFd, cancelFd int) (*unix.FdSet, error) {
	rfds := &unix.FdSet{}
	rfds.Set(stdinFd)
	rfds.Set(cancelFd)
	maxFd := stdinFd
	if cancelFd > maxFd {
		maxFd = cancelFd
	}
	_, err := unix.Select(maxFd+1, rfds, nil, nil, nil)
	return rfds, err
}

func copyK9sKeystrokes(stdinFd int, ptmx *os.File, buf []byte) bool {
	n, err := syscall.Read(stdinFd, buf)
	if err != nil || n <= 0 {
		return false
	}
	_, err = ptmx.Write(buf[:n])
	return err == nil
}

func finishK9sSession(s *k9sSession, cancelW *os.File, stdinDone chan struct{}) tea.Msg {
	processK9sOutputWithStatusBar(s.ptmx, &s.size.mu, &s.size.rows, &s.size.cols, s.params)

	waitK9sExit(s.cmd)

	s.ptmx.Close()
	cancelW.Close()
	<-stdinDone

	return k9sDoneMsg{Err: nil}
}

func waitK9sExit(cmd *exec.Cmd) {
	if err := cmd.Wait(); err != nil {
		cblog.With("component", "k9s").Debug("k9s exited", "err", err)
	}
}

func processK9sOutputWithStatusBar(ptmx *os.File, sizeMu *sync.Mutex, rows, cols *int, params K9sResourceParams) {
	buf := make([]byte, 32*1024)

	for {
		n, err := ptmx.Read(buf)
		if n > 0 {
			data := buf[:n]

			sizeMu.Lock()
			r, c := *rows, *cols
			sizeMu.Unlock()

			output := injectStatusBarAtFrameBoundaries(data, r, c, params)

			os.Stdout.Write(output)
		}
		if err != nil {
			break
		}
	}
}

func injectStatusBarAtFrameBoundaries(data []byte, rows, cols int, params K9sResourceParams) []byte {
	statusBar := buildStatusBarSequence(rows, cols, params)

	clearScreen := []byte("\x1b[2J")
	cursorHome := []byte("\x1b[H")
	cursorHomeExplicit := []byte("\x1b[;H")
	cursorHome11 := []byte("\x1b[1;1H")

	injector := &k9sFrameInjector{
		statusBar:   statusBar,
		clearScreen: clearScreen,
		cursorHomes: [][]byte{cursorHome11, cursorHomeExplicit, cursorHome},
	}
	for i := 0; i < len(data); {
		i += injector.injectAt(data[i:])
	}

	return injector.result.Bytes()
}

type k9sFrameInjector struct {
	statusBar   []byte
	clearScreen []byte
	cursorHomes [][]byte
	result      bytes.Buffer
}

func (f *k9sFrameInjector) injectAt(rest []byte) int {
	if bytes.HasPrefix(rest, f.clearScreen) {
		f.result.Write(f.clearScreen)
		f.result.Write(f.statusBar)
		return len(f.clearScreen)
	}

	for _, pattern := range f.cursorHomes {
		if bytes.HasPrefix(rest, pattern) {
			f.result.Write(f.statusBar)
			f.result.Write(pattern)
			return len(pattern)
		}
	}

	f.result.WriteByte(rest[0])
	return 1
}

func buildStatusBarSequence(rows, cols int, params K9sResourceParams) []byte {
	var buf bytes.Buffer

	buf.WriteString("\x1b7")
	buf.WriteString(fmt.Sprintf("\x1b[%d;1H", rows))
	buf.WriteString("\x1b[2K")

	left := " Argonaut » k9s"
	right := ":q to return "

	padding := cols - utf8.RuneCountInString(left) - utf8.RuneCountInString(right)
	if padding < 1 {
		padding = 1
	}

	buf.WriteString("\x1b[48;5;31;97m")
	buf.WriteString(left)
	buf.WriteString(strings.Repeat(" ", padding))
	buf.WriteString(right)
	buf.WriteString("\x1b[0m")

	buf.WriteString("\x1b8")

	return buf.Bytes()
}

func drawStatusBarBottom(rows, cols int, params K9sResourceParams) {
	os.Stdout.Write(buildStatusBarSequence(rows, cols, params))
}

func getTerminalSize() (int, int) {
	ws := struct {
		Row uint16
		Col uint16
		X   uint16
		Y   uint16
	}{}

	_, _, _ = syscall.Syscall(
		syscall.SYS_IOCTL,
		os.Stdout.Fd(),
		uintptr(syscall.TIOCGWINSZ),
		uintptr(unsafe.Pointer(&ws)),
	)

	return int(ws.Row), int(ws.Col)
}

func makeRaw(fd int) (*term.State, error) {
	return term.MakeRaw(fd)
}

func restoreTerminal(fd int, state *term.State) {
	if state != nil {
		_ = term.Restore(fd, state)
	}
}
