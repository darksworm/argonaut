//go:build linux

package portforward

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	cblog "github.com/charmbracelet/log"
)

const p11Script = `#!%s
d=%q
kind=pf
if [ "$1" = "get" ]; then kind=get; fi
n=0
if [ -f "$d/$kind.count" ]; then read -r n < "$d/$kind.count"; fi
n=$((n+1))
echo "$n" > "$d/$kind.count"
mapfile -t modes < "$d/$kind.modes"
i=$((n-1))
if [ "$i" -ge "${#modes[@]}" ]; then i=$((${#modes[@]}-1)); fi
read -r mode arg <<< "${modes[$i]}"
exec 3<>"$d/gate" 4<>"$d/hang"
echo "$$ $*" >> "$d/calls.log"
case "$mode" in
ok) echo "$arg $arg-standby" ;;
none) echo "" ;;
fail) echo "error: forbidden" >&2; exit 1 ;;
gatedfail) read -r -u 3 _; echo "error: gone" >&2; exit 1 ;;
ready) echo "Forwarding from 127.0.0.1:$arg -> 8080"; read -r -u 4 _ ;;
readyexit) echo "Forwarding from 127.0.0.1:$arg -> 8080"; exit 3 ;;
gated) read -r -u 3 _; echo "Forwarding from 127.0.0.1:$arg -> 8080"; read -r -u 4 _ ;;
noise) echo "Forwarding from [::1]:$arg -> 8080"; echo "Forwarding from 127.0.0.1:99999999999999999999 -> 8080"; echo "E1218 lost connection to pod" >&2; echo "Forwarding from 127.0.0.1:$arg -> 8080"; read -r -u 4 _ ;;
hang) read -r -u 4 _ ;;
exit) exit 0 ;;
error) echo "error: unable to forward port" >&2; exit 1 ;;
chatty) echo "Forwarding from 127.0.0.1:$arg -> 8080"; for ((i=0; i<10000; i++)); do echo "Handling connection for $arg"; done; : > "$d/wrote-all"; read -r -u 4 _ ;;
longstderr) echo "Forwarding from 127.0.0.1:$arg -> 8080"; printf '%%0200000d\n' 0 >&2; : > "$d/wrote-all"; read -r -u 4 _ ;;
toolong) printf '%%070000d' 0; read -r -u 4 _ ;;
esac
`

const p11GetArgs = "get pods -n argocd -l app.kubernetes.io/name=argocd-server --field-selector=status.phase=Running -o jsonpath={.items[?(@.status.containerStatuses[0].ready==true)].metadata.name}"

type p11Fake struct {
	dir string
}

type p11Log struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

type p11Events struct {
	mu   sync.Mutex
	list []string
	at   []time.Time
}

func p11NewFake(t *testing.T, getModes, pfModes []string) *p11Fake {
	t.Helper()
	bash, err := exec.LookPath("bash")
	p11Must(t, err)
	f := &p11Fake{dir: t.TempDir()}
	p11Must(t, syscall.Mkfifo(f.path("gate"), 0o600))
	p11Must(t, syscall.Mkfifo(f.path("hang"), 0o600))
	p11Must(t, os.WriteFile(f.path("get.modes"), []byte(strings.Join(getModes, "\n")+"\n"), 0o600))
	p11Must(t, os.WriteFile(f.path("pf.modes"), []byte(strings.Join(pfModes, "\n")+"\n"), 0o600))
	p11Must(t, os.WriteFile(f.path("calls.log"), nil, 0o600))
	p11Must(t, os.WriteFile(f.path("kubectl"), []byte(fmt.Sprintf(p11Script, bash, f.dir)), 0o700))
	t.Setenv("PATH", f.dir)
	t.Setenv("LC_ALL", "C")
	t.Setenv("ARGONAUT_CONFIG", f.path("config.toml"))
	t.Cleanup(func() { f.checkNoSurvivors(t) })
	return f
}

func p11Must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (f *p11Fake) path(name string) string {
	return filepath.Join(f.dir, name)
}

func (f *p11Fake) records(t *testing.T) [][2]string {
	t.Helper()
	data, err := os.ReadFile(f.path("calls.log"))
	p11Must(t, err)
	var out [][2]string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		pid, args, _ := strings.Cut(line, " ")
		if line != "" {
			out = append(out, [2]string{pid, args})
		}
	}
	return out
}

func (f *p11Fake) calls(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, r := range f.records(t) {
		out = append(out, r[1])
	}
	return out
}

