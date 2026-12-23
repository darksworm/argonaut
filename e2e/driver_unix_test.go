//go:build e2e && unix

package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/creack/pty"
	"github.com/hinshun/vt10x"
)

const ringSize = 1 << 20

func mergeEnv(base, overrides []string) []string {
	idx := make(map[string]int, len(base)+len(overrides))
	out := make([]string, 0, len(base)+len(overrides))
	merge := func(kv string) {
		eq := strings.IndexByte(kv, '=')
		if eq < 0 {
			out = append(out, kv)
			return
		}
		key := kv[:eq]
		if i, ok := idx[key]; ok {
			out[i] = kv
			return
		}
		idx[key] = len(out)
		out = append(out, kv)
	}
	for _, kv := range base {
		merge(kv)
	}
	for _, kv := range overrides {
		merge(kv)
	}
	return out
}

var ansiRe = regexp.MustCompile(`(?:\x1b\[[0-9;?]*[ -/]*[@-~])|(?:\x1b\][^\x07]*\x07)|\r`)

type TUITestFramework struct {
	t   *testing.T
	pty *os.File
	tty *os.File
	cmd *exec.Cmd

	workspace string

	mu   sync.Mutex
	buf  []byte
	head int
	full bool

	vt     vt10x.Terminal
	vtRows int
	vtCols int

	extraConfig string

	skipArgonautConfig bool

	binOverride string

	requestTimeout string

	// deltaHint leaves the "install delta" tip on (it is off by default so
	// status-bar assertions do not depend on delta being installed)
	deltaHint bool

	ctrlCSendsASignal bool
}

func NewTUITest(t *testing.T) *TUITestFramework {
	t.Helper()
	return &TUITestFramework{t: t, buf: make([]byte, ringSize)}
}

func (tf *TUITestFramework) SetTerminalSize(rows, cols int) {
	tf.vtRows, tf.vtCols = rows, cols
}

func ensureBinary(t *testing.T) error {
	t.Helper()
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	p := binPath
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, p)
	}
	if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
		binPath = p
		return nil
	}
	cmd := exec.Command("go", "build", "-o", p, "./cmd/app")
	cmd.Dir = ".."
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("build failed: %v\n%s", err, string(out))
	}
	binPath = p
	return nil
}

func (tf *TUITestFramework) StopApp() {
	if tf.cmd != nil && tf.cmd.Process != nil {
		_ = tf.cmd.Process.Kill()
		_, _ = tf.cmd.Process.Wait()
	}
	if tf.pty != nil {
		_ = tf.pty.Close()
		tf.pty = nil
	}
	if tf.tty != nil {
		_ = tf.tty.Close()
		tf.tty = nil
	}
}

func (tf *TUITestFramework) Workspace() string {
	return tf.workspace
}

func (tf *TUITestFramework) SetupWorkspace() (string, error) {
	tf.t.Helper()
	dir := tf.t.TempDir()
	tf.workspace = dir

	killAppBeforeTempDirIsRemoved := func() {
		if tf.cmd != nil && tf.cmd.Process != nil {
			_ = tf.cmd.Process.Kill()
			_, _ = tf.cmd.Process.Wait()
		}
	}
	tf.t.Cleanup(killAppBeforeTempDirIsRemoved)
	cfgDir := filepath.Join(dir, ".config", "argocd")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		return "", err
	}

	argonautCfgDir := filepath.Join(dir, ".config", "argonaut")
	if err := os.MkdirAll(argonautCfgDir, 0o755); err != nil {
		return "", err
	}

	return filepath.Join(cfgDir, "config"), nil
}

func (tf *TUITestFramework) writeArgonautTestConfig(configPath string) error {
	if tf.skipArgonautConfig {
		return nil
	}

	clipboardFile := filepath.Join(tf.workspace, "clipboard.txt")

	testConfig := ""
	if tf.extraConfig != "" {
		testConfig += tf.extraConfig + "\n"
	}
	reqTimeout := tf.requestTimeout
	if reqTimeout == "" {
		reqTimeout = "2s"
	}
	testConfig += `[http_timeouts]
# Use lower timeout for E2E tests to speed them up
request_timeout = "` + reqTimeout + `"

[clipboard]
# Mock clipboard for tests - writes to file instead of system clipboard
copy_command = "tee ` + clipboardFile + `"

[updates]
# Disable the GitHub-API update check during e2e runs — it adds latency,
# paints "New version available" in the status bar, and contends for CPU.
check_enabled = false`

	if !tf.deltaHint {
		testConfig += `

[diff]
# Keep the "install delta" tip out of status-bar assertions; it depends on
# whether delta is installed on the machine running the tests.
delta_hint = false`
	}

	return os.WriteFile(configPath, []byte(testConfig), 0600)
}

