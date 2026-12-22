//go:build e2e && unix

package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"
)

const m1DemoApp = `{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"}}}`

const m1TreeNodes = `{"kind":"Service","name":"stable-svc","namespace":"default","version":"v1","uid":"svc-s","status":"Synced"},{"kind":"Service","name":"alpha-svc","namespace":"default","version":"v1","uid":"svc-a","status":"Synced"}`

const m1ArgonautConfig = "[updates]\ncheck_enabled = false\n\n[http_timeouts]\nrequest_timeout = \"7s\"\n"

var m1LogStamp = regexp.MustCompile(`(?m)^\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2} `)

var m1LogName = regexp.MustCompile(`a9s-\d+\.log`)

var m1TTYError = regexp.MustCompile(`(open /dev/tty: )[^\n]*`)

var m1LocalPort = regexp.MustCompile(`localPort=\d+`)

var m1StartupLogs = []string{
	"Argo CD Apps started component=app",
	"Applied request timeout component=app",
	"Loading Argo CD config… component=app",
	"Port-forward mode detected, starting kubectl port-forward component=app",
	"Port-forward established component=app",
	"ArgoCD core installation detected component=app",
	"Could not load Argo CD config component=app",
	"Please run 'argocd login' to configure and authenticate component=app",
	"Loaded Argo CD config component=app",
	"Could not load config, using defaults component=app",
	"Failed to load certificate pool component=tls",
	"Loading client certificate for mutual TLS authentication component=tls",
	"Failed to load client certificate component=tls",
	"Client certificate loaded successfully component=tls",
	"Incomplete client certificate configuration - both --client-cert and --client-cert-key are required component=tls",
	"TLS trust configured component=tls",
	"Port-forward stopped component=portforward",
}

type m1Result struct {
	code   int
	stdout string
	stderr string
	log    string
}

type m1Norm map[string]string

func m1Normalize(s string, norm m1Norm) string {
	for from, to := range norm {
		if from != "" {
			s = strings.ReplaceAll(s, from, to)
		}
	}
	s = m1LogName.ReplaceAllString(s, "a9s-<n>.log")
	s = m1LocalPort.ReplaceAllString(s, "localPort=<port>")
	return m1TTYError.ReplaceAllString(s, "${1}<os error>")
}

func m1Workspace(t *testing.T) string {
	t.Helper()
	ws := t.TempDir()
	for _, dir := range []string{"tmp", ".config/argocd", ".config/argonaut"} {
		if err := os.MkdirAll(filepath.Join(ws, dir), 0o755); err != nil {
			t.Fatalf("workspace: %v", err)
		}
	}
	return ws
}

func m1ArgocdPath(ws string) string {
	return filepath.Join(ws, ".config", "argocd", "config")
}

func m1ArgonautPath(ws string) string {
	return filepath.Join(ws, ".config", "argonaut", "config.toml")
}

func m1Write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func m1Read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func m1BaseEnv(ws string) []string {
	return []string{
		"HOME=" + ws,
		"TMPDIR=" + filepath.Join(ws, "tmp"),
		"ARGONAUT_CONFIG=" + m1ArgonautPath(ws),
		"XDG_CONFIG_HOME=",
		"ARGOCD_CONFIG=",
		"ARGOCD_CONFIG_DIR=",
		"SSL_CERT_FILE=",
		"SSL_CERT_DIR=",
		"ARGONAUT_E2E=1",
		"ARGONAUT_LOG_LEVEL=DEBUG",
		"TERM=xterm-256color",
		"LC_ALL=C",
		"LANG=C",
	}
}

func m1CoverBin() (string, []string) {
	bin := os.Getenv("ARGONAUT_COVER_BIN")
	dir := os.Getenv("ARGONAUT_COVER_DIR")
	if bin == "" || dir == "" {
		return "", nil
	}
	return bin, []string{"GOCOVERDIR=" + dir}
}

func m1Exec(t *testing.T, ws string, c m1Case) m1Result {
	t.Helper()
	args, env := m1Expand(c.args, ws), m1Expand(c.env, ws)
	if err := ensureBinary(t); err != nil {
		t.Fatalf("binary: %v", err)
	}
	bin := binPath
	cover, coverEnv := m1CoverBin()
	if cover != "" {
		bin = cover
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = ws
	cmd.Env = mergeEnv(mergeEnv(mergeEnv(os.Environ(), m1BaseEnv(ws)), env), coverEnv)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if _, ok := err.(*exec.ExitError); err != nil && !ok {
		t.Fatalf("run %v: %v", args, err)
	}
	return m1Result{code: cmd.ProcessState.ExitCode(), stdout: stdout.String(), stderr: stderr.String(), log: m1StartupLog(t, ws)}
}

func m1StartupLog(t *testing.T, ws string) string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(ws, "tmp", "a9s-*.log"))
	if len(files) == 0 {
		return "(no log file)\n"
	}
	if len(files) > 1 {
		t.Fatalf("want 1 log file, got %v", files)
	}
	var out strings.Builder
	for _, line := range strings.Split(m1Read(t, files[0]), "\n") {
		if !m1IsStartupLog(line) {
			continue
		}
		if !m1LogStamp.MatchString(line) {
			out.WriteString("(no timestamp) ")
		}
		out.WriteString(m1LogStamp.ReplaceAllString(line, "") + "\n")
	}
	return out.String()
}

func m1IsStartupLog(line string) bool {
	for _, msg := range m1StartupLogs {
		if strings.Contains(line, " "+msg) {
			return true
		}
	}
	return false
}