func (f *p11Fake) pid(t *testing.T, call int) int {
	t.Helper()
	recs := f.records(t)
	if call >= len(recs) {
		t.Fatalf("no kubectl call %d in %v", call, recs)
	}
	pid, err := strconv.Atoi(recs[call][0])
	p11Must(t, err)
	return pid
}

func (f *p11Fake) waitCalls(t *testing.T, n int) {
	t.Helper()
	p11WaitFor(t, fmt.Sprintf("%d kubectl calls", n), func() bool { return len(f.records(t)) >= n })
}

func (f *p11Fake) release(t *testing.T) {
	t.Helper()
	gate, err := os.OpenFile(f.path("gate"), os.O_RDWR, 0)
	p11Must(t, err)
	defer gate.Close()
	_, err = gate.WriteString("go\n")
	p11Must(t, err)
}

func (f *p11Fake) checkNoSurvivors(t *testing.T) {
	for _, r := range f.records(t) {
		pid, _ := strconv.Atoi(r[0])
		if !p11Gone(pid) {
			p11Kill(t, pid, r[1])
		}
	}
	for _, pid := range p11ProcsUnder(f.dir) {
		p11Kill(t, pid, "process under the fake dir")
	}
}

func p11Kill(t *testing.T, pid int, what string) {
	t.Errorf("fake kubectl pid %d (%s) survived the test", pid, what)
	_ = syscall.Kill(pid, syscall.SIGKILL)
	var ws syscall.WaitStatus
	_, _ = syscall.Wait4(pid, &ws, 0, nil)
}

func p11Gone(pid int) bool {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if syscall.Kill(pid, 0) == syscall.ESRCH {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func p11Alive(pid int) bool {
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	_, rest, _ := bytes.Cut(stat, []byte(") "))
	return len(rest) > 0 && rest[0] != 'Z'
}

func p11ProcsUnder(dir string) []int {
	entries, _ := os.ReadDir("/proc")
	var pids []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		cmdline, _ := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err == nil && bytes.Contains(cmdline, []byte(dir)) {
			pids = append(pids, pid)
		}
	}
	return pids
}

func p11WaitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func p11CaptureLog(t *testing.T) *p11Log {
	l := &p11Log{}
	old := cblog.Default()
	cblog.SetDefault(cblog.NewWithOptions(l, cblog.Options{Level: cblog.DebugLevel}))
	t.Cleanup(func() { cblog.SetDefault(old) })
	return l
}

func (l *p11Log) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *p11Log) all() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func (l *p11Log) lines() []string {
	var out []string
	for _, line := range strings.Split(l.all(), "\n") {
		if line != "" && !strings.HasPrefix(line, "DEBU") {
			out = append(out, line)
		}
	}
	return out
}

func (e *p11Events) add(event string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.list = append(e.list, event)
	e.at = append(e.at, time.Now())
}

func (e *p11Events) get() ([]string, []time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.list...), append([]time.Time(nil), e.at...)
}

func p11SetDelay(t *testing.T, d time.Duration) {
	old := reconnectDelay
	reconnectDelay = d
	t.Cleanup(func() { reconnectDelay = old })
}

func p11Manager(t *testing.T, opts Options) *Manager {
	m := NewManager(opts)
	t.Cleanup(func() { p11StopWithin(t, m) })
	return m
}

func p11StopWithin(t *testing.T, m *Manager) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		m.Stop()
		close(done)
	}()
	p11Within(t, "Stop", done)
}

func p11Within(t *testing.T, what string, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatalf("%s did not return", what)
	}
}

func p11Start(t *testing.T, ctx context.Context, m *Manager) string {
	t.Helper()
	var port int
	var err error
	done := make(chan struct{})
	go func() {
		port, err = m.Start(ctx)
		close(done)
	}()
	p11Within(t, "Start", done)
	return fmt.Sprint(port, " ", err)
}

func p11State(m *Manager) string {
	m.mu.RLock()
	s := fmt.Sprintf("running=%v port=%d reconnects=%d", m.running, m.localPort, m.reconnectCount)
	m.mu.RUnlock()
	return fmt.Sprintf("%s addr=%s", s, m.ServerAddress())
}

func p11WaitMonitorDone(t *testing.T, m *Manager) {
	t.Helper()
	m.mu.RLock()
	done := m.monitorDone
	m.mu.RUnlock()
	p11Within(t, "monitor", done)
}

func p11Check(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func p11CheckLines(t *testing.T, got, want []string) {
	t.Helper()
	p11Check(t, strings.Join(got, "\n"), strings.Join(want, "\n"))
}

func p11Repeat(line string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = line
	}
	return out
}