func (tf *TUITestFramework) StartApp(extraEnv ...string) error {
	tf.t.Helper()
	if err := ensureBinary(tf.t); err != nil {
		return err
	}
	bin := binPath
	if tf.binOverride != "" {
		bin = tf.binOverride
	}
	tf.cmd = exec.Command(bin)
	p, t, err := pty.Open()
	if err != nil {
		return err
	}
	tf.pty, tf.tty = p, t

	tf.cmd.Stdout, tf.cmd.Stdin, tf.cmd.Stderr = t, t, t
	if tf.workspace != "" {
		tf.cmd.Dir = tf.workspace
	}
	configDir := filepath.Join(tf.workspace, ".config", "argonaut")
	if err := os.MkdirAll(configDir, 0755); err != nil {
		return err
	}
	configPath := filepath.Join(configDir, "config.toml")
	if err := tf.writeArgonautTestConfig(configPath); err != nil {
		return err
	}

	env := append(os.Environ(),
		"TERM=xterm-256color",
		"LC_ALL=C",
		"LANG=C",
		"HOME="+tf.workspace,
		"ARGONAUT_E2E=1",
		"ARGONAUT_CONFIG="+configPath,
		"XDG_CONFIG_HOME=",
		"ARGONAUT_RETRY_MAX_ATTEMPTS=2",
		"ARGONAUT_RETRY_INITIAL_DELAY=10ms",
		"ARGONAUT_WATCH_SCOPE_DEBOUNCE=10ms",
		"ARGONAUT_WATCH_BATCH_DRAIN=20ms",
	)
	env = mergeEnv(env, extraEnv)
	tf.cmd.Env = env

	if tf.vtRows == 0 || tf.vtCols == 0 {
		tf.vtRows, tf.vtCols = 40, 120
	}
	ws := struct{ Row, Col, X, Y uint16 }{uint16(tf.vtRows), uint16(tf.vtCols), 0, 0}
	syscall.Syscall(syscall.SYS_IOCTL, p.Fd(), uintptr(syscall.TIOCSWINSZ), uintptr(unsafe.Pointer(&ws)))

	tf.vt = vt10x.New(vt10x.WithSize(tf.vtCols, tf.vtRows))

	if err := tf.cmd.Start(); err != nil {
		_ = p.Close()
		_ = t.Close()
		return err
	}
	go tf.readLoop()
	return nil
}

func (tf *TUITestFramework) StartAppArgs(args []string, extraEnv ...string) error {
	tf.t.Helper()
	if err := ensureBinary(tf.t); err != nil {
		return err
	}
	bin := binPath
	if tf.binOverride != "" {
		bin = tf.binOverride
	}
	tf.cmd = exec.Command(bin, args...)
	if tf.ctrlCSendsASignal {
		tf.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	}
	p, t, err := pty.Open()
	if err != nil {
		return err
	}
	tf.pty, tf.tty = p, t
	tf.cmd.Stdout, tf.cmd.Stdin, tf.cmd.Stderr = t, t, t
	if tf.workspace != "" {
		tf.cmd.Dir = tf.workspace
	}
	configDir := filepath.Join(tf.workspace, ".config", "argonaut")
	if err := os.MkdirAll(configDir, 0755); err != nil {
		return err
	}
	configPath := filepath.Join(configDir, "config.toml")
	if err := tf.writeArgonautTestConfig(configPath); err != nil {
		return err
	}

	env := append(os.Environ(),
		"TERM=xterm-256color",
		"LC_ALL=C",
		"LANG=C",
		"HOME="+tf.workspace,
		"ARGONAUT_E2E=1",
		"ARGONAUT_CONFIG="+configPath,
		"XDG_CONFIG_HOME=",
		"ARGONAUT_RETRY_MAX_ATTEMPTS=2",
		"ARGONAUT_RETRY_INITIAL_DELAY=10ms",
		"ARGONAUT_WATCH_SCOPE_DEBOUNCE=10ms",
		"ARGONAUT_WATCH_BATCH_DRAIN=20ms",
	)
	env = mergeEnv(env, extraEnv)
	tf.cmd.Env = env

	if tf.vtRows == 0 || tf.vtCols == 0 {
		tf.vtRows, tf.vtCols = 40, 120
	}
	ws := struct{ Row, Col, X, Y uint16 }{uint16(tf.vtRows), uint16(tf.vtCols), 0, 0}
	syscall.Syscall(syscall.SYS_IOCTL, p.Fd(), uintptr(syscall.TIOCSWINSZ), uintptr(unsafe.Pointer(&ws)))

	tf.vt = vt10x.New(vt10x.WithSize(tf.vtCols, tf.vtRows))

	if err := tf.cmd.Start(); err != nil {
		_ = p.Close()
		_ = t.Close()
		return err
	}
	go tf.readLoop()
	return nil
}