func (r m1Result) transcript(title string, norm m1Norm) string {
	stderr := m1LogStamp.ReplaceAllString(r.stderr, "")
	return m1Normalize(fmt.Sprintf("=== %s\nexit: %d\n--- stdout\n%s--- stderr\n%s--- log\n%s", title, r.code, r.stdout, stderr, r.log), norm)
}

func m1Golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "char_m1_"+name+".golden")
	want, err := os.ReadFile(path)
	if err != nil && os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatalf("write golden: %v", err)
		}
		return
	}
	if err != nil {
		t.Fatalf("read golden %s: %v (set UPDATE_GOLDEN=1 to create)", path, err)
	}
	if string(want) != got {
		t.Fatalf("golden %s differs\n--- got\n%s\n--- want\n%s", path, got, want)
	}
}

type m1Case struct {
	name string
	args []string
	env  []string
	prep func(t *testing.T, ws string)
}

func m1Expand(list []string, ws string) []string {
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = strings.ReplaceAll(s, "<ws>", ws)
	}
	return out
}

func m1RunCases(t *testing.T, golden string, cases []m1Case) {
	t.Helper()
	var all strings.Builder
	for _, c := range cases {
		ws := m1Workspace(t)
		m1Write(t, m1ArgonautPath(ws), m1ArgonautConfig)
		if c.prep != nil {
			c.prep(t, ws)
		}
		res := m1Exec(t, ws, c)
		all.WriteString(res.transcript(c.name+": "+strings.Join(c.args, " "), m1Norm{ws: "<ws>"}))
	}
	m1Golden(t, golden, all.String())
}

func m1ArgoYAML(server, serverOpts, user string) string {
	var y strings.Builder
	y.WriteString("contexts:\n  - name: main\n    server: " + server + "\n    user: main-user\n")
	y.WriteString("servers:\n  - server: " + server + "\n" + serverOpts)
	y.WriteString("users:\n  - name: main-user\n" + user)
	y.WriteString("current-context: main\n")
	return y.String()
}

func m1WriteArgo(yaml string) func(t *testing.T, ws string) {
	return func(t *testing.T, ws string) {
		m1Write(t, m1ArgocdPath(ws), yaml)
	}
}

func m1WriteAt(rel, content string) func(t *testing.T, ws string) {
	return func(t *testing.T, ws string) {
		m1Write(t, filepath.Join(ws, rel), content)
	}
}

func m1Prep(steps ...func(t *testing.T, ws string)) func(t *testing.T, ws string) {
	return func(t *testing.T, ws string) {
		for _, step := range steps {
			step(t, ws)
		}
	}
}

func m1ArgonautToml(content string) func(t *testing.T, ws string) {
	return func(t *testing.T, ws string) {
		m1Write(t, m1ArgonautPath(ws), content)
	}
}

func m1Certs(t *testing.T, ws string) {
	t.Helper()
	dir := generateTLSCertificates(t)
	for _, name := range []string{"ca.pem", "server.crt", "server.key", "client.crt", "client.key"} {
		m1Write(t, filepath.Join(ws, "certs", name), m1Read(t, filepath.Join(dir, name)))
	}
	m1Write(t, filepath.Join(ws, "cadir", "ca.pem"), m1Read(t, filepath.Join(dir, "ca.pem")))
	m1Write(t, filepath.Join(ws, "empty.pem"), "")
}

func m1MockKubectl(podName string) func(t *testing.T, ws string) {
	return func(t *testing.T, ws string) {
		opts := DefaultMockKubectlOptions()
		opts.PodName = podName
		createMockKubectl(t, ws, opts)
	}
}

func m1EmptyBin(t *testing.T, ws string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(ws, "emptybin"), 0o755); err != nil {
		t.Fatalf("emptybin: %v", err)
	}
}

const m1Plain = "    plain-text: true\n"

const m1Token = "    auth-token: tok-main\n"

const m1Started = "INFO Argo CD Apps started component=app version=dev logFile=<ws>/tmp/a9s-<n>.log\n"

func TestChar_M1_HelpOutput(t *testing.T) {
	t.Parallel()
	var help string
	for _, args := range [][]string{{"--help"}, {"-h"}, {"-help"}, {"--help=true"}, {"--theme=nord", "--help"}} {
		ws := m1Workspace(t)
		res := m1Exec(t, ws, m1Case{args: args})
		if res.code != 0 || res.stderr != "" {
			t.Fatalf("%v: exit %d, stderr %q", args, res.code, res.stderr)
		}
		if help == "" {
			help = res.stdout
			m1Golden(t, "help", help)
		}
		if res.stdout != help {
			t.Fatalf("%v: help differs from --help:\n%s", args, res.stdout)
		}
		if got := m1Normalize(res.log, m1Norm{ws: "<ws>"}); got != m1Started {
			t.Fatalf("%v: log %q", args, got)
		}
	}
}