var p11WantStartStopLog = []string{
	"INFO Found ArgoCD server pod component=portforward pod=argocd-server-a namespace=argo-ns",
	"INFO Port-forward established component=portforward localPort=31001 targetPort=9090",
	"WARN Port-forward disconnected component=portforward err=\"signal: killed\"",
	"INFO Port-forward stopped component=portforward",
}

func TestChar_P11_StartAndStop(t *testing.T) {
	logs := p11CaptureLog(t)
	fake := p11NewFake(t, []string{"ok argocd-server-a"}, []string{"ready 31001"})
	m := p11Manager(t, Options{Namespace: "argo-ns", ServerName: "my-server", TargetPort: 9090})
	p11Check(t, p11State(m), "running=false port=0 reconnects=0 addr=127.0.0.1:0")
	p11Check(t, p11Start(t, context.Background(), m), "31001 <nil>")
	p11Check(t, p11State(m), "running=true port=31001 reconnects=0 addr=127.0.0.1:31001")
	p11CheckLines(t, fake.calls(t), []string{
		"get pods -n argo-ns -l app.kubernetes.io/name=my-server --field-selector=status.phase=Running -o jsonpath={.items[?(@.status.containerStatuses[0].ready==true)].metadata.name}",
		"port-forward -n argo-ns argocd-server-a :9090",
	})
	time.Sleep(200 * time.Millisecond)
	p11Check(t, fmt.Sprint(p11Alive(fake.pid(t, 1))), "true")
	p11StopWithin(t, m)
	p11Check(t, p11State(m), "running=false port=31001 reconnects=0 addr=127.0.0.1:31001")
	p11Check(t, fmt.Sprint(p11Gone(fake.pid(t, 1))), "true")
	p11CheckLines(t, logs.lines(), p11WantStartStopLog)
}

func TestChar_P11_StartTwiceReturnsRunningPort(t *testing.T) {
	fake := p11NewFake(t, []string{"ok argocd-server-a"}, []string{"ready 31001", "ready 31002"})
	m := p11Manager(t, Options{})
	p11Check(t, p11Start(t, context.Background(), m), "31001 <nil>")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p11Check(t, p11Start(t, ctx, m), "31001 <nil>")
	p11CheckLines(t, fake.calls(t), []string{p11GetArgs, "port-forward -n argocd argocd-server-a :8080"})
	p11Check(t, p11State(m), "running=true port=31001 reconnects=0 addr=127.0.0.1:31001")
}

func TestChar_P11_StartAfterStop(t *testing.T) {
	fake := p11NewFake(t, []string{"ok pod-a", "ok pod-b"}, []string{"ready 31001", "ready 31002"})
	m := p11Manager(t, Options{})
	p11Check(t, p11Start(t, context.Background(), m), "31001 <nil>")
	p11StopWithin(t, m)
	p11Check(t, p11Start(t, context.Background(), m), "31002 <nil>")
	p11Check(t, p11State(m), "running=true port=31002 reconnects=0 addr=127.0.0.1:31002")
	time.Sleep(50 * time.Millisecond)
	p11Check(t, fmt.Sprint(p11Alive(fake.pid(t, 3))), "true")
	p11StopWithin(t, m)
	p11Check(t, p11State(m), "running=false port=31002 reconnects=0 addr=127.0.0.1:31002")
	p11CheckLines(t, fake.calls(t), []string{
		p11GetArgs, "port-forward -n argocd pod-a :8080", p11GetArgs, "port-forward -n argocd pod-b :8080",
	})
}

func TestChar_P11_FindPodErrors(t *testing.T) {
	cases := map[string]string{
		"fail": "0 failed to find ArgoCD server pod: kubectl error: error: forbidden\n",
		"none": "0 failed to find ArgoCD server pod: no ready pods found with selector app.kubernetes.io/name=argocd-server in namespace argocd",
	}
	for mode, want := range cases {
		t.Run(mode, func(t *testing.T) {
			fake := p11NewFake(t, []string{mode}, []string{"ready 31001"})
			m := p11Manager(t, Options{})
			p11Check(t, p11Start(t, context.Background(), m), want)
			p11Check(t, p11State(m), "running=false port=0 reconnects=0 addr=127.0.0.1:0")
			p11CheckLines(t, fake.calls(t), []string{p11GetArgs})
		})
	}
}