func (tf *TUITestFramework) readLoop() {
	buf := make([]byte, 8192)
	for {
		n, err := tf.pty.Read(buf)
		if n > 0 {
			tf.mu.Lock()
			for i := 0; i < n; i++ {
				tf.buf[tf.head] = buf[i]
				tf.head = (tf.head + 1) % ringSize
				if tf.head == 0 {
					tf.full = true
				}
			}
			if tf.vt != nil {
				_, _ = tf.vt.Write(buf[:n])
			}
			tf.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

func (tf *TUITestFramework) Send(keys string) error { _, err := tf.pty.Write([]byte(keys)); return err }
func (tf *TUITestFramework) CtrlC() error           { return tf.Send("\x03") }
func (tf *TUITestFramework) Enter() error           { return tf.Send("\r") }
func (tf *TUITestFramework) Escape() error          { return tf.Send("\x1b") }

func (tf *TUITestFramework) MouseClick(btn, x, y int) error {
	return tf.Send(fmt.Sprintf("\x1b[<%d;%d;%dM", btn, x, y))
}

func (tf *TUITestFramework) MouseRelease(btn, x, y int) error {
	return tf.Send(fmt.Sprintf("\x1b[<%d;%d;%dm", btn, x, y))
}

func (tf *TUITestFramework) MouseMotion(btn, x, y int) error {
	const sgrMotionFlag = 32
	return tf.Send(fmt.Sprintf("\x1b[<%d;%d;%dM", btn+sgrMotionFlag, x, y))
}

func (tf *TUITestFramework) MouseDrag(x1, y1, x2, y2 int) error {
	const leftButton = 0
	if err := tf.MouseClick(leftButton, x1, y1); err != nil {
		return err
	}
	time.Sleep(10 * time.Millisecond)

	steps := max(abs(x2-x1), abs(y2-y1))
	if steps == 0 {
		steps = 1
	}
	for i := 1; i <= steps; i++ {
		x := x1 + (x2-x1)*i/steps
		y := y1 + (y2-y1)*i/steps
		if err := tf.MouseMotion(leftButton, x, y); err != nil {
			return err
		}
		time.Sleep(5 * time.Millisecond)
	}

	time.Sleep(10 * time.Millisecond)
	return tf.MouseRelease(leftButton, x2, y2)
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func (tf *TUITestFramework) Snapshot() string {
	tf.mu.Lock()
	defer tf.mu.Unlock()
	if !tf.full {
		return string(tf.buf[:tf.head])
	}
	out := make([]byte, ringSize)
	copy(out, tf.buf[tf.head:])
	copy(out[ringSize-tf.head:], tf.buf[:tf.head])
	return string(out)
}
func (tf *TUITestFramework) SnapshotPlain() string { return ansiRe.ReplaceAllString(tf.Snapshot(), "") }

func (tf *TUITestFramework) Screen() string {
	tf.mu.Lock()
	defer tf.mu.Unlock()
	if tf.vt == nil {
		return ""
	}
	return tf.vt.String()
}

func (tf *TUITestFramework) WaitForPlain(substr string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if strings.Contains(tf.SnapshotPlain(), substr) {
			return true
		}
		time.Sleep(25 * time.Millisecond)
	}
	return false
}

func (tf *TUITestFramework) WaitForScreen(substr string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if strings.Contains(tf.Screen(), substr) {
			return true
		}
		time.Sleep(25 * time.Millisecond)
	}
	return false
}

func (tf *TUITestFramework) OpenCommand() error {
	if err := tf.Send(":"); err != nil {
		return err
	}
	const (
		boxedPromptUnlikeTheLogo    = "│ > "
		renderTimeOnALoadedCIRunner = 10 * time.Second
	)
	if !tf.WaitForPlain(boxedPromptUnlikeTheLogo, renderTimeOnALoadedCIRunner) {
		return fmt.Errorf("command bar not ready")
	}
	return nil
}

func (tf *TUITestFramework) OpenSearch() error {
	if err := tf.Send("/"); err != nil {
		return err
	}
	if !tf.WaitForPlain("Search", 2*time.Second) {
		return fmt.Errorf("search bar not ready")
	}
	return nil
}

func (tf *TUITestFramework) Cleanup() {
	if tf.t.Failed() {
		tf.saveFailureSnapshot()
	}

	if tf.pty != nil {
		_ = tf.pty.Close()
		tf.pty = nil
	}
	if tf.tty != nil {
		_ = tf.tty.Close()
		tf.tty = nil
	}
	if tf.cmd != nil && tf.cmd.Process != nil {
		_ = tf.cmd.Process.Kill()
		_, _ = tf.cmd.Process.Wait()
	}
}

func (tf *TUITestFramework) saveFailureSnapshot() {
	snapshotDir := "test-snapshots"
	if err := os.MkdirAll(snapshotDir, 0o755); err != nil {
		tf.t.Logf("Failed to create snapshot dir: %v", err)
		return
	}

	testName := strings.ReplaceAll(tf.t.Name(), "/", "_")
	testName = strings.ReplaceAll(testName, " ", "_")

	rawPath := filepath.Join(snapshotDir, testName+".raw")
	if err := os.WriteFile(rawPath, []byte(tf.Snapshot()), 0o644); err != nil {
		tf.t.Logf("Failed to save raw snapshot: %v", err)
	} else {
		tf.t.Logf("Saved raw snapshot to %s", rawPath)
	}

	plainPath := filepath.Join(snapshotDir, testName+".txt")
	if err := os.WriteFile(plainPath, []byte(tf.SnapshotPlain()), 0o644); err != nil {
		tf.t.Logf("Failed to save plain snapshot: %v", err)
	} else {
		tf.t.Logf("Saved plain snapshot to %s", plainPath)
	}

	screenPath := filepath.Join(snapshotDir, testName+".screen")
	if err := os.WriteFile(screenPath, []byte(tf.Screen()), 0o644); err != nil {
		tf.t.Logf("Failed to save screen snapshot: %v", err)
	} else {
		tf.t.Logf("Saved screen snapshot to %s", screenPath)
	}
}

func MockArgoServer() (*httptest.Server, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200); _, _ = w.Write([]byte(`{}`)) })
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse(`[{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}]`, "1000")))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"version":"e2e"}`)) })
	mux.HandleFunc("/api/v1/applications/demo/resource-tree", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"nodes":[
            {"kind":"Deployment","name":"demo","namespace":"default","version":"v1","group":"apps","uid":"dep-1","status":"Synced"},
            {"kind":"ReplicaSet","name":"demo-rs","namespace":"default","version":"v1","group":"apps","uid":"rs-1","status":"Synced","parentRefs":[{"uid":"dep-1","kind":"Deployment","name":"demo","namespace":"default","group":"apps","version":"v1"}]}
        ]}`))
	})
	mux.HandleFunc("/api/v1/stream/applications", func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		if shouldSendEvent(r, "demo") {
			_, _ = w.Write([]byte(sseEvent(`{"result":{"type":"MODIFIED","application":{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}}}`)))
		}
		if fl != nil {
			fl.Flush()
		}
	})
	mux.HandleFunc("/api/v1/applications/demo", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			const longEnoughToSeeTheLoadingModal = 50 * time.Millisecond
			time.Sleep(longEnoughToSeeTheLoadingModal)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"Success": true}`))
		}
	})
	srv := httptest.NewServer(mux)
	return srv, nil
}

func MockArgoServerStreaming() (*httptest.Server, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200); _, _ = w.Write([]byte(`{}`)) })
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse(`[{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}]`, "1000")))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"version":"e2e"}`)) })
	mux.HandleFunc("/api/v1/applications/demo/resource-tree", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"nodes":[
			{"kind":"Deployment","name":"demo","namespace":"default","version":"v1","group":"apps","uid":"dep-1","status":"Synced"},
			{"kind":"ReplicaSet","name":"demo-rs","namespace":"default","version":"v1","group":"apps","uid":"rs-1","status":"Synced","parentRefs":[{"uid":"dep-1","kind":"Deployment","name":"demo","namespace":"default","group":"apps","version":"v1"}]}
		]}`))
	})
	mux.HandleFunc("/api/v1/stream/applications", func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")

		if shouldSendEvent(r, "demo") {
			_, _ = w.Write([]byte(sseEvent(`{"result":{"type":"MODIFIED","application":{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Healthy"}}}}}`)))
			if fl != nil {
				fl.Flush()
			}
		}
	})
	srv := httptest.NewServer(mux)
	return srv, nil
}

