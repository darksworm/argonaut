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

// openK9s runs k9s in a PTY with a status bar at the bottom showing Argonaut context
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
	defer close(sigCh) // Close channel to allow goroutine to exit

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
	// Reserve 1 row for our status bar at the bottom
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
	// Put stdin into raw mode so keystrokes are passed through immediately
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
	// Set up input forwarding from stdin to the PTY using
	// unix.Select with a cancellation pipe. This lets us unblock
	// the goroutine deterministically after k9s exits without
	// modifying fd flags (SetNonblock corrupts the shared file
	// description) or relying on Go's poller (SetReadDeadline
	// doesn't work on dup'd terminal fds on macOS).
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

	// Close the cancel pipe to unblock the goroutine's select(),
	// then wait for it to exit deterministically.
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

// processK9sOutputWithStatusBar reads k9s output and injects status bar at frame boundaries
func processK9sOutputWithStatusBar(ptmx *os.File, sizeMu *sync.Mutex, rows, cols *int, params K9sResourceParams) {
	buf := make([]byte, 32*1024)

	for {
		n, err := ptmx.Read(buf)
		if n > 0 {
			data := buf[:n]

			// Get current terminal size
			sizeMu.Lock()
			r, c := *rows, *cols
			sizeMu.Unlock()

			// Look for frame boundaries and inject status bar
			output := injectStatusBarAtFrameBoundaries(data, r, c, params)

			os.Stdout.Write(output)
		}
		if err != nil {
			break
		}
	}
}

// injectStatusBarAtFrameBoundaries finds frame boundary sequences and injects status bar after them
func injectStatusBarAtFrameBoundaries(data []byte, rows, cols int, params K9sResourceParams) []byte {
	statusBar := buildStatusBarSequence(rows, cols, params)

	// Patterns that indicate frame boundaries:
	// ESC[2J - clear entire screen (clears our status bar too!)
	// ESC[H - cursor home
	// ESC[;H - cursor home (explicit form)
	// ESC[1;1H - cursor to row 1, col 1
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

	// Check for cursor home patterns - inject status bar BEFORE them (end of previous frame)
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

// buildStatusBarSequence creates the ANSI sequence to draw the status bar on the last row
func buildStatusBarSequence(rows, cols int, params K9sResourceParams) []byte {
	var buf bytes.Buffer

	// Save cursor, move to last row, clear line
	buf.WriteString("\x1b7")                         // Save cursor
	buf.WriteString(fmt.Sprintf("\x1b[%d;1H", rows)) // Move to last row
	buf.WriteString("\x1b[2K")                       // Clear line

	// Build status bar content
	left := " Argonaut » k9s"
	right := ":q to return "

	// Calculate padding using rune count (» is multi-byte UTF-8)
	padding := cols - utf8.RuneCountInString(left) - utf8.RuneCountInString(right)
	if padding < 1 {
		padding = 1
	}

	// Draw with colors: blue background (#0087af = 256-color 31), white text
	buf.WriteString("\x1b[48;5;31;97m")
	buf.WriteString(left)
	buf.WriteString(strings.Repeat(" ", padding))
	buf.WriteString(right)
	buf.WriteString("\x1b[0m")

	// Restore cursor
	buf.WriteString("\x1b8")

	return buf.Bytes()
}

// drawStatusBarBottom draws the status bar on the last row of the terminal (for initial draw)
func drawStatusBarBottom(rows, cols int, params K9sResourceParams) {
	os.Stdout.Write(buildStatusBarSequence(rows, cols, params))
}

// getTerminalSize returns the current terminal rows and cols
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

// makeRaw puts the terminal into raw mode and returns the previous state
func makeRaw(fd int) (*term.State, error) {
	return term.MakeRaw(fd)
}

// restoreTerminal restores the terminal to a previous state
func restoreTerminal(fd int, state *term.State) {
	if state != nil {
		_ = term.Restore(fd, state)
	}
}
