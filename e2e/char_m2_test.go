//go:build e2e && unix

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/creack/pty"
	"golang.org/x/term"
)

const m2DemoApp = `{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}`

const m2DeployNode = `{"kind":"Deployment","name":"demo-deploy","namespace":"default","version":"v1","group":"apps","uid":"dep-1","status":"Synced"}`

const m2Launch = `INFO Launching k9s sandboxed component=k9s args="[-c deploy /demo-deploy -n default --context cluster-a]"`

var m2LogStamp = regexp.MustCompile(`^\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2} `)

var m2OpenK9sLogs = []string{
	"Launching k9s sandboxed",
	"k9s not found in PATH",
	"Failed to start k9s PTY",
	"Failed to set raw mode",
	"Failed to create cancel pipe",
	"k9s exited",
}

type m2Opts struct {
	nodes       string
	extraConfig string
	k9s         func(t *testing.T, ws string) string
	kube        func(t *testing.T, ws string) string
	stdinNull   bool
}

type m2Session struct {
	t  *testing.T
	tf *TUITestFramework
	ws string
}

func m2Server(t *testing.T, nodes string) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("{}"))
	})
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse("["+m2DemoApp+"]", "1000")))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":"e2e"}`))
	})
	mux.HandleFunc("/api/v1/applications/demo/resource-tree", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"nodes":[` + nodes + "]}"))
	})
	mux.HandleFunc("/api/v1/stream/applications", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if shouldSendEvent(r, "demo") {
			_, _ = w.Write([]byte(sseEvent(`{"result":{"type":"MODIFIED","application":` + m2DemoApp + "}}")))
		}
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

func m2CoverEnv(tf *TUITestFramework, env []string) []string {
	bin := os.Getenv("ARGONAUT_COVER_BIN")
	dir := os.Getenv("ARGONAUT_COVER_DIR")
	if bin == "" || dir == "" {
		return env
	}
	tf.binOverride = bin
	return append(env, "GOCOVERDIR="+dir)
}

func m2Start(t *testing.T, opts m2Opts) *m2Session {
	t.Helper()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	if opts.nodes == "" {
		opts.nodes = m2DeployNode
	}
	url := m2Server(t, opts.nodes)
	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfig(cfgPath, url); err != nil {
		t.Fatalf("write config: %v", err)
	}
	tf.extraConfig = opts.extraConfig
	s := &m2Session{t: t, tf: tf, ws: tf.workspace}
	tmp := filepath.Join(s.ws, "tmp")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatalf("tmp dir: %v", err)
	}
	env := []string{
		"ARGONAUT_K9S_COMMAND=" + opts.k9s(t, s.ws),
		"KUBECONFIG=" + opts.kube(t, s.ws),
		"TMPDIR=" + tmp,
		"ARGONAUT_LOG_LEVEL=DEBUG",
	}
	env = m2CoverEnv(tf, env)
	if opts.stdinNull {
		tf.binOverride = m2NullStdinWrapper(t, s.ws, tf.binOverride)
	}
	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}, env...); err != nil {
		t.Fatalf("start app: %v", err)
	}
	s.openTree()
	return s
}

func m2NullStdinWrapper(t *testing.T, ws, bin string) string {
	t.Helper()
	if bin == "" {
		bin = binPath
	}
	path := filepath.Join(ws, "m2-null-stdin")
	body := fmt.Sprintf("#!/bin/sh\nexec %q \"$@\" < /dev/null\n", bin)
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatalf("write wrapper: %v", err)
	}
	return path
}

func m2ZombieChildren(pid int) int {
	tasks, _ := filepath.Glob(fmt.Sprintf("/proc/%d/task/*/children", pid))
	zombies := 0
	for _, task := range tasks {
		data, _ := os.ReadFile(task)
		for _, child := range strings.Fields(string(data)) {
			stat, _ := os.ReadFile("/proc/" + child + "/stat")
			if fields := strings.Fields(string(stat)); len(fields) > 2 && fields[2] == "Z" {
				zombies++
			}
		}
	}
	return zombies
}

func (s *m2Session) wantOneZombieChildInProc() {
	s.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for m2ZombieChildren(s.tf.cmd.Process.Pid) != 1 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if n := m2ZombieChildren(s.tf.cmd.Process.Pid); n != 1 {
		s.t.Fatalf("want the started k9s left unwaited (1 zombie child), got %d", n)
	}
}

func (s *m2Session) openTree() {
	s.t.Helper()
	if !s.tf.WaitForPlain("cluster-a", 10*time.Second) {
		s.t.Fatalf("clusters not visible:\n%s", s.tf.Screen())
	}
	if err := s.tf.OpenCommand(); err != nil {
		s.t.Fatalf("open command: %v", err)
	}
	_ = s.tf.Send("resources demo")
	_ = s.tf.Enter()
	if !s.tf.WaitForScreen("Application [demo]", 10*time.Second) {
		s.t.Fatalf("tree view not loaded:\n%s", s.tf.Screen())
	}
}

func m2SingleContext(name string) func(t *testing.T, ws string) string {
	return func(t *testing.T, ws string) string {
		return setupSingleContextKubeconfig(t, ws, name)
	}
}

func m2TwoContexts(t *testing.T, ws string) string {
	return setupMultipleContextsKubeconfigNoCurrent(t, ws, []string{"mgmt-cluster", "workload-cluster"})
}

func m2NoKubeconfig(t *testing.T, ws string) string {
	return filepath.Join(ws, "no-such-kubeconfig")
}

func m2Fixed(path string) func(t *testing.T, ws string) string {
	return func(t *testing.T, ws string) string { return path }
}

func m2Script(content string) func(t *testing.T, ws string) string {
	return func(t *testing.T, ws string) string {
		t.Helper()
		dir := filepath.Join(ws, "bin")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("bin dir: %v", err)
		}
		path := filepath.Join(dir, "m2-k9s")
		body := strings.ReplaceAll(content, "ARGS", fmt.Sprintf("%q", filepath.Join(ws, "m2_args.txt")))
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatalf("write mock k9s: %v", err)
		}
		return path
	}
}

func m2QuickK9s(code int) func(t *testing.T, ws string) string {
	return m2Script(fmt.Sprintf(`#!/bin/sh
printf '%%s' "$*" > ARGS
printf '\033[2J\033[H'
printf 'M2 mock k9s %%s\n' "$(stty size)"
exit %d
`, code))
}

const m2LingeringK9s = `#!/usr/bin/env bash
printf '%s' "$*" > ARGS
printf '\033[2J\033[H'
last=$(stty size)
printf 'M2 mock k9s %s\n' "$last"
while :; do
	now=$(stty size)
	if [ "$now" != "$last" ]; then
		printf '\033[HM2 size %s\n' "$now"
		last=$now
	fi
	if read -t 0 && IFS= read -r line; then
		printf '\033[HM2 got [%s] at %s\n' "$line" "$now"
		if [ "$line" = q ]; then
			exit 0
		fi
	else
		sleep 0.05
	fi
done
`

func m2StatusBar(rows, cols int) string {
	pad := cols - 15 - 13
	if pad < 1 {
		pad = 1
	}
	return fmt.Sprintf("\x1b7\x1b[%d;1H\x1b[2K\x1b[48;5;31;97m Argonaut » k9s%s:q to return \x1b[0m\x1b8", rows, strings.Repeat(" ", pad))
}

func m2LaunchFrame(rows, cols int, mockLine string) string {
	bar := m2StatusBar(rows, cols)
	return "\x1b[2J\x1b[H" + bar + "\x1b[2J" + bar + bar + "\x1b[H" + mockLine + "\r\n"
}

func (s *m2Session) waitRawAfter(from int, want string) int {
	s.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if i := strings.Index(s.tf.Snapshot()[from:], want); i >= 0 {
			return from + i + len(want)
		}
		time.Sleep(25 * time.Millisecond)
	}
	s.t.Fatalf("raw output after %d never held %q\nraw tail: %q", from, want, m2Tail(s.tf.Snapshot()))
	return -1
}

func m2Tail(raw string) string {
	if len(raw) > 3000 {
		return raw[len(raw)-3000:]
	}
	return raw
}

func (s *m2Session) waitBack(from int) {
	s.t.Helper()
	s.waitRawAfter(from, "\r\n\x1b[2J\x1b[H")
	if !s.tf.WaitForScreen("Application [demo]", 10*time.Second) {
		s.t.Fatalf("app did not redraw after k9s:\n%s", s.tf.Screen())
	}
}

func (s *m2Session) args() string {
	s.t.Helper()
	data, err := os.ReadFile(filepath.Join(s.ws, "m2_args.txt"))
	if err != nil {
		s.t.Fatalf("mock k9s args: %v", err)
	}
	return string(data)
}

func (s *m2Session) openK9sLog() []string {
	s.t.Helper()
	files, _ := filepath.Glob(filepath.Join(s.ws, "tmp", "a9s-*.log"))
	if len(files) != 1 {
		s.t.Fatalf("want 1 log file, got %v", files)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		s.t.Fatalf("read log: %v", err)
	}
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		if m2IsOpenK9sLog(line) {
			out = append(out, strings.ReplaceAll(m2LogStamp.ReplaceAllString(line, ""), s.ws, "<ws>"))
		}
	}
	return out
}

func m2IsOpenK9sLog(line string) bool {
	for _, msg := range m2OpenK9sLogs {
		if strings.Contains(line, " "+msg+" ") {
			return true
		}
	}
	return false
}

func (s *m2Session) wantLog(want ...string) {
	s.t.Helper()
	got := s.openK9sLog()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		s.t.Fatalf("openK9s log lines:\n got: %q\nwant: %q", got, want)
	}
}

func (s *m2Session) quit() {
	s.t.Helper()
	from := len(s.tf.Snapshot())
	_ = s.tf.Send(":")
	if !s.tf.WaitForScreen("│ > ", 10*time.Second) {
		s.t.Fatalf("command bar not open after k9s:\n%s", s.tf.Screen())
	}
	s.waitRawAfter(from, "> ")
	_ = s.tf.Send("q")
	_ = s.tf.Enter()
	done := make(chan error, 1)
	go func() { done <- s.tf.cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			s.t.Fatalf("app exit: %v", err)
		}
	case <-time.After(10 * time.Second):
		s.t.Fatalf("app did not exit after :q:\n%s", s.tf.Screen())
	}
	s.wantTerminalRestored()
}

func (s *m2Session) wantTerminalRestored() {
	s.t.Helper()
	ref, refTTY, err := pty.Open()
	if err != nil {
		s.t.Fatalf("reference pty: %v", err)
	}
	defer ref.Close()
	defer refTTY.Close()
	want, err := term.GetState(int(refTTY.Fd()))
	if err != nil {
		s.t.Fatalf("reference termios: %v", err)
	}
	got, err := term.GetState(int(s.tf.tty.Fd()))
	if err != nil {
		s.t.Fatalf("app termios: %v", err)
	}
	if !reflect.DeepEqual(want, got) {
		s.t.Fatalf("terminal mode after exit differs from a fresh terminal:\n got: %+v\nwant: %+v", got, want)
	}
}

func (s *m2Session) resize(rows, cols int) {
	ws := struct{ Row, Col, X, Y uint16 }{uint16(rows), uint16(cols), 0, 0}
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, s.tf.pty.Fd(), uintptr(syscall.TIOCSWINSZ), uintptr(unsafe.Pointer(&ws)))
	if errno != 0 {
		s.t.Fatalf("resize: %v", errno)
	}
}

func (s *m2Session) resizeAndSignal(rows, cols int) {
	s.resize(rows, cols)
	if err := s.tf.cmd.Process.Signal(syscall.SIGWINCH); err != nil {
		s.t.Fatalf("SIGWINCH: %v", err)
	}
}

func (s *m2Session) restoreFullSize(from int) {
	s.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		s.resizeAndSignal(40, 120)
		if strings.Contains(ansiRe.ReplaceAllString(s.tf.Snapshot()[from:], ""), "Application [demo]") {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	s.t.Fatalf("app did not redraw at 40x120:\n%s", s.tf.Screen())
}

func m2PauseForNegativeCheck() {
	time.Sleep(300 * time.Millisecond)
}

func TestChar_M2_ResourceWithMatchingContext(t *testing.T) {
	t.Parallel()
	s := m2Start(t, m2Opts{k9s: m2QuickK9s(0), kube: m2SingleContext("cluster-a")})
	from := len(s.tf.Snapshot())
	_ = s.tf.Send("jK")
	s.waitRawAfter(from, m2LaunchFrame(40, 120, "M2 mock k9s 39 120")+"\x1b[2J\x1b[H")
	s.waitBack(from)
	if got := s.args(); got != "-c deploy /demo-deploy -n default --context cluster-a" {
		t.Fatalf("args: %q", got)
	}
	s.quit()
	s.wantLog(m2Launch)
}

func TestChar_M2_ApplicationFromContextPicker(t *testing.T) {
	t.Parallel()
	s := m2Start(t, m2Opts{k9s: m2QuickK9s(0), kube: m2TwoContexts})
	_ = s.tf.Send("K")
	if !s.tf.WaitForScreen("Select Kubernetes Context", 10*time.Second) {
		t.Fatalf("context picker not shown:\n%s", s.tf.Screen())
	}
	from := len(s.tf.Snapshot())
	_ = s.tf.Send("j")
	_ = s.tf.Enter()
	s.waitRawAfter(from, m2LaunchFrame(40, 120, "M2 mock k9s 39 120")+"\x1b[2J\x1b[H")
	s.waitBack(from)
	if got := s.args(); got != "-c applications.argoproj.io /demo -n argocd --context workload-cluster" {
		t.Fatalf("args: %q", got)
	}
	s.quit()
	s.wantLog(`INFO Launching k9s sandboxed component=k9s args="[-c applications.argoproj.io /demo -n argocd --context workload-cluster]"`)
}

func TestChar_M2_ClusterScopedKindWithoutContext(t *testing.T) {
	t.Parallel()
	node := `{"kind":"WidgetThing","name":"w1","namespace":"","version":"v1","group":"example.io","uid":"w-1","status":"Synced"}`
	s := m2Start(t, m2Opts{nodes: node, k9s: m2QuickK9s(0), kube: m2NoKubeconfig})
	from := len(s.tf.Snapshot())
	_ = s.tf.Send("jK")
	s.waitRawAfter(from, m2LaunchFrame(40, 120, "M2 mock k9s 39 120")+"\x1b[2J\x1b[H")
	s.waitBack(from)
	if got := s.args(); got != "-c widgetthing /w1" {
		t.Fatalf("args: %q", got)
	}
	s.quit()
	s.wantLog(`INFO Launching k9s sandboxed component=k9s args="[-c widgetthing /w1]"`)
}

func TestChar_M2_ConfigContextAndNoName(t *testing.T) {
	t.Parallel()
	node := `{"kind":"Deployment","name":"","namespace":"default","version":"v1","group":"apps","uid":"dep-0","status":"Synced"}`
	s := m2Start(t, m2Opts{
		nodes:       node,
		extraConfig: "[k9s]\ncontext = \"override-ctx\"",
		k9s:         m2QuickK9s(0),
		kube:        m2SingleContext("cluster-a"),
	})
	from := len(s.tf.Snapshot())
	_ = s.tf.Send("jK")
	s.waitRawAfter(from, m2LaunchFrame(40, 120, "M2 mock k9s 39 120")+"\x1b[2J\x1b[H")
	s.waitBack(from)
	if got := s.args(); got != "-c deploy -n default --context override-ctx" {
		t.Fatalf("args: %q", got)
	}
	s.quit()
	s.wantLog(`INFO Launching k9s sandboxed component=k9s args="[-c deploy -n default --context override-ctx]"`)
}

func TestChar_M2_K9sMissing(t *testing.T) {
	t.Parallel()
	s := m2Start(t, m2Opts{k9s: m2Fixed("/nonexistent/m2-k9s"), kube: m2SingleContext("cluster-a")})
	_ = s.tf.Send("jK")
	if !s.tf.WaitForScreen("k9s Error", 10*time.Second) {
		t.Fatalf("error modal not shown:\n%s", s.tf.Screen())
	}
	if !s.tf.WaitForScreen("k9s not found in PATH", 10*time.Second) {
		t.Fatalf("error text not shown:\n%s", s.tf.Screen())
	}
	_ = s.tf.Enter()
	if !s.tf.WaitForScreen("Application [demo]", 10*time.Second) {
		t.Fatalf("tree not back after the modal:\n%s", s.tf.Screen())
	}
	s.quit()
	s.wantLog("ERRO k9s not found in PATH component=k9s")
}

func TestChar_M2_K9sFailsToStart(t *testing.T) {
	t.Parallel()
	s := m2Start(t, m2Opts{k9s: m2Script("#!/nonexistent/m2-interpreter\n"), kube: m2SingleContext("cluster-a")})
	_ = s.tf.Send("jK")
	if !s.tf.WaitForScreen("k9s Error", 10*time.Second) {
		t.Fatalf("error modal not shown:\n%s", s.tf.Screen())
	}
	if !s.tf.WaitForScreen("no such file or directory", 10*time.Second) {
		t.Fatalf("error text not shown:\n%s", s.tf.Screen())
	}
	_ = s.tf.Enter()
	if !s.tf.WaitForScreen("Application [demo]", 10*time.Second) {
		t.Fatalf("tree not back after the modal:\n%s", s.tf.Screen())
	}
	s.quit()
	s.wantLog(m2Launch, `ERRO Failed to start k9s PTY component=k9s err="fork/exec <ws>/bin/m2-k9s: no such file or directory"`)
}

func TestChar_M2_K9sExitsWithError(t *testing.T) {
	t.Parallel()
	s := m2Start(t, m2Opts{k9s: m2QuickK9s(3), kube: m2SingleContext("cluster-a")})
	from := len(s.tf.Snapshot())
	_ = s.tf.Send("jK")
	s.waitRawAfter(from, m2LaunchFrame(40, 120, "M2 mock k9s 39 120")+"\x1b[2J\x1b[H")
	s.waitBack(from)
	if strings.Contains(s.tf.Screen(), "k9s Error") {
		t.Fatalf("exit status shown as an error:\n%s", s.tf.Screen())
	}
	s.quit()
	s.wantLog(m2Launch, `DEBU k9s exited component=k9s err="exit status 3"`)
}

func TestChar_M2_ResizeWhileRunningThenQuitWithKey(t *testing.T) {
	t.Parallel()
	s := m2Start(t, m2Opts{k9s: m2Script(m2LingeringK9s), kube: m2SingleContext("cluster-a")})
	from := len(s.tf.Snapshot())
	_ = s.tf.Send("jK")
	at := s.waitRawAfter(from, m2LaunchFrame(40, 120, "M2 mock k9s 39 120"))
	s.resizeAndSignal(30, 100)
	at = s.waitRawAfter(at, m2StatusBar(30, 100)+"\x1b[HM2 size 29 100\r\n")
	s.resizeAndSignal(2, 100)
	m2PauseForNegativeCheck()
	_ = s.tf.Send("a\r")
	at = s.waitRawAfter(at, "a\r\n"+m2StatusBar(30, 100)+"\x1b[HM2 got [a] at 29 100\r\n")
	s.resizeAndSignal(30, 9)
	m2PauseForNegativeCheck()
	_ = s.tf.Send("b\r")
	at = s.waitRawAfter(at, "b\r\n"+m2StatusBar(30, 100)+"\x1b[HM2 got [b] at 29 100\r\n")
	s.resizeAndSignal(3, 10)
	at = s.waitRawAfter(at, m2StatusBar(3, 10)+"\x1b[HM2 size 2 10\r\n")
	_ = s.tf.Send("q\r")
	at = s.waitRawAfter(at, "q\r\n"+m2StatusBar(3, 10)+"\x1b[HM2 got [q] at 2 10\r\n\x1b[2J\x1b[H")
	s.restoreFullSize(at)
	if got := s.args(); got != "-c deploy /demo-deploy -n default --context cluster-a" {
		t.Fatalf("args: %q", got)
	}
	s.quit()
	s.wantLog(m2Launch)
}

func TestChar_M2_TinyTerminalAtLaunch(t *testing.T) {
	t.Parallel()
	s := m2Start(t, m2Opts{k9s: m2QuickK9s(0), kube: m2SingleContext("cluster-a")})
	_ = s.tf.Send("j")
	if !s.tf.WaitForScreen("Ready • 2/2", 10*time.Second) {
		t.Fatalf("cursor not on the Deployment:\n%s", s.tf.Screen())
	}
	cases := []struct {
		rows, cols, barRows, barCols int
		mock                         string
	}{
		{2, 100, 24, 100, "M2 mock k9s 23 100"},
		{30, 9, 30, 80, "M2 mock k9s 29 80"},
		{3, 10, 3, 10, "M2 mock k9s 2 10"},
	}
	for _, c := range cases {
		from := len(s.tf.Snapshot())
		s.resize(c.rows, c.cols)
		_ = s.tf.Send("K")
		at := s.waitRawAfter(from, m2LaunchFrame(c.barRows, c.barCols, c.mock)+"\x1b[2J\x1b[H")
		s.restoreFullSize(at)
	}
	s.quit()
	s.wantLog(m2Launch, m2Launch, m2Launch)
}

func TestChar_M2_StdinNotATerminal(t *testing.T) {
	t.Parallel()
	s := m2Start(t, m2Opts{k9s: m2QuickK9s(0), kube: m2SingleContext("cluster-a"), stdinNull: true})
	_ = s.tf.Send("jK")
	if !s.tf.WaitForScreen("k9s Error", 10*time.Second) {
		t.Fatalf("error modal not shown:\n%s", s.tf.Screen())
	}
	if !s.tf.WaitForScreen("inappropriate ioctl for device", 10*time.Second) {
		t.Fatalf("error text not shown:\n%s", s.tf.Screen())
	}
	if got := s.args(); got != "-c deploy /demo-deploy -n default --context cluster-a" {
		t.Fatalf("args: %q", got)
	}
	if runtime.GOOS == "linux" {
		s.wantOneZombieChildInProc()
	}
	_ = s.tf.Enter()
	if !s.tf.WaitForScreen("Application [demo]", 10*time.Second) {
		t.Fatalf("tree not back after the modal:\n%s", s.tf.Screen())
	}
	s.quit()
	s.wantLog(m2Launch, `ERRO Failed to set raw mode component=k9s err="inappropriate ioctl for device"`)
}