func WriteArgoConfig(path, baseURL string) error {
	return WriteArgoConfigWithToken(path, baseURL, "test-token")
}

func MockArgoServerAuth(validToken string) (*httptest.Server, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("Authorization")
		if got != "Bearer "+validToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{}`))
	})
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("Authorization")
		if got != "Bearer "+validToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse(`[{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}]`, "1000")))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":"e2e"}`))
	})
	mux.HandleFunc("/api/v1/applications/demo/resource-tree", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"nodes":[]}`))
	})
	mux.HandleFunc("/api/v1/stream/applications", func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(sseEvent(`{"result":{"type":"MODIFIED","application":{"metadata":{"name":"demo"}}}}`)))
		if fl != nil {
			fl.Flush()
		}
	})
	srv := httptest.NewServer(mux)
	return srv, nil
}

func MockArgoServerExpiredToken() (*httptest.Server, error) {
	mux := http.NewServeMux()
	body := `{"error":"invalid session: token has invalid claims: token is expired","code":16,"message":"invalid session: token has invalid claims: token is expired"}`
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(body))
	})
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(body))
	})
	mux.HandleFunc("/api/v1/stream/applications", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(body))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"version":"e2e"}`)) })
	srv := httptest.NewServer(mux)
	return srv, nil
}

func WriteArgoConfigWithToken(path, baseURL, token string) error {
	return writeArgoConfigWithTLS(path, baseURL, token, true)
}