func TestChar_M1_VersionAndFlagErrors(t *testing.T) {
	t.Parallel()
	m1RunCases(t, "flags", []m1Case{
		{name: "version", args: []string{"--version"}},
		{name: "version single dash", args: []string{"-version"}},
		{name: "version before help", args: []string{"--version", "--help"}},
		{name: "help before version", args: []string{"--help", "--version"}},
		{name: "version false", args: []string{"--version=false", "--help"}},
		{name: "unknown flag", args: []string{"--nope"}},
		{name: "unknown flag before version", args: []string{"--nope", "--version"}},
		{name: "positional args stop parsing", args: []string{"--version", "extra", "--nope"}},
		{name: "bad bool", args: []string{"--version=maybe"}},
		{name: "bad help bool", args: []string{"--help=x"}},
		{name: "missing value theme", args: []string{"--theme"}},
		{name: "missing value argocd-config", args: []string{"--argocd-config"}},
		{name: "missing value config", args: []string{"--config"}},
		{name: "missing value ca-cert", args: []string{"--ca-cert"}},
		{name: "missing value ca-path", args: []string{"--ca-path"}},
		{name: "missing value cacert", args: []string{"--cacert"}},
		{name: "missing value capath", args: []string{"--capath"}},
		{name: "missing value client-cert", args: []string{"--client-cert"}},
		{name: "missing value client-cert-key", args: []string{"--client-cert-key"}},
		{name: "log file not creatable", args: []string{"--version"}, env: []string{"TMPDIR=<ws>/missing"}},
		{name: "log file not creatable logs to stderr", args: []string{"--ca-cert=<ws>/missing.pem"}, env: []string{"TMPDIR=<ws>/missing"}},
	})
}

func TestChar_M1_LogLevels(t *testing.T) {
	t.Parallel()
	var cases []m1Case
	for _, level := range []string{"DEBUG", "debug", "", "INFO", "bogus", "WARN", "warn", "ERROR", "FATAL", "fatal"} {
		cases = append(cases, m1Case{
			name: "level " + level,
			args: []string{"--client-cert=<ws>/only-cert.pem"},
			env:  []string{"ARGONAUT_LOG_LEVEL=" + level},
			prep: m1ArgonautToml("this is [not toml\n"),
		})
	}
	m1RunCases(t, "log_levels", cases)
}

func TestChar_M1_StartupWithoutTerminal(t *testing.T) {
	t.Parallel()
	server := "argocd.example.com:8443"
	m1RunCases(t, "no_terminal", []m1Case{
		{name: "missing argocd config at default path"},
		{name: "missing argocd config at flag path", args: []string{"--argocd-config=<ws>/nowhere/config"}},
		{name: "loaded from default path", prep: m1WriteArgo(m1ArgoYAML(server, m1Plain, m1Token))},
		{name: "loaded from ARGOCD_CONFIG", env: []string{"ARGOCD_CONFIG=<ws>/env/config"}, prep: m1WriteAt("env/config", m1ArgoYAML("env.example.com", "    insecure: true\n", m1Token))},
		{name: "loaded from ARGOCD_CONFIG_DIR", env: []string{"ARGOCD_CONFIG_DIR=<ws>/envdir"}, prep: m1WriteAt("envdir/config", m1ArgoYAML("dir.example.com", m1Plain, m1Token))},
		{name: "flag wins over ARGOCD_CONFIG", args: []string{"--argocd-config=<ws>/flag/config"}, env: []string{"ARGOCD_CONFIG=<ws>/env/config"}, prep: m1Prep(
			m1WriteAt("env/config", m1ArgoYAML("env.example.com", m1Plain, m1Token)),
			m1WriteAt("flag/config", m1ArgoYAML("flag.example.com", m1Plain, m1Token)))},
		{name: "config alias", args: []string{"--config=<ws>/alias/config"}, prep: m1WriteAt("alias/config", m1ArgoYAML("alias.example.com", m1Plain, m1Token))},
		{name: "last config flag wins", args: []string{"--config=<ws>/alias/config", "--argocd-config=<ws>/flag/config"}, prep: m1Prep(
			m1WriteAt("alias/config", m1ArgoYAML("alias.example.com", m1Plain, m1Token)),
			m1WriteAt("flag/config", m1ArgoYAML("flag.example.com", m1Plain, m1Token)))},
		{name: "core mode without token", prep: m1WriteArgo(m1ArgoYAML(server, "    core: true\n", ""))},
		{name: "core mode with token", prep: m1WriteArgo(m1ArgoYAML(server, "    core: true\n", m1Token))},
		{name: "core mode with unknown user", prep: m1WriteArgo(strings.Replace(m1ArgoYAML(server, "    core: true\n", m1Token), "  - name: main-user\n", "  - name: other-user\n", 1))},
		{name: "not core without token", prep: m1WriteArgo(m1ArgoYAML(server, m1Plain, ""))},
		{name: "port-forward without token", env: []string{"PATH=<ws>/bin:" + os.Getenv("PATH")}, prep: m1Prep(m1WriteArgo(m1ArgoYAML("port-forward", m1Plain, "")), m1MockKubectl(""))},
		{name: "unparsable argocd config", prep: m1WriteArgo("contexts: [\n")},
		{name: "unparsable argonaut config", prep: m1Prep(m1ArgonautToml("this is [not toml\n"), m1WriteArgo(m1ArgoYAML(server, m1Plain, m1Token)))},
		{name: "theme flag with unknown theme", args: []string{"--theme=no-such-theme"}, prep: m1WriteArgo(m1ArgoYAML(server, m1Plain, m1Token))},
	})
}

func TestChar_M1_TLSSetupWithoutTerminal(t *testing.T) {
	t.Parallel()
	m1RunCases(t, "tls", append(m1TLSFailureCases(), m1TLSSourceCases()...))
}