func TestChar_P11_StartWithCancelledContext(t *testing.T) {
	logs := p11CaptureLog(t)
	fake := p11NewFake(t, []string{"ok pod-a"}, []string{"ready 31001"})
	m := p11Manager(t, Options{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p11Check(t, p11Start(t, ctx, m), "0 failed to find ArgoCD server pod: context canceled")
	p11Check(t, p11State(m), "running=false port=0 reconnects=0 addr=127.0.0.1:0")
	p11CheckLines(t, fake.calls(t), nil)
	p11CheckLines(t, logs.lines(), nil)
}

var p11PortForwardErrors = map[string]string{
	"exit":    "0 kubectl port-forward exited without providing port",
	"error":   "0 kubectl port-forward exited without providing port",
	"toolong": "0 bufio.Scanner: token too long",
}

func TestChar_P11_PortForwardErrors(t *testing.T) {
	for mode, want := range p11PortForwardErrors {
		t.Run(mode, func(t *testing.T) {
			logs := p11CaptureLog(t)
			fake := p11NewFake(t, []string{"ok pod-a"}, []string{mode})
			m := p11Manager(t, Options{})
			p11Check(t, p11Start(t, context.Background(), m), want)
			p11Check(t, p11State(m), "running=false port=0 reconnects=0 addr=127.0.0.1:0")
			p11CheckLines(t, fake.calls(t), []string{p11GetArgs, "port-forward -n argocd pod-a :8080"})
			p11Check(t, fmt.Sprint(p11Gone(fake.pid(t, 1))), "true")
			p11CheckLines(t, logs.lines(), []string{"INFO Found ArgoCD server pod component=portforward pod=pod-a namespace=argocd"})
		})
	}
}

func TestChar_P11_ContextEndsWhileWaitingForPort(t *testing.T) {
	fake := p11NewFake(t, []string{"ok pod-a"}, []string{"hang"})
	m := p11Manager(t, Options{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		fake.waitCalls(t, 2)
		cancel()
	}()
	p11Check(t, p11Start(t, ctx, m), "0 context canceled")
	p11Check(t, p11State(m), "running=false port=0 reconnects=0 addr=127.0.0.1:0")
	p11Check(t, fmt.Sprint(p11Gone(fake.pid(t, 1))), "true")
}

func TestChar_P11_DeadlineWhileWaitingForPort(t *testing.T) {
	fake := p11NewFake(t, []string{"ok pod-a"}, []string{"hang"})
	m := p11Manager(t, Options{})
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	p11Check(t, p11Start(t, ctx, m), "0 context deadline exceeded")
	p11Check(t, fmt.Sprint(len(fake.calls(t)), p11Gone(fake.pid(t, 1))), "2 true")
}

func TestChar_P11_StartTimesOutAfterTenSeconds(t *testing.T) {
	fake := p11NewFake(t, []string{"ok pod-a"}, []string{"hang"})
	m := p11Manager(t, Options{})
	began := time.Now()
	p11Check(t, p11Start(t, context.Background(), m), "0 timeout waiting for port-forward to establish")
	elapsed := time.Since(began)
	p11Check(t, fmt.Sprint(elapsed >= 10*time.Second, elapsed < 13*time.Second), "true true")
	p11Check(t, fmt.Sprint(p11Gone(fake.pid(t, 1))), "true")
}

func TestChar_P11_KubectlMissingForPortForward(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	m := NewManager(Options{})
	cmd, port, err := m.startPortForward(context.Background(), "pod-a")
	p11Check(t, fmt.Sprint(cmd == nil, port, err), "true 0 failed to start kubectl port-forward: exec: \"kubectl\": executable file not found in $PATH")
}

var p11WantNoiseDebug = []string{
	"DEBU kubectl stdout component=portforward line=\"Forwarding from [::1]:31007 -> 8080\"",
	"DEBU kubectl stdout component=portforward line=\"Forwarding from 127.0.0.1:99999999999999999999 -> 8080\"",
	"DEBU kubectl stdout component=portforward line=\"Forwarding from 127.0.0.1:31007 -> 8080\"",
	"DEBU kubectl stderr component=portforward line=\"E1218 lost connection to pod\"",
}

func TestChar_P11_PortLineParsing(t *testing.T) {
	logs := p11CaptureLog(t)
	p11NewFake(t, []string{"ok pod-a"}, []string{"noise 31007"})
	m := p11Manager(t, Options{})
	p11Check(t, p11Start(t, context.Background(), m), "31007 <nil>")
	p11WaitFor(t, "stderr debug line", func() bool { return strings.Contains(logs.all(), "kubectl stderr") })
	for _, want := range p11WantNoiseDebug {
		p11Check(t, fmt.Sprint(strings.Contains(logs.all(), want+"\n")), "true")
	}
	p11Check(t, fmt.Sprint(strings.Count(logs.all(), "kubectl stdout")), "3")
}

func TestChar_P11_CancelAfterStartKeepsProcess(t *testing.T) {
	fake := p11NewFake(t, []string{"ok pod-a"}, []string{"ready 31001"})
	m := p11Manager(t, Options{})
	ctx, cancel := context.WithCancel(context.Background())
	p11Check(t, p11Start(t, ctx, m), "31001 <nil>")
	cancel()
	time.Sleep(300 * time.Millisecond)
	p11Check(t, fmt.Sprint(p11Alive(fake.pid(t, 1)), len(fake.calls(t))), "true 2")
	p11Check(t, p11State(m), "running=true port=31001 reconnects=0 addr=127.0.0.1:31001")
}

func TestChar_P11_StopWaitsForStart(t *testing.T) {
	fake := p11NewFake(t, []string{"ok pod-a"}, []string{"gated 31010"})
	m := p11Manager(t, Options{})
	started := make(chan string, 1)
	go func() { started <- fmt.Sprint(m.Start(context.Background())) }()
	fake.waitCalls(t, 2)
	stopped := make(chan struct{})
	go func() {
		m.Stop()
		close(stopped)
	}()
	time.Sleep(150 * time.Millisecond)
	p11Check(t, fmt.Sprint(len(stopped)), "0")
	select {
	case <-stopped:
		t.Error("Stop returned while Start held the lock")
	default:
	}
	fake.release(t)
	p11Check(t, <-started, "31010 <nil>")
	p11Within(t, "Stop", stopped)
	p11Check(t, p11State(m), "running=false port=31010 reconnects=0 addr=127.0.0.1:31010")
}

var p11WantReconnectLog = []string{
	"INFO Found ArgoCD server pod component=portforward pod=pod-a namespace=argocd",
	"INFO Port-forward established component=portforward localPort=31001 targetPort=8080",
	"WARN Port-forward disconnected component=portforward err=\"exit status 3\"",
	"INFO Attempting to reconnect component=portforward attempt=1",
	"INFO Port-forward established component=portforward localPort=31002 targetPort=8080",
	"INFO Reconnected successfully component=portforward port=31002",
}

func TestChar_P11_ReconnectAfterDelay(t *testing.T) {
	logs := p11CaptureLog(t)
	p11SetDelay(t, 400*time.Millisecond)
	fake := p11NewFake(t, []string{"ok pod-a", "ok pod-b"}, []string{"readyexit 31001", "ready 31002"})
	events := &p11Events{}
	var m *Manager
	m = p11Manager(t, Options{OnReconnect: func(port int) { events.add(fmt.Sprintf("reconnect %d running=%v", port, m.IsRunning())) }})
	began := time.Now()
	p11Check(t, p11Start(t, context.Background(), m), "31001 <nil>")
	p11WaitFor(t, "reconnect", func() bool { list, _ := events.get(); return len(list) > 0 })
	list, at := events.get()
	p11CheckLines(t, list, []string{"reconnect 31002 running=true"})
	p11Check(t, fmt.Sprint(at[0].Sub(began) >= 400*time.Millisecond), "true")
	p11Check(t, p11State(m), "running=true port=31002 reconnects=0 addr=127.0.0.1:31002")
	p11CheckLines(t, fake.calls(t), []string{
		p11GetArgs, "port-forward -n argocd pod-a :8080", p11GetArgs, "port-forward -n argocd pod-b :8080",
	})
	p11CheckLines(t, logs.lines(), p11WantReconnectLog)
}

var p11ResetPortForwardModes = append(append(append([]string{"readyexit 31000"}, p11Repeat("exit", 4)...), "readyexit 31005"), "exit")

func TestChar_P11_ReconnectCountResetsAfterSuccess(t *testing.T) {
	logs := p11CaptureLog(t)
	p11SetDelay(t, time.Millisecond)
	fake := p11NewFake(t, []string{"ok pod-a"}, p11ResetPortForwardModes)
	events := &p11Events{}
	var m *Manager
	m = p11Manager(t, Options{
		OnReconnect:  func(port int) { events.add(fmt.Sprintf("reconnect %d running=%v", port, m.IsRunning())) },
		OnDisconnect: func(err error) { events.add(fmt.Sprintf("disconnect %v running=%v", err, m.IsRunning())) },
	})
	p11Check(t, p11Start(t, context.Background(), m), "31000 <nil>")
	p11WaitFor(t, "disconnect", func() bool { list, _ := events.get(); return len(list) == 2 })
	p11WaitMonitorDone(t, m)
	list, _ := events.get()
	p11CheckLines(t, list, []string{"reconnect 31005 running=true", "disconnect port-forward failed after 5 reconnection attempts running=false"})
	p11Check(t, p11State(m), "running=false port=31005 reconnects=6 addr=127.0.0.1:31005")
	p11Check(t, fmt.Sprint(len(fake.calls(t))), "22")
	p11CheckLines(t, logs.lines(), p11WantResetLog)
}

func TestChar_P11_GiveUpWhenPodLookupFails(t *testing.T) {
	logs := p11CaptureLog(t)
	p11SetDelay(t, time.Millisecond)
	fake := p11NewFake(t, append(append([]string{"ok pod-a"}, p11Repeat("fail", 5)...), "ok pod-c"), []string{"readyexit 31001", "ready 31009"})
	m := p11Manager(t, Options{})
	p11Check(t, p11Start(t, context.Background(), m), "31001 <nil>")
	p11WaitFor(t, "give up", func() bool { return !m.IsRunning() })
	p11WaitMonitorDone(t, m)
	p11Check(t, p11State(m), "running=false port=31001 reconnects=6 addr=127.0.0.1:31001")
	p11CheckLines(t, fake.calls(t), append([]string{p11GetArgs, "port-forward -n argocd pod-a :8080"}, p11Repeat(p11GetArgs, 5)...))
	p11CheckLines(t, logs.lines(), p11WantGiveUpLog)
	p11Check(t, p11Start(t, context.Background(), m), "31009 <nil>")
	p11Check(t, p11State(m), "running=true port=31009 reconnects=0 addr=127.0.0.1:31009")
}

func TestChar_P11_StopDuringReconnectDelay(t *testing.T) {
	logs := p11CaptureLog(t)
	p11SetDelay(t, time.Hour)
	fake := p11NewFake(t, []string{"ok pod-a"}, []string{"readyexit 31001"})
	m := p11Manager(t, Options{})
	p11Check(t, p11Start(t, context.Background(), m), "31001 <nil>")
	p11WaitFor(t, "reconnect attempt", func() bool { return strings.Contains(logs.all(), "Attempting to reconnect") })
	p11StopWithin(t, m)
	p11Check(t, p11State(m), "running=false port=31001 reconnects=1 addr=127.0.0.1:31001")
	p11Check(t, fmt.Sprint(len(fake.calls(t))), "2")
	p11CheckLines(t, logs.lines(), p11WantStopInDelayLog)
}

func TestChar_P11_StopDuringReconnectPodLookup(t *testing.T) {
	logs := p11CaptureLog(t)
	p11SetDelay(t, time.Millisecond)
	fake := p11NewFake(t, []string{"ok pod-a", "gatedfail"}, []string{"readyexit 31001"})
	m := p11Manager(t, Options{})
	p11Check(t, p11Start(t, context.Background(), m), "31001 <nil>")
	fake.waitCalls(t, 3)
	stopped := make(chan struct{})
	go func() {
		m.Stop()
		close(stopped)
	}()
	p11WaitFor(t, "stop", func() bool { return !m.IsRunning() })
	fake.release(t)
	p11Within(t, "Stop", stopped)
	p11Check(t, p11State(m), "running=false port=31001 reconnects=1 addr=127.0.0.1:31001")
	p11Check(t, fmt.Sprint(len(fake.calls(t))), "3")
	p11CheckLines(t, logs.lines(), p11WantStopInLookupLog)
}

func TestChar_P11_StopDuringReconnectPortForward(t *testing.T) {
	logs := p11CaptureLog(t)
	p11SetDelay(t, time.Millisecond)
	fake := p11NewFake(t, []string{"ok pod-a", "ok pod-b"}, []string{"readyexit 31001", "gated 31002"})
	events := &p11Events{}
	m := p11Manager(t, Options{OnReconnect: func(port int) { events.add(fmt.Sprint(port)) }})
	p11Check(t, p11Start(t, context.Background(), m), "31001 <nil>")
	fake.waitCalls(t, 4)
	stopped := make(chan struct{})
	go func() {
		m.Stop()
		close(stopped)
	}()
	p11WaitFor(t, "stop", func() bool { return !m.IsRunning() })
	fake.release(t)
	p11Within(t, "Stop", stopped)
	p11Check(t, p11State(m), "running=false port=31001 reconnects=1 addr=127.0.0.1:31001")
	p11Check(t, fmt.Sprint(p11Gone(fake.pid(t, 3)), len(fake.calls(t))), "true 4")
	list, _ := events.get()
	p11CheckLines(t, list, nil)
	p11CheckLines(t, logs.lines(), p11WantStopInPortForwardLog)
}

var p11WantResetLog = []string{
	"INFO Found ArgoCD server pod component=portforward pod=pod-a namespace=argocd",
	"INFO Port-forward established component=portforward localPort=31000 targetPort=8080",
	"WARN Port-forward disconnected component=portforward err=\"exit status 3\"",
	"INFO Attempting to reconnect component=portforward attempt=1",
	"WARN Failed to reconnect component=portforward err=\"kubectl port-forward exited without providing port\"",
	"WARN Port-forward disconnected component=portforward err=\"exec: Wait was already called\"",
	"INFO Attempting to reconnect component=portforward attempt=2",
	"WARN Failed to reconnect component=portforward err=\"kubectl port-forward exited without providing port\"",
	"WARN Port-forward disconnected component=portforward err=\"exec: Wait was already called\"",
	"INFO Attempting to reconnect component=portforward attempt=3",
	"WARN Failed to reconnect component=portforward err=\"kubectl port-forward exited without providing port\"",
	"WARN Port-forward disconnected component=portforward err=\"exec: Wait was already called\"",
	"INFO Attempting to reconnect component=portforward attempt=4",
	"WARN Failed to reconnect component=portforward err=\"kubectl port-forward exited without providing port\"",
	"WARN Port-forward disconnected component=portforward err=\"exec: Wait was already called\"",
	"INFO Attempting to reconnect component=portforward attempt=5",
	"INFO Port-forward established component=portforward localPort=31005 targetPort=8080",
	"INFO Reconnected successfully component=portforward port=31005",
	"WARN Port-forward disconnected component=portforward err=\"exit status 3\"",
	"INFO Attempting to reconnect component=portforward attempt=1",
	"WARN Failed to reconnect component=portforward err=\"kubectl port-forward exited without providing port\"",
	"WARN Port-forward disconnected component=portforward err=\"exec: Wait was already called\"",
	"INFO Attempting to reconnect component=portforward attempt=2",
	"WARN Failed to reconnect component=portforward err=\"kubectl port-forward exited without providing port\"",
	"WARN Port-forward disconnected component=portforward err=\"exec: Wait was already called\"",
	"INFO Attempting to reconnect component=portforward attempt=3",
	"WARN Failed to reconnect component=portforward err=\"kubectl port-forward exited without providing port\"",
	"WARN Port-forward disconnected component=portforward err=\"exec: Wait was already called\"",
	"INFO Attempting to reconnect component=portforward attempt=4",
	"WARN Failed to reconnect component=portforward err=\"kubectl port-forward exited without providing port\"",
	"WARN Port-forward disconnected component=portforward err=\"exec: Wait was already called\"",
	"INFO Attempting to reconnect component=portforward attempt=5",
	"WARN Failed to reconnect component=portforward err=\"kubectl port-forward exited without providing port\"",
	"WARN Port-forward disconnected component=portforward err=\"exec: Wait was already called\"",
	"ERRO Max reconnection attempts reached component=portforward",
}

var p11WantGiveUpLog = []string{
	"INFO Found ArgoCD server pod component=portforward pod=pod-a namespace=argocd",
	"INFO Port-forward established component=portforward localPort=31001 targetPort=8080",
	"WARN Port-forward disconnected component=portforward err=\"exit status 3\"",
	"INFO Attempting to reconnect component=portforward attempt=1",
	"WARN Failed to find pod for reconnection component=portforward",
	"  err=",
	"  │ kubectl error: error: forbidden",
	"WARN Port-forward disconnected component=portforward err=\"exec: Wait was already called\"",
	"INFO Attempting to reconnect component=portforward attempt=2",
	"WARN Failed to find pod for reconnection component=portforward",
	"  err=",
	"  │ kubectl error: error: forbidden",
	"WARN Port-forward disconnected component=portforward err=\"exec: Wait was already called\"",
	"INFO Attempting to reconnect component=portforward attempt=3",
	"WARN Failed to find pod for reconnection component=portforward",
	"  err=",
	"  │ kubectl error: error: forbidden",
	"WARN Port-forward disconnected component=portforward err=\"exec: Wait was already called\"",
	"INFO Attempting to reconnect component=portforward attempt=4",
	"WARN Failed to find pod for reconnection component=portforward",
	"  err=",
	"  │ kubectl error: error: forbidden",
	"WARN Port-forward disconnected component=portforward err=\"exec: Wait was already called\"",
	"INFO Attempting to reconnect component=portforward attempt=5",
	"WARN Failed to find pod for reconnection component=portforward",
	"  err=",
	"  │ kubectl error: error: forbidden",
	"WARN Port-forward disconnected component=portforward err=\"exec: Wait was already called\"",
	"ERRO Max reconnection attempts reached component=portforward",
}

var p11WantStopInDelayLog = []string{
	"INFO Found ArgoCD server pod component=portforward pod=pod-a namespace=argocd",
	"INFO Port-forward established component=portforward localPort=31001 targetPort=8080",
	"WARN Port-forward disconnected component=portforward err=\"exit status 3\"",
	"INFO Attempting to reconnect component=portforward attempt=1",
	"INFO Port-forward stopped component=portforward",
}

var p11WantStopInLookupLog = []string{
	"INFO Found ArgoCD server pod component=portforward pod=pod-a namespace=argocd",
	"INFO Port-forward established component=portforward localPort=31001 targetPort=8080",
	"WARN Port-forward disconnected component=portforward err=\"exit status 3\"",
	"INFO Attempting to reconnect component=portforward attempt=1",
	"WARN Failed to find pod for reconnection component=portforward",
	"  err=",
	"  │ kubectl error: error: gone",
	"INFO Port-forward stopped component=portforward",
}

var p11WantStopInPortForwardLog = []string{
	"INFO Found ArgoCD server pod component=portforward pod=pod-a namespace=argocd",
	"INFO Port-forward established component=portforward localPort=31001 targetPort=8080",
	"WARN Port-forward disconnected component=portforward err=\"exit status 3\"",
	"INFO Attempting to reconnect component=portforward attempt=1",
	"INFO Port-forward established component=portforward localPort=31002 targetPort=8080",
	"INFO Port-forward stopped component=portforward",
}

func TestChar_P11_PipeErrors(t *testing.T) {
	cases := map[int]string{
		1: "true 0 failed to create stdout pipe: pipe2: too many open files",
		3: "true 0 failed to create stderr pipe: pipe2: too many open files",
	}
	for free, want := range cases {
		t.Run(strconv.Itoa(free), func(t *testing.T) {
			t.Setenv("PATH", t.TempDir())
			m := NewManager(Options{})
			p11Check(t, p11StartWithFDLimit(t, m, free), want)
		})
	}
}

func p11StartWithFDLimit(t *testing.T, m *Manager, free int) string {
	t.Helper()
	var old syscall.Rlimit
	p11Must(t, syscall.Getrlimit(syscall.RLIMIT_NOFILE, &old))
	fds := p11LowestFreeFDs(t, free)
	limit := old
	limit.Cur = uint64(fds[free-1])
	p11Must(t, syscall.Setrlimit(syscall.RLIMIT_NOFILE, &limit))
	cmd, port, err := m.startPortForward(context.Background(), "pod-a")
	p11Must(t, syscall.Setrlimit(syscall.RLIMIT_NOFILE, &old))
	return fmt.Sprint(cmd == nil, " ", port, " ", err)
}

func p11LowestFreeFDs(t *testing.T, n int) []int {
	t.Helper()
	var files []*os.File
	var fds []int
	for range n {
		f, err := os.Open(os.DevNull)
		p11Must(t, err)
		files = append(files, f)
		fds = append(fds, int(f.Fd()))
	}
	for _, f := range files {
		f.Close()
	}
	return fds
}

func TestChar_P11_ReconnectWithoutCallback(t *testing.T) {
	p11SetDelay(t, time.Millisecond)
	fake := p11NewFake(t, []string{"ok pod-a"}, []string{"readyexit 31001", "ready 31002"})
	m := p11Manager(t, Options{})
	p11Check(t, p11Start(t, context.Background(), m), "31001 <nil>")
	p11WaitFor(t, "reconnect", func() bool { return m.LocalPort() == 31002 })
	time.Sleep(200 * time.Millisecond)
	p11Check(t, p11State(m), "running=true port=31002 reconnects=0 addr=127.0.0.1:31002")
	p11Check(t, fmt.Sprint(len(fake.calls(t)), p11Alive(fake.pid(t, 3))), "4 true")
}