func writeArgoConfigWithTLS(path, baseURL, token string, insecure bool) error {
	var y bytes.Buffer
	y.WriteString("contexts:\n")
	y.WriteString("  - name: default\n    server: " + baseURL + "\n    user: default-user\n")
	y.WriteString("servers:\n")
	fmt.Fprintf(&y, "  - server: %s\n    insecure: %t\n", baseURL, insecure)
	y.WriteString("users:\n")
	y.WriteString("  - name: default-user\n    auth-token: " + token + "\n")
	y.WriteString("current-context: default\n")
	return os.WriteFile(path, y.Bytes(), 0o644)
}

func MockArgoServerForbidden() (*httptest.Server, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"forbidden","message":"forbidden"}`))
	})
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"forbidden","message":"forbidden"}`))
	})
	mux.HandleFunc("/api/v1/stream/applications", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"forbidden","message":"forbidden"}`))
	})
	srv := httptest.NewServer(mux)
	return srv, nil
}

func MockArgoServerStreamUnauthorized() (*httptest.Server, error) {
	mux := http.NewServeMux()
	requireAuth := func(w http.ResponseWriter, r *http.Request) bool {
		got := r.Header.Get("Authorization")
		if got != "Bearer "+"valid-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return false
		}
		return true
	}
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{}`))
	})
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse(`[{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}]`, "1000")))
	})
	mux.HandleFunc("/api/v1/stream/applications", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid session: token is expired","code":16,"message":"invalid session: token is expired"}`))
	})
	srv := httptest.NewServer(mux)
	return srv, nil
}

type SyncCall struct {
	Name string
	Body string
}

type SyncRecorder struct {
	mu    sync.Mutex
	Calls []SyncCall
}

func (sr *SyncRecorder) add(call SyncCall) {
	sr.mu.Lock()
	defer sr.mu.Unlock()
	sr.Calls = append(sr.Calls, call)
}

func (sr *SyncRecorder) len() int {
	sr.mu.Lock()
	defer sr.mu.Unlock()
	return len(sr.Calls)
}

func MockArgoServerSync(validToken string) (*httptest.Server, *SyncRecorder, error) {
	rec := &SyncRecorder{}
	mux := http.NewServeMux()
	requireAuth := func(w http.ResponseWriter, r *http.Request) bool {
		got := r.Header.Get("Authorization")
		if got != "Bearer "+validToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return false
		}
		return true
	}
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{}`))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		_, _ = w.Write([]byte(`{"version":"e2e"}`))
	})
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse(`[
            {"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Healthy"}}},
            {"metadata":{"name":"demo2","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"OutOfSync"},"health":{"status":"Healthy"}}}
        ]`, "1000")))
	})
	mux.HandleFunc("/api/v1/applications/demo/resource-tree", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		_, _ = w.Write([]byte(`{"nodes":[]}`))
	})
	mux.HandleFunc("/api/v1/applications/demo2/resource-tree", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		_, _ = w.Write([]byte(`{"nodes":[]}`))
	})

	mux.HandleFunc("/api/v1/applications/demo/managed-resources", func(w http.ResponseWriter, r *http.Request) {
		if !requireAuth(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		live := `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"demo","namespace":"default"},"data":{"IMAGE":"nginx:1.25"}}`
		desired := `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"demo","namespace":"default"},"data":{"IMAGE":"nginx:1.26"}}`
		_, _ = w.Write([]byte(`{"items":[{"kind":"ConfigMap","namespace":"default","name":"demo","liveState":` + jsonEscape(live) + `,"targetState":` + jsonEscape(desired) + `}]}`))
	})

	mux.HandleFunc("/api/v1/applications/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		if !requireAuth(w, r) {
			return
		}
		p := r.URL.Path
		if !strings.HasSuffix(p, "/sync") {
			http.NotFound(w, r)
			return
		}
		segs := strings.Split(p, "/")
		if len(segs) < 6 {
			http.NotFound(w, r)
			return
		}
		name := segs[4]
		body, _ := io.ReadAll(r.Body)
		rec.add(SyncCall{Name: name, Body: string(body)})
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{}`))
	})

	srv := httptest.NewServer(mux)
	return srv, rec, nil
}

func jsonEscape(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func MockArgoServerHTTPS(certFile, keyFile string) (*httptest.Server, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200); _, _ = w.Write([]byte(`{}`)) })
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse(`[{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}]`, "1000")))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"version":"e2e"}`)) })
	mux.HandleFunc("/api/v1/applications/demo/resource-tree", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"nodes":[
            {"kind":"Deployment","name":"demo","namespace":"default","version":"v1","group":"apps","uid":"dep-1","status":"Synced"},
            {"kind":"ReplicaSet","name":"demo-rs","namespace":"default","version":"v1","group":"apps","uid":"rs-1","status":"Synced","parentRefs":[{"uid":"dep-1","kind":"Deployment","name":"demo","namespace":"default","group":"apps","version":"v1"}]}
        ]}`))
	})
	mux.HandleFunc("/api/v1/stream/applications", func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(sseEvent(`{"result":{"type":"MODIFIED","application":{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}}}`)))
		if fl != nil {
			fl.Flush()
		}
	})

	srv := httptest.NewUnstartedServer(mux)

	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("failed to load certificate: %v", err)
	}

	srv.TLS = &tls.Config{
		Certificates: []tls.Certificate{cert},
	}

	srv.StartTLS()
	return srv, nil
}