func m1TLSFailureCases() []m1Case {
	return []m1Case{
		{name: "missing ca-cert file", args: []string{"--ca-cert=<ws>/missing.pem"}, prep: m1Certs},
		{name: "ca-cert without certificates", args: []string{"--ca-cert=<ws>/empty.pem"}, prep: m1Certs},
		{name: "missing ca-path dir", args: []string{"--ca-path=<ws>/missing-dir"}, prep: m1Certs},
		{name: "missing SSL_CERT_FILE", env: []string{"SSL_CERT_FILE=<ws>/missing.pem"}, prep: m1Certs},
		{name: "bad client cert pair", args: []string{"--ca-cert=<ws>/certs/ca.pem", "--client-cert=<ws>/missing.crt", "--client-cert-key=<ws>/missing.key"}, prep: m1Certs},
		{name: "client key does not match", args: []string{"--client-cert=<ws>/certs/client.crt", "--client-cert-key=<ws>/certs/server.key"}, prep: m1Certs},
	}
}

func m1TLSSourceCases() []m1Case {
	return []m1Case{
		{name: "ca-cert", args: []string{"--ca-cert=<ws>/certs/ca.pem"}, prep: m1Certs},
		{name: "cacert alias", args: []string{"--cacert=<ws>/certs/ca.pem"}, prep: m1Certs},
		{name: "ca-path", args: []string{"--ca-path=<ws>/cadir"}, prep: m1Certs},
		{name: "capath alias", args: []string{"--capath=<ws>/cadir"}, prep: m1Certs},
		{name: "all sources and client cert", args: []string{"--ca-cert=<ws>/certs/ca.pem", "--ca-path=<ws>/cadir", "--client-cert=<ws>/certs/client.crt", "--client-cert-key=<ws>/certs/client.key"}, prep: m1Certs},
		{name: "client cert only", args: []string{"--client-cert=<ws>/certs/client.crt", "--client-cert-key=<ws>/certs/client.key"}, prep: m1Certs},
		{name: "client cert without key", args: []string{"--client-cert=<ws>/certs/client.crt"}, prep: m1Certs},
		{name: "client key only", args: []string{"--client-cert-key=<ws>/certs/client.key"}, prep: m1Certs},
		{name: "client key without cert", args: []string{"--ca-path=<ws>/cadir", "--client-cert-key=<ws>/certs/client.key"}, prep: m1Certs},
		{name: "SSL_CERT_FILE only", env: []string{"SSL_CERT_FILE=<ws>/certs/ca.pem"}, prep: m1Certs},
		{name: "SSL_CERT_DIR only", env: []string{"SSL_CERT_DIR=<ws>/cadir"}, prep: m1Certs},
		{name: "no TLS options", prep: m1Certs},
	}
}

func TestChar_M1_PortForwardStartErrors(t *testing.T) {
	t.Parallel()
	pf := m1WriteArgo(m1ArgoYAML("port-forward", m1Plain, m1Token))
	path := "PATH=<ws>/bin:" + os.Getenv("PATH")
	m1RunCases(t, "port_forward_errors", []m1Case{
		{name: "kubectl missing", env: []string{"PATH=<ws>/emptybin"}, prep: m1Prep(pf, m1EmptyBin)},
		{name: "no ready pod", env: []string{path}, prep: m1Prep(pf, m1MockKubectl(""), m1ArgonautToml(m1ArgonautConfig+"\n[port_forward]\nnamespace = \"team-argo\"\n"))},
		{name: "no ready pod default namespace", env: []string{path}, prep: m1Prep(pf, m1MockKubectl(""))},
	})
}

func TestChar_M1_PortForwardNamespaceReachesKubectl(t *testing.T) {
	t.Parallel()
	ws := m1Workspace(t)
	m1Write(t, m1ArgonautPath(ws), m1ArgonautConfig+"\n[port_forward]\nnamespace = \"team-argo\"\n")
	m1WriteArgo(m1ArgoYAML("port-forward", m1Plain, m1Token))(t, ws)
	m1MockKubectl("")(t, ws)
	res := m1Exec(t, ws, m1Case{env: []string{"PATH=<ws>/bin:" + os.Getenv("PATH")}})
	if res.code != 1 {
		t.Fatalf("exit %d", res.code)
	}
	want := "version --client --output=json\nconfig current-context\nget pods -n team-argo -l app.kubernetes.io/name=argocd-server --field-selector=status.phase=Running -o jsonpath={.items[?(@.status.containerStatuses[0].ready==true)].metadata.name}\n"
	if got := m1Read(t, filepath.Join(ws, "kubectl_args.txt")); got != want {
		t.Fatalf("kubectl args:\n got: %q\nwant: %q", got, want)
	}
}

type m1TUIOpts struct {
	args           []string
	argo           func(t *testing.T, cfgPath string)
	extraConfig    string
	env            []string
	requestTimeout string
}

type m1TUI struct {
	t   *testing.T
	tf  *TUITestFramework
	ws  string
	cfg string
}

func m1StartTUI(t *testing.T, opts m1TUIOpts) *m1TUI {
	t.Helper()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	s := &m1TUI{t: t, tf: tf, ws: tf.workspace, cfg: cfgPath}
	if err := os.MkdirAll(filepath.Join(s.ws, "tmp"), 0o755); err != nil {
		t.Fatalf("tmp: %v", err)
	}
	if opts.argo != nil {
		opts.argo(t, cfgPath)
	}
	tf.extraConfig = opts.extraConfig
	tf.requestTimeout = opts.requestTimeout
	args := m1Expand(opts.args, s.ws)
	for i := range args {
		args[i] = strings.ReplaceAll(args[i], "<cfg>", cfgPath)
	}
	if err := tf.StartAppArgs(args, s.env(opts.env)...); err != nil {
		t.Fatalf("start app: %v", err)
	}
	return s
}