func WriteArgoConfigHTTPS(path, baseURL string) error {
	return WriteArgoConfigHTTPSWithToken(path, baseURL, "test-token")
}

func WriteArgoConfigHTTPSWithToken(path, baseURL, token string) error {
	var y bytes.Buffer
	y.WriteString("contexts:\n")
	y.WriteString("  - name: default\n    server: " + baseURL + "\n    user: default-user\n")
	y.WriteString("servers:\n")
	y.WriteString("  - server: " + baseURL + "\n    insecure: false\n")
	y.WriteString("users:\n")
	y.WriteString("  - name: default-user\n    auth-token: " + token + "\n")
	y.WriteString("current-context: default\n")
	return os.WriteFile(path, y.Bytes(), 0o644)
}

func MockArgoServerHTTPSWithClientAuth(certFile, keyFile, caFile string) (*httptest.Server, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200); _, _ = w.Write([]byte(`{}`)) })
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse(`[{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}]`, "1000")))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"version":"e2e"}`)) })
	mux.HandleFunc("/api/v1/applications/demo/resource-tree", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"nodes":[
            {"kind":"Deployment","name":"demo","namespace":"default","version":"v1","group":"apps","uid":"dep-1","status":"Synced"},
            {"kind":"ReplicaSet","name":"demo-rs","namespace":"default","version":"v1","group":"apps","uid":"rs-1","status":"Synced","parentRefs":[{"uid":"dep-1","kind":"Deployment","name":"demo","namespace":"default","group":"apps","version":"v1"}]}
        ]}`))
	})
	mux.HandleFunc("/api/v1/stream/applications", func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(sseEvent(`{"result":{"type":"MODIFIED","application":{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}}}`)))
		if fl != nil {
			fl.Flush()
		}
	})

	srv := httptest.NewUnstartedServer(mux)

	serverCert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("failed to load server certificate: %v", err)
	}

	caCertPEM, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("failed to read CA file: %v", err)
	}

	caCertPool := x509.NewCertPool()
	if !caCertPool.AppendCertsFromPEM(caCertPEM) {
		return nil, fmt.Errorf("failed to parse CA certificate")
	}

	srv.TLS = &tls.Config{
		Certificates: []tls.Certificate{serverCert},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    caCertPool,
	}

	srv.StartTLS()
	return srv, nil
}

func createMockK9s(t *testing.T, workspace string, exitCode int) (scriptPath, argsFile string) {
	t.Helper()

	binDir := filepath.Join(workspace, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("failed to create bin dir: %v", err)
	}

	scriptPath = filepath.Join(binDir, "mock-k9s")
	argsFile = filepath.Join(workspace, "k9s_args.txt")

	script := fmt.Sprintf(`#!/bin/sh
# Mock k9s - records args and exits
printf "%%s" "$*" > %q
# Output clear screen sequence (triggers Argonaut's status bar injection)
printf '\033[2J\033[H'
printf 'Mock k9s\n'
# Brief delay then exit
sleep 0.05
exit %d
`, argsFile, exitCode)

	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("failed to create mock k9s: %v", err)
	}

	return scriptPath, argsFile
}

func createInteractiveMockK9s(t *testing.T, workspace string) (scriptPath, argsFile, inputFile string) {
	t.Helper()

	binDir := filepath.Join(workspace, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("failed to create bin dir: %v", err)
	}

	scriptPath = filepath.Join(binDir, "mock-k9s-interactive")
	argsFile = filepath.Join(workspace, "k9s_args.txt")
	inputFile = filepath.Join(workspace, "k9s_input.txt")

	script := fmt.Sprintf(`#!/bin/bash
# Record args
printf "%%s" "$*" > %q
# Clear screen and show message
printf '\033[2J\033[H'
printf 'Mock k9s - type keys\n'
# Read 5 chars with 2 second timeout
read -t 2 -n 5 INPUT 2>/dev/null || true
printf "%%s" "$INPUT" > %q
exit 0
`, argsFile, inputFile)

	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("failed to create interactive mock k9s: %v", err)
	}

	return scriptPath, argsFile, inputFile
}

func readMockK9sInput(t *testing.T, inputFile string) string {
	t.Helper()
	data, err := os.ReadFile(inputFile)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		t.Fatalf("failed to read k9s input file: %v", err)
	}
	return string(data)
}

func readMockK9sArgs(t *testing.T, argsFile string) string {
	t.Helper()
	data, err := os.ReadFile(argsFile)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		t.Fatalf("failed to read k9s args file: %v", err)
	}
	return strings.TrimSpace(string(data))
}

func setupSingleContextKubeconfig(t *testing.T, workspace, contextName string) string {
	t.Helper()

	kubeDir := filepath.Join(workspace, ".kube")
	if err := os.MkdirAll(kubeDir, 0o755); err != nil {
		t.Fatalf("failed to create .kube dir: %v", err)
	}

	kubeconfigPath := filepath.Join(kubeDir, "config")
	content := fmt.Sprintf(`apiVersion: v1
kind: Config
current-context: %s
contexts:
  - name: %s
    context:
      cluster: %s
      user: %s-user
clusters:
  - name: %s
    cluster:
      server: https://kubernetes.local:6443
users:
  - name: %s-user
    user:
      token: test-token
`, contextName, contextName, contextName, contextName, contextName, contextName)

	if err := os.WriteFile(kubeconfigPath, []byte(content), 0o644); err != nil {
		t.Fatalf("failed to write kubeconfig: %v", err)
	}

	return kubeconfigPath
}

func setupMultipleContextsKubeconfig(t *testing.T, workspace string, contexts []string) string {
	return setupMultipleContextsKubeconfigWithCurrent(t, workspace, contexts, contexts[0])
}

func setupMultipleContextsKubeconfigNoCurrent(t *testing.T, workspace string, contexts []string) string {
	return setupMultipleContextsKubeconfigWithCurrent(t, workspace, contexts, "")
}

func setupMultipleContextsKubeconfigWithCurrent(t *testing.T, workspace string, contexts []string, currentContext string) string {
	t.Helper()

	kubeDir := filepath.Join(workspace, ".kube")
	if err := os.MkdirAll(kubeDir, 0o755); err != nil {
		t.Fatalf("failed to create .kube dir: %v", err)
	}

	kubeconfigPath := filepath.Join(kubeDir, "config")

	var sb strings.Builder
	sb.WriteString("apiVersion: v1\n")
	sb.WriteString("kind: Config\n")
	if currentContext != "" {
		sb.WriteString(fmt.Sprintf("current-context: %s\n", currentContext))
	}
	sb.WriteString("contexts:\n")
	for _, ctx := range contexts {
		sb.WriteString(fmt.Sprintf("  - name: %s\n", ctx))
		sb.WriteString(fmt.Sprintf("    context:\n"))
		sb.WriteString(fmt.Sprintf("      cluster: %s\n", ctx))
		sb.WriteString(fmt.Sprintf("      user: %s-user\n", ctx))
	}
	sb.WriteString("clusters:\n")
	for _, ctx := range contexts {
		sb.WriteString(fmt.Sprintf("  - name: %s\n", ctx))
		sb.WriteString(fmt.Sprintf("    cluster:\n"))
		sb.WriteString(fmt.Sprintf("      server: https://%s.local:6443\n", ctx))
	}
	sb.WriteString("users:\n")
	for _, ctx := range contexts {
		sb.WriteString(fmt.Sprintf("  - name: %s-user\n", ctx))
		sb.WriteString(fmt.Sprintf("    user:\n"))
		sb.WriteString(fmt.Sprintf("      token: test-token-%s\n", ctx))
	}

	if err := os.WriteFile(kubeconfigPath, []byte(sb.String()), 0o644); err != nil {
		t.Fatalf("failed to write kubeconfig: %v", err)
	}

	return kubeconfigPath
}

func MockArgoServerWithResources() (*httptest.Server, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{}`))
	})
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse(`[{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}]`, "1000")))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":"e2e"}`))
	})
	mux.HandleFunc("/api/v1/applications/demo/resource-tree", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"nodes":[
			{"kind":"Deployment","name":"demo-deploy","namespace":"default","version":"v1","group":"apps","uid":"dep-1","status":"Synced"},
			{"kind":"ReplicaSet","name":"demo-rs","namespace":"default","version":"v1","group":"apps","uid":"rs-1","status":"Synced","parentRefs":[{"uid":"dep-1","kind":"Deployment","name":"demo-deploy","namespace":"default","group":"apps","version":"v1"}]},
			{"kind":"Pod","name":"demo-pod-1","namespace":"default","version":"v1","group":"","uid":"pod-1","status":"Synced","parentRefs":[{"uid":"rs-1","kind":"ReplicaSet","name":"demo-rs","namespace":"default","group":"apps","version":"v1"}]},
			{"kind":"Service","name":"demo-svc","namespace":"default","version":"v1","group":"","uid":"svc-1","status":"Synced"}
		]}`))
	})
	mux.HandleFunc("/api/v1/stream/applications", func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		if shouldSendEvent(r, "demo") {
			_, _ = w.Write([]byte(sseEvent(`{"result":{"type":"MODIFIED","application":{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}}}`)))
		}
		if fl != nil {
			fl.Flush()
		}
	})
	srv := httptest.NewServer(mux)
	return srv, nil
}

func MockArgoServerWithInCluster() (*httptest.Server, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{}`))
	})
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse(`[{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"in-cluster","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}]`, "1000")))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":"e2e"}`))
	})
	mux.HandleFunc("/api/v1/applications/demo/resource-tree", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"nodes":[
			{"kind":"Deployment","name":"demo-deploy","namespace":"default","version":"v1","group":"apps","uid":"dep-1","status":"Synced"},
			{"kind":"Service","name":"demo-svc","namespace":"default","version":"v1","group":"","uid":"svc-1","status":"Synced"}
		]}`))
	})
	mux.HandleFunc("/api/v1/stream/applications", func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		if shouldSendEvent(r, "demo") {
			_, _ = w.Write([]byte(sseEvent(`{"result":{"type":"MODIFIED","application":{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"in-cluster","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}}}`)))
		}
		if fl != nil {
			fl.Flush()
		}
	})
	srv := httptest.NewServer(mux)
	return srv, nil
}