func (s *m1TUI) env(extra []string) []string {
	env := append([]string{
		"TMPDIR=" + filepath.Join(s.ws, "tmp"),
		"ARGONAUT_LOG_LEVEL=DEBUG",
		"ARGOCD_CONFIG=",
		"ARGOCD_CONFIG_DIR=",
		"SSL_CERT_FILE=",
		"SSL_CERT_DIR=",
		"COLORTERM=truecolor",
		"NO_COLOR=",
	}, m1Expand(extra, s.ws)...)
	if cover, coverEnv := m1CoverBin(); cover != "" {
		s.tf.binOverride = cover
		env = append(env, coverEnv...)
	}
	return env
}

func (s *m1TUI) waitScreen(want string) {
	s.t.Helper()
	if !s.tf.WaitForScreen(want, 10*time.Second) {
		s.t.Fatalf("screen never showed %q:\n%s", want, s.tf.Screen())
	}
}

func (s *m1TUI) command(text string) {
	s.t.Helper()
	s.waitScreen("Ready")
	for attempt := 0; attempt < 5; attempt++ {
		if s.typeCommand(text) {
			_ = s.tf.Enter()
			return
		}
	}
	s.t.Fatalf("command %q never typed:\n%s", text, s.tf.Screen())
}

func (s *m1TUI) typeCommand(text string) bool {
	if !strings.Contains(s.tf.Screen(), "│ > ") {
		_ = s.tf.Send(":")
	}
	if !s.tf.WaitForScreen("│ > ", 3*time.Second) {
		return false
	}
	_ = s.tf.Send(text)
	if s.tf.WaitForScreen("│ > "+text, 3*time.Second) {
		return true
	}
	if strings.Contains(s.tf.Screen(), "│ > ") {
		_ = s.tf.Send(strings.Repeat("\x7f", len(text)+2))
	}
	return false
}

func (s *m1TUI) waitExit(code int) {
	s.t.Helper()
	done := make(chan struct{})
	go func() {
		_ = s.tf.cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		s.t.Fatalf("app did not exit:\n%s", s.tf.Screen())
	}
	if got := s.tf.cmd.ProcessState.ExitCode(); got != code {
		s.t.Fatalf("exit code %d, want %d\n%s", got, code, s.tf.SnapshotPlain())
	}
}

func (s *m1TUI) quitCommand() {
	s.t.Helper()
	s.command("q")
	s.waitExit(0)
}

func (s *m1TUI) quitKey() {
	s.t.Helper()
	_ = s.tf.Send("q")
	s.waitExit(0)
}

func (s *m1TUI) wantLog(norm m1Norm, want string) {
	s.t.Helper()
	norm[s.ws] = "<ws>"
	if got := m1Normalize(m1StartupLog(s.t, s.ws), norm); got != want {
		s.t.Fatalf("startup log:\n got: %s\nwant: %s", got, want)
	}
}

func (s *m1TUI) screenOrder(first, second string) {
	s.t.Helper()
	screen := s.tf.Screen()
	i, j := strings.Index(screen, first), strings.Index(screen, second)
	if i < 0 || j < 0 || i > j {
		s.t.Fatalf("want %q above %q:\n%s", first, second, screen)
	}
}

func m1Server(t *testing.T, nodes string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(m1Mux(nodes))
	t.Cleanup(srv.Close)
	return srv
}

func m1Mux(nodes string) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("{}"))
	})
	mux.HandleFunc("/api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(wrapListResponse("["+m1DemoApp+"]", "1000")))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":"e2e"}`))
	})
	mux.HandleFunc("/api/v1/applications/demo/resource-tree", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"nodes":[` + nodes + "]}"))
	})
	mux.HandleFunc("/api/v1/stream/applications", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
	})
	return mux
}

type m1TLSVersions struct {
	min uint16
	max uint16
}

func m1TLSServer(t *testing.T, certDir string, versions m1TLSVersions) *httptest.Server {
	t.Helper()
	cert, err := tls.LoadX509KeyPair(filepath.Join(certDir, "server.crt"), filepath.Join(certDir, "server.key"))
	if err != nil {
		t.Fatalf("server cert: %v", err)
	}
	srv := httptest.NewUnstartedServer(m1Mux(""))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: versions.min, MaxVersion: versions.max}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

func m1ArgoPlain(url string) func(t *testing.T, cfgPath string) {
	return func(t *testing.T, cfgPath string) {
		if err := WriteArgoConfig(cfgPath, url); err != nil {
			t.Fatalf("write config: %v", err)
		}
	}
}

func m1ArgoHTTPS(url string) func(t *testing.T, cfgPath string) {
	return func(t *testing.T, cfgPath string) {
		if err := WriteArgoConfigHTTPS(cfgPath, url); err != nil {
			t.Fatalf("write config: %v", err)
		}
	}
}

func m1WorkspaceOf(cfgPath string) string {
	return filepath.Dir(filepath.Dir(filepath.Dir(cfgPath)))
}