type MockKubectlOptions struct {
	PodName     string
	LocalPort   int
	PFExitAfter time.Duration
}

func DefaultMockKubectlOptions() MockKubectlOptions {
	return MockKubectlOptions{
		PodName:     "argocd-server-abc123",
		LocalPort:   0,
		PFExitAfter: 0,
	}
}

func createMockKubectl(t *testing.T, workspace string, opts MockKubectlOptions) (scriptPath, argsFile string) {
	t.Helper()

	binDir := filepath.Join(workspace, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("failed to create bin dir: %v", err)
	}

	scriptPath = filepath.Join(binDir, "kubectl")
	argsFile = filepath.Join(workspace, "kubectl_args.txt")

	var pfCommand string
	if opts.PFExitAfter > 0 {
		pfCommand = fmt.Sprintf(`
    echo "Forwarding from 127.0.0.1:%d -> 8080"
    sleep %.3f
    exit 1`, opts.LocalPort, opts.PFExitAfter.Seconds())
	} else {
		pfCommand = fmt.Sprintf(`
    echo "Forwarding from 127.0.0.1:%d -> 8080"
    # Keep running until killed
    while true; do sleep 1; done`, opts.LocalPort)
	}

	script := fmt.Sprintf(`#!/bin/bash
# Mock kubectl for port-forward E2E testing
ARGS_FILE=%q
echo "$@" >> "$ARGS_FILE"

# Parse the first argument to determine command
case "$1" in
  "version")
    echo '{"clientVersion":{"major":"1","minor":"28","gitVersion":"v1.28.0"}}'
    exit 0
    ;;
  "get")
    # Return pod name (or empty for no-pod-found scenario)
    echo %q
    exit 0
    ;;
  "port-forward")
    %s
    ;;
  *)
    echo "mock kubectl: unknown command: $@" >&2
    exit 1
    ;;
esac
`, argsFile, opts.PodName, pfCommand)

	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("failed to create mock kubectl: %v", err)
	}

	return scriptPath, argsFile
}

func WriteArgoConfigPortForward(path, token string) error {
	var y bytes.Buffer
	y.WriteString("contexts:\n")
	y.WriteString("  - name: port-forward-ctx\n    server: port-forward\n    user: pf-user\n")
	y.WriteString("servers:\n")
	y.WriteString("  - server: port-forward\n    plain-text: true\n")
	y.WriteString("users:\n")
	y.WriteString("  - name: pf-user\n    auth-token: " + token + "\n")
	y.WriteString("current-context: port-forward-ctx\n")
	return os.WriteFile(path, y.Bytes(), 0o644)
}

func readMockKubectlArgs(t *testing.T, argsFile string) []string {
	t.Helper()
	data, err := os.ReadFile(argsFile)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("failed to read kubectl args file: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	var result []string
	for _, line := range lines {
		if line != "" {
			result = append(result, line)
		}
	}
	return result
}

func extractPortFromURL(url string) int {
	parts := strings.Split(url, ":")
	if len(parts) < 3 {
		return 0
	}
	portStr := parts[len(parts)-1]
	port, _ := strconv.Atoi(portStr)
	return port
}

func wrapListResponse(items string, rv string) string {
	return fmt.Sprintf(`{"metadata":{"resourceVersion":"%s"},"items":%s}`, rv, items)
}

func sseEvent(jsonPayload string) string {
	return "data: " + jsonPayload + "\n\n"
}

func shouldSendEvent(r *http.Request, appProject string) bool {
	projects := r.URL.Query()["projects"]
	if len(projects) == 0 {
		return true
	}
	for _, p := range projects {
		if p == appProject {
			return true
		}
	}
	return false
}