func m1ArgoElsewhere(write func(t *testing.T, cfgPath string), rel string) func(t *testing.T, cfgPath string) {
	return func(t *testing.T, cfgPath string) {
		target := filepath.Join(m1WorkspaceOf(cfgPath), rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		write(t, target)
	}
}

func m1TwoContexts(t *testing.T) func(t *testing.T, cfgPath string) {
	t.Helper()
	a := m1Server(t, "")
	b, _, err := MockArgoServerContextB()
	if err != nil {
		t.Fatalf("server b: %v", err)
	}
	t.Cleanup(b.Close)
	return func(t *testing.T, cfgPath string) {
		if err := WriteArgoConfigMultiContext(cfgPath, a.URL, b.URL); err != nil {
			t.Fatalf("write config: %v", err)
		}
	}
}

func m1ScreenLines(screen, substr string) string {
	var out strings.Builder
	for _, line := range strings.Split(screen, "\n") {
		if strings.Contains(line, substr) {
			out.WriteString(strings.TrimRight(line, " ") + "\n")
		}
	}
	return out.String()
}

func TestChar_M1_TUI_LoadedConfigFromDefaultPath(t *testing.T) {
	t.Parallel()
	srv := m1Server(t, "")
	s := m1StartTUI(t, m1TUIOpts{argo: m1ArgoPlain(srv.URL)})
	s.waitScreen("cluster-a")
	s.quitCommand()
	s.wantLog(m1Norm{srv.URL: "<srv>"}, m1Started+
		"DEBU Applied request timeout component=app timeout=2s\n"+
		"INFO Loading Argo CD config… component=app\n"+
		"INFO Loaded Argo CD config component=app server=<srv>\n")
}

func TestChar_M1_TUI_ContextSwitchUsesFlagConfigPath(t *testing.T) {
	t.Parallel()
	s := m1StartTUI(t, m1TUIOpts{argo: m1ArgoElsewhere(m1TwoContexts(t), "custom/argocd.yaml"), args: []string{"--argocd-config=<ws>/custom/argocd.yaml"}})
	s.waitScreen("cluster-a")
	s.command("context serverB")
	s.waitScreen("cluster-b")
	s.quitCommand()
}

func TestChar_M1_TUI_ContextListFromConfigAlias(t *testing.T) {
	t.Parallel()
	s := m1StartTUI(t, m1TUIOpts{argo: m1ArgoElsewhere(m1TwoContexts(t), "alias/argocd.yaml"), args: []string{"--config=<ws>/alias/argocd.yaml"}})
	s.waitScreen("cluster-a")
	s.command("context")
	s.waitScreen("serverB")
	m1Golden(t, "context_list", m1ScreenLines(s.tf.Screen(), "server"))
	s.quitCommand()
}

func TestChar_M1_TUI_ContextListFromDefaultPath(t *testing.T) {
	t.Parallel()
	s := m1StartTUI(t, m1TUIOpts{argo: m1TwoContexts(t)})
	s.waitScreen("cluster-a")
	s.command("context")
	s.waitScreen("serverB")
	m1Golden(t, "context_list", m1ScreenLines(s.tf.Screen(), "server"))
	s.quitCommand()
}

func TestChar_M1_TUI_AuthRequiredWhenConfigMissing(t *testing.T) {
	t.Parallel()
	s := m1StartTUI(t, m1TUIOpts{})
	s.waitScreen("q to quit")
	s.quitKey()
	s.wantLog(m1Norm{}, m1Started+
		"DEBU Applied request timeout component=app timeout=2s\n"+
		"INFO Loading Argo CD config… component=app\n"+
		"ERRO Could not load Argo CD config component=app err=\"failed to read CLI config: failed to read ArgoCD config from <ws>/.config/argocd/config: open <ws>/.config/argocd/config: no such file or directory\"\n"+
		"INFO Please run 'argocd login' to configure and authenticate component=app\n")
}

func TestChar_M1_TUI_UnparsableArgonautConfigWarns(t *testing.T) {
	t.Parallel()
	srv := m1Server(t, "")
	s := m1StartTUI(t, m1TUIOpts{argo: m1ArgoPlain(srv.URL), extraConfig: "this is [not toml"})
	s.waitScreen("Falling back to defaults")
	_ = s.tf.Send("q")
	if !waitUntil(t, func() bool { return !strings.Contains(s.tf.Screen(), "Falling back to defaults") }, 10*time.Second) {
		t.Fatalf("warning not dismissed:\n%s", s.tf.Screen())
	}
	s.quitCommand()
	s.wantLog(m1Norm{srv.URL: "<srv>"}, m1Started+
		"WARN Could not load config, using defaults component=app err=\"failed to parse config: toml: expected '=' after key\"\n"+
		"DEBU Applied request timeout component=app timeout=10s\n"+
		"INFO Loading Argo CD config… component=app\n"+
		"INFO Loaded Argo CD config component=app server=<srv>\n")
}

func TestChar_M1_TUI_CoreModeView(t *testing.T) {
	t.Parallel()
	s := m1StartTUI(t, m1TUIOpts{argo: func(t *testing.T, cfgPath string) {
		m1Write(t, cfgPath, m1ArgoYAML("kubernetes", "    core: true\n", ""))
	}})
	s.waitScreen("ArgoCD Core Installation Detected")
	s.quitKey()
}

func TestChar_M1_TUI_SortFromConfig(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, config, first, second string }{
		{"name desc", "[sort]\nfield = \"name\"\ndirection = \"desc\"", "stable-svc", "alpha-svc"},
		{"no sort", "", "alpha-svc", "stable-svc"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			srv := m1Server(t, m1TreeNodes)
			s := m1StartTUI(t, m1TUIOpts{argo: m1ArgoPlain(srv.URL), extraConfig: c.config})
			s.waitScreen("cluster-a")
			s.command("resources demo")
			s.waitScreen("alpha-svc")
			s.screenOrder(c.first, c.second)
			s.quitCommand()
		})
	}
}

func TestChar_M1_TUI_TrustedTLS(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		flag string
		max  uint16
	}{
		{"ca-cert", "--ca-cert=<certs>/ca.pem", 0},
		{"capath alias", "--capath=<certs>", 0},
		{"server at most TLS 1.2", "--cacert=<certs>/ca.pem", tls.VersionTLS12},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			certs := generateTLSCertificates(t)
			srv := m1TLSServer(t, certs, m1TLSVersions{tls.VersionTLS12, c.max})
			s := m1StartTUI(t, m1TUIOpts{argo: m1ArgoHTTPS(srv.URL), args: []string{"--argocd-config=<cfg>", strings.ReplaceAll(c.flag, "<certs>", certs)}})
			s.waitScreen("cluster-a")
			s.quitCommand()
		})
	}
}

func TestChar_M1_TUI_TLSBelowMinimumRejected(t *testing.T) {
	t.Parallel()
	certs := generateTLSCertificates(t)
	srv := m1TLSServer(t, certs, m1TLSVersions{tls.VersionTLS10, tls.VersionTLS11})
	s := m1StartTUI(t, m1TUIOpts{argo: m1ArgoHTTPS(srv.URL), args: []string{"--argocd-config=<cfg>", "--ca-cert=" + filepath.Join(certs, "ca.pem")}})
	s.waitScreen("Connection Error")
	s.quitKey()
}

func TestChar_M1_TUI_ClientCertificate(t *testing.T) {
	t.Parallel()
	certs := generateTLSCertificates(t)
	srv, err := MockArgoServerHTTPSWithClientAuth(filepath.Join(certs, "server.crt"), filepath.Join(certs, "server.key"), filepath.Join(certs, "ca.pem"))
	if err != nil {
		t.Fatalf("server: %v", err)
	}
	t.Cleanup(srv.Close)
	s := m1StartTUI(t, m1TUIOpts{argo: m1ArgoHTTPS(srv.URL), args: []string{
		"--argocd-config=<cfg>",
		"--ca-cert=" + filepath.Join(certs, "ca.pem"),
		"--client-cert=" + filepath.Join(certs, "client.crt"),
		"--client-cert-key=" + filepath.Join(certs, "client.key"),
	}})
	s.waitScreen("cluster-a")
	s.quitCommand()
}

func TestChar_M1_TUI_RequestTimeoutFromConfig(t *testing.T) {
	t.Parallel()
	srv, err := MockArgoServerSlow(500 * time.Millisecond)
	if err != nil {
		t.Fatalf("server: %v", err)
	}
	t.Cleanup(srv.Close)
	s := m1StartTUI(t, m1TUIOpts{argo: m1ArgoPlain(srv.URL), requestTimeout: "100ms"})
	s.waitScreen("timed out")
	s.quitKey()
}

func m1PortForwardArgo(t *testing.T, cfgPath string) {
	t.Helper()
	if err := WriteArgoConfigPortForward(cfgPath, "pf-token"); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

func TestChar_M1_TUI_PortForward(t *testing.T) {
	t.Parallel()
	srv, err := MockArgoServerAuth("pf-token")
	if err != nil {
		t.Fatalf("server: %v", err)
	}
	t.Cleanup(srv.Close)
	s := m1StartTUI(t, m1TUIOpts{
		argo: func(t *testing.T, cfgPath string) {
			m1PortForwardArgo(t, cfgPath)
			opts := DefaultMockKubectlOptions()
			opts.LocalPort = extractPortFromURL(srv.URL)
			createMockKubectl(t, m1WorkspaceOf(cfgPath), opts)
		},
		env: []string{"PATH=<ws>/bin:" + os.Getenv("PATH")},
	})
	s.waitScreen("cluster-a")
	s.quitCommand()
	s.wantLog(m1Norm{}, m1Started+
		"DEBU Applied request timeout component=app timeout=2s\n"+
		"INFO Loading Argo CD config… component=app\n"+
		"INFO Port-forward mode detected, starting kubectl port-forward component=app\n"+
		"INFO Port-forward established component=app localPort=<port> namespace=argocd\n"+
		"INFO Port-forward stopped component=portforward\n")
}

const m1FlakyKubectl = `#!/bin/bash
echo "$@" >> ARGS
case "$1" in
  version)
    echo '{}'
    ;;
  get)
    if [ -e STATE ]; then
      exit 1
    fi
    touch STATE
    echo argocd-server-abc123
    ;;
  port-forward)
    echo "Forwarding from 127.0.0.1:PORT -> 8080"
    sleep 0.1
    ;;
esac
`

func TestChar_M1_TUI_PortForwardLostExits(t *testing.T) {
	t.Parallel()
	srv := m1Server(t, "")
	s := m1StartTUI(t, m1TUIOpts{
		argo: func(t *testing.T, cfgPath string) {
			m1PortForwardArgo(t, cfgPath)
			ws := m1WorkspaceOf(cfgPath)
			script := strings.NewReplacer("ARGS", filepath.Join(ws, "kubectl_args.txt"), "STATE", filepath.Join(ws, "kubectl_state"), "PORT", fmt.Sprint(extractPortFromURL(srv.URL))).Replace(m1FlakyKubectl)
			m1Write(t, filepath.Join(ws, "bin", "kubectl"), script)
		},
		env: []string{"PATH=<ws>/bin:" + os.Getenv("PATH"), "ARGONAUT_PF_RECONNECT_DELAY=10ms"},
	})
	s.waitExit(1)
	if !strings.Contains(s.tf.SnapshotPlain(), "Error: port-forward connection lost: port-forward failed after 5 reconnection attempts\n") {
		t.Fatalf("no disconnect message:\n%q", s.tf.SnapshotPlain())
	}
}

const m1LessStub = `#!/bin/sh
cat > OUT.tmp
stty -a 0<&1 > MODE
mv OUT.tmp OUT
`

func TestChar_M1_TUI_LogsPagerReadsLogFile(t *testing.T) {
	t.Parallel()
	srv := m1Server(t, "")
	s := m1StartTUI(t, m1TUIOpts{argo: m1ArgoPlain(srv.URL), env: []string{"PATH=<ws>/stub:" + os.Getenv("PATH")}})
	out, mode := filepath.Join(s.ws, "pager.txt"), filepath.Join(s.ws, "pager-mode.txt")
	m1Write(t, filepath.Join(s.ws, "stub", "less"), strings.NewReplacer("OUT", out, "MODE", mode).Replace(m1LessStub))
	s.waitScreen("cluster-a")
	s.command("logs")
	if !waitUntil(t, func() bool { _, err := os.Stat(out); return err == nil }, 10*time.Second) {
		t.Fatalf("pager stub never ran:\n%s", s.tf.Screen())
	}
	text := ansiRe.ReplaceAllString(m1Read(t, out), "")
	if !strings.Contains(text, "--- Log Content ---") || !strings.Contains(text, " INFO Argo CD Apps started component=app version=dev logFile="+filepath.Join(s.ws, "tmp", "a9s-")) {
		t.Fatalf("pager text:\n%s", text)
	}
	if modeText := m1Read(t, mode); !strings.Contains(modeText, " icanon") || !strings.Contains(modeText, " echo ") {
		t.Fatalf("pager terminal was not released:\n%s", modeText)
	}
	s.quitCommand()
}

const m1DraculaDim = "\x1b[38;2;98;114;164m"

const m1NordDim = "\x1b[38;2;76;86;106m"

func TestChar_M1_TUI_Theme(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		config string
		flags  []string
		want   string
		absent string
	}{
		{"flag over config", "[appearance]\ntheme = \"nord\"", []string{"--theme=dracula"}, m1DraculaDim, m1NordDim},
		{"config only", "[appearance]\ntheme = \"dracula\"", nil, m1DraculaDim, m1NordDim},
		{"config nord", "[appearance]\ntheme = \"nord\"", nil, m1NordDim, m1DraculaDim},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			srv := m1Server(t, "")
			s := m1StartTUI(t, m1TUIOpts{argo: m1ArgoPlain(srv.URL), extraConfig: c.config, args: append([]string{"--argocd-config=<cfg>"}, c.flags...)})
			s.waitScreen("cluster-a")
			if !waitUntil(t, func() bool { return strings.Contains(s.tf.Snapshot(), c.want) }, 10*time.Second) {
				t.Fatalf("theme colour %q never drawn", c.want)
			}
			s.quitCommand()
			if strings.Contains(s.tf.Snapshot(), c.absent) {
				t.Fatalf("colour %q of the other theme was drawn", c.absent)
			}
		})
	}
}

func m1ExecReleased(t *testing.T, ws string, args ...string) m1Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, versionedBinPath, args...)
	cmd.Dir = ws
	cmd.Env = mergeEnv(os.Environ(), m1BaseEnv(ws))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if _, ok := err.(*exec.ExitError); err != nil && !ok {
		t.Fatalf("run %v: %v", args, err)
	}
	return m1Result{code: cmd.ProcessState.ExitCode(), stdout: stdout.String(), stderr: stderr.String(), log: m1StartupLog(t, ws)}
}

func TestChar_M1_ReleasedVersionReachesOutputLogAndConfig(t *testing.T) {
	t.Parallel()
	ws := m1Workspace(t)
	m1Write(t, m1ArgonautPath(ws), m1ArgonautConfig)
	got := m1ExecReleased(t, ws, "--version").transcript("--version", m1Norm{ws: "<ws>"})
	want := "=== --version\nexit: 0\n--- stdout\n" + releasedTestVersion + "\n--- stderr\n--- log\n" +
		"INFO Argo CD Apps started component=app version=" + releasedTestVersion + " logFile=<ws>/tmp/a9s-<n>.log\n"
	if got != want {
		t.Fatalf("released --version:\n got: %q\nwant: %q", got, want)
	}
	ws = m1Workspace(t)
	m1Write(t, m1ArgonautPath(ws), m1ArgonautConfig)
	if res := m1ExecReleased(t, ws); res.code != 1 {
		t.Fatalf("released run without terminal: exit %d, stderr %q", res.code, res.stderr)
	}
	if saved := m1Read(t, m1ArgonautPath(ws)); saved != m1ReleasedSavedConfig {
		t.Fatalf("config saved by a released build:\n got: %q\nwant: %q", saved, m1ReleasedSavedConfig)
	}
}

const m1ReleasedSavedConfig = "# Newer Argonaut versions open the apps view by default. This line was added\n" +
	"# automatically on upgrade to keep the clusters view you were used to.\n" +
	"# Delete the default_view = 'clusters' line to switch to the new default.\n" +
	"default_view = 'clusters'\n" +
	"last_seen_version = '" + releasedTestVersion + "'\n\n" +
	"[appearance]\ntheme = 'tokyo-night'\n\n" +
	"[sort]\nfield = 'name'\ndirection = 'asc'\n\n" +
	"[http_timeouts]\nrequest_timeout = '7s'\n\n" +
	"[updates]\ncheck_enabled = false\n"

func TestChar_M1_TUI_ContextSwitchFromDefaultPath(t *testing.T) {
	t.Parallel()
	s := m1StartTUI(t, m1TUIOpts{argo: m1TwoContexts(t)})
	s.waitScreen("cluster-a")
	s.command("context serverB")
	s.waitScreen("cluster-b")
	s.quitCommand()
}
