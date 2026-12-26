//go:build e2e && unix

package main

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const loginDemoApp = `{"metadata":{"name":"demo","namespace":"argocd"},"spec":{"project":"demo","destination":{"name":"cluster-a","namespace":"default"}},"status":{"sync":{"status":"Synced"},"health":{"status":"Healthy"},"history":[{"id":1,"revision":"abcdef1234567890","deployedAt":"2024-01-15T10:00:00Z"}]}}`

type loginServer struct {
	*httptest.Server
	statusForUserinfo int
	statusForTree     func(*http.Request) int
	statusForOpenApp  func(*http.Request) int
	statusForRollback func(*http.Request) int

	mu       sync.Mutex
	requests []*http.Request
}

func newLoginServer(t *testing.T, statusForApps func(*http.Request) int) *loginServer {
	t.Helper()
	srv := &loginServer{statusForUserinfo: http.StatusOK, statusForTree: statusForApps, statusForOpenApp: statusForApps, statusForRollback: statusForApps}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/session/userinfo", loginGuard(
		func(*http.Request) int { return srv.statusForUserinfo },
		func(w http.ResponseWriter) { _, _ = w.Write([]byte(`{}`)) }))
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"version":"e2e"}`)) })
	mux.HandleFunc("/api/v1/applications", loginGuard(statusForApps, func(w http.ResponseWriter) {
		_, _ = w.Write([]byte(wrapListResponse("["+loginDemoApp+"]", "1000")))
	}))
	mux.HandleFunc("/api/v1/applications/demo/resource-tree", loginGuard(
		func(r *http.Request) int { return srv.statusForTree(r) },
		func(w http.ResponseWriter) {
			_, _ = w.Write([]byte(`{"nodes":[{"kind":"Service","version":"v1","namespace":"default","name":"web","uid":"service-1"}]}`))
		}))
	srv.serveTheOpenApp(mux)
	mux.HandleFunc("/api/v1/stream/applications", loginGuard(statusForApps, func(w http.ResponseWriter) {
		_, _ = w.Write([]byte(sseEvent(`{"result":{"type":"MODIFIED","application":` + loginDemoApp + `}}`)))
	}))
	srv.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srv.record(r)
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (srv *loginServer) serveTheOpenApp(mux *http.ServeMux) {
	statusForOpenApp := func(r *http.Request) int { return srv.statusForOpenApp(r) }
	mux.HandleFunc("/api/v1/applications/demo", loginGuard(statusForOpenApp, func(w http.ResponseWriter) { _, _ = w.Write([]byte(loginDemoApp)) }))
	mux.HandleFunc("/api/v1/applications/demo/events", loginGuard(statusForOpenApp, func(w http.ResponseWriter) { _, _ = w.Write([]byte(`{"items":[]}`)) }))
	mux.HandleFunc("/api/v1/applications/demo/revisions/", loginGuard(statusForOpenApp, func(w http.ResponseWriter) {
		_, _ = w.Write([]byte(`{"author":"ann","date":"2024-01-15T10:00:00Z","message":"first deployment"}`))
	}))
	mux.HandleFunc("/api/v1/applications/demo/rollback", loginGuard(func(r *http.Request) int { return srv.statusForRollback(r) }, func(w http.ResponseWriter) { _, _ = w.Write([]byte("{}")) }))
}

func loginGuard(statusFor func(*http.Request) int, serve func(http.ResponseWriter)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if status := statusFor(r); status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"unauthorized","message":"unauthorized"}`))
			return
		}
		serve(w)
	}
}

func (srv *loginServer) record(r *http.Request) {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	srv.requests = append(srv.requests, r.Clone(r.Context()))
}

func (srv *loginServer) recorded(pathPrefix string) []*http.Request {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	var matching []*http.Request
	for _, r := range srv.requests {
		if strings.HasPrefix(r.URL.Path, pathPrefix) {
			matching = append(matching, r)
		}
	}
	return matching
}

func acceptEveryone(*http.Request) int { return http.StatusOK }

func requireAppsLoaded(t *testing.T, tf *TUITestFramework) {
	t.Helper()
	const clusterOfTheDemoApp, loadingOverlay = "cluster-a", "Loading..."
	if !waitUntil(t, func() bool {
		screen := tf.Screen()
		return strings.Contains(screen, clusterOfTheDemoApp) && !strings.Contains(screen, loadingOverlay)
	}, 10*time.Second) {
		t.Fatalf("apps did not load:\n%s", tf.Screen())
	}
}

func TestServerWithoutAuthLoadsWithNoTokenAndNoAuthorizationHeader(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	srv := newLoginServer(t, acceptEveryone)
	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	config := "current-context: local\ncontexts:\n  - name: local\n    server: " + srv.URL + "\nservers:\n  - server: " + srv.URL + "\n"
	if err := os.WriteFile(cfgPath, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath}); err != nil {
		t.Fatal(err)
	}
	requireAppsLoaded(t, tf)
	if !waitUntil(t, func() bool { return len(srv.recorded("/api/v1/stream/applications")) > 0 }, 5*time.Second) {
		t.Fatal("the app watch did not start")
	}
	for _, r := range srv.recorded("/") {
		if values, sent := r.Header["Authorization"]; sent {
			t.Errorf("%s sent Authorization %q", r.URL.Path, values)
		}
	}
}

type fakeArgocd struct {
	dir string
}

func newFakeArgocd(t *testing.T, script string) fakeArgocd {
	t.Helper()
	fake := fakeArgocd{dir: t.TempDir()}
	const helpers = `
save_new_login() {
  while [ $# -gt 0 ]; do
    if [ "$1" = "--config" ]; then cp "$fake/new-config" "$2"; fi
    shift
  done
}
wait_for_release() {
  checks=0
  until [ -e "$fake/release" ]; do
    [ -d "$fake" ] && [ "$checks" -lt 1000 ] || exit 1
    checks=$((checks + 1))
    sleep 0.02
  done
}
`
	content := "#!/bin/sh\nPATH='" + os.Getenv("PATH") + "'\nfake='" + fake.dir + "'\n" +
		"echo \"$*\" >> \"$fake/calls\"\nenv >> \"$fake/env\"\n" + helpers + script + "\n"
	fake.write(t, "bin/argocd", content)
	return fake
}

func (fake fakeArgocd) write(t *testing.T, name, content string) {
	t.Helper()
	path := filepath.Join(fake.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
		t.Fatal(err)
	}
}

func (fake fakeArgocd) read(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(fake.dir, name))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

func (fake fakeArgocd) calls(t *testing.T) []string {
	t.Helper()
	return strings.FieldsFunc(fake.read(t, "calls"), func(r rune) bool { return r == '\n' })
}

func (fake fakeArgocd) env() []string {
	return []string{
		"PATH=" + filepath.Join(fake.dir, "bin"),
		"ARGOCD_AUTH_TOKEN=" + tokenMarker + "-environment",
		"ARGOCD_SERVER=wrong.example.com",
	}
}

const (
	tokenMarker     = "MARKER4c1d"
	passwordIssuer  = "argocd"
	ssoIssuer       = "https://login.example.com/realms/dev"
	newSessionToken = tokenMarker + "-new"
)

func expiredToken(issuer string) string {
	encode := base64.RawURLEncoding.EncodeToString
	payload := fmt.Sprintf(`{"iss":%q,"sub":"alice:login","exp":1}`, issuer)
	return encode([]byte(`{"alg":"HS256"}`)) + "." + encode([]byte(payload)) + "." + tokenMarker
}

func loginConfig(serverURL, user string) string {
	return "current-context: prod\ncontexts:\n  - {name: prod, server: '" + serverURL + "', user: prod}\n" +
		"servers:\n  - {server: '" + serverURL + "'}\nusers:\n  - {name: prod, " + user + "}\n"
}

func acceptOnly(token string) func(*http.Request) int {
	return func(r *http.Request) int {
		if r.Header.Get("Authorization") == "Bearer "+token {
			return http.StatusOK
		}
		return http.StatusUnauthorized
	}
}

type loginRun struct {
	tf         *TUITestFramework
	fake       fakeArgocd
	configPath string
}

func (run *loginRun) start(t *testing.T, config string) {
	t.Helper()
	var err error
	if run.configPath, err = run.tf.SetupWorkspace(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(run.configPath, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	logDir := filepath.Join(run.tf.Workspace(), "logs")
	if err := os.Mkdir(logDir, 0o755); err != nil {
		t.Fatal(err)
	}
	env := append(run.fake.env(), "TMPDIR="+logDir, "ARGONAUT_LOG_LEVEL=DEBUG")
	if err := run.tf.StartAppArgs([]string{"-argocd-config=" + run.configPath}, env...); err != nil {
		t.Fatal(err)
	}
}

func (run *loginRun) requireNoTokenLeft(t *testing.T) {
	t.Helper()
	places := run.filesWrittenByArgonaut(t)
	places["terminal output"] = run.tf.Snapshot()
	places["child arguments"] = run.fake.read(t, "calls")
	places["child environment"] = run.fake.read(t, "env")
	for place, content := range places {
		if strings.Contains(content, tokenMarker) {
			t.Errorf("a token is in the %s", place)
		}
	}
	logs, _ := filepath.Glob(filepath.Join(run.tf.Workspace(), "logs", "a9s-*.log"))
	if len(logs) != 1 || !strings.Contains(places[logs[0]], "component=login") {
		t.Errorf("logs %q, want 1 with a login line", logs)
	}
}

func (run *loginRun) filesWrittenByArgonaut(t *testing.T) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(run.tf.Workspace(), func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || path == run.configPath {
			return err
		}
		data, err := os.ReadFile(path)
		files[path] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func (run *loginRun) requireOneCall(t *testing.T, args string) {
	t.Helper()
	want := []string{args + " --config " + run.configPath + " --grpc-web-root-path="}
	if got := run.fake.calls(t); !slices.Equal(got, want) {
		t.Errorf("argocd ran with %q, want %q", got, want)
	}
}

func TestEnterOnTheAuthScreenLogsInAndLoadsTheApps(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	srv := newLoginServer(t, acceptOnly(newSessionToken))
	fake := newFakeArgocd(t, `printf 'Password: '; read -r password
[ "$password" = "typed-by-the-user" ] || exit 1
save_new_login "$@"`)
	fake.write(t, "new-config", loginConfig(srv.URL, "auth-token: "+newSessionToken))
	run := &loginRun{tf: tf, fake: fake}
	run.start(t, loginConfig(srv.URL, "auth-token: "+expiredToken(passwordIssuer)))
	if !tf.WaitForScreen("[Enter]  log in", 10*time.Second) {
		t.Fatalf("no login offer:\n%s", tf.Screen())
	}
	_ = tf.Enter()
	if !tf.WaitForPlain("Password: ", 10*time.Second) {
		t.Fatalf("argocd did not get the terminal:\n%s", tf.Screen())
	}
	_ = tf.Send("typed-by-the-user\r")
	requireAppsLoaded(t, tf)
	run.requireOneCall(t, "relogin --argocd-context prod")
	run.requireNoTokenLeft(t)
}

func TestEnterNeverLogsInToAnotherContextThanTheOneOnTheScreen(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	srv := newLoginServer(t, acceptOnly(newSessionToken))
	fake := newFakeArgocd(t, `save_new_login "$@"`)
	fake.write(t, "new-config", loginConfig(srv.URL, "auth-token: "+newSessionToken))
	run := &loginRun{tf: tf, fake: fake}
	config := loginConfig(srv.URL, "auth-token: "+expiredToken(passwordIssuer))
	run.start(t, config)
	if !tf.WaitForScreen("[Enter]  log in", 10*time.Second) {
		t.Fatalf("no login offer:\n%s", tf.Screen())
	}
	stagingIsCurrent := strings.Replace(config, "current-context: prod\ncontexts:\n",
		"current-context: staging\ncontexts:\n  - {name: staging, server: staging.example.com, user: staging}\n", 1)
	if err := os.WriteFile(run.configPath, []byte(stagingIsCurrent), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = tf.Enter()
	if !tf.WaitForScreen("current argocd context.", 10*time.Second) {
		t.Fatalf("no notice that login changes the current context:\n%s", tf.Screen())
	}
	if got := fake.calls(t); len(got) != 0 {
		t.Fatalf("argocd ran with %q before the notice", got)
	}
	_ = tf.Enter()
	requireAppsLoaded(t, tf)
	run.requireOneCall(t, "login "+srv.URL+directPins+" --name prod --username alice"+tlsPins)
}

func TestTheSSOKeyLogsInWithSSOAndTheLatestSettings(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	srv := newLoginServer(t, acceptOnly(newSessionToken))
	fake := newFakeArgocd(t, `save_new_login "$@"`)
	fake.write(t, "new-config", loginConfig(srv.URL, "auth-token: "+newSessionToken))
	run := &loginRun{tf: tf, fake: fake}
	loggedOut := loginConfig(srv.URL, "auth-token: ''")
	run.start(t, loggedOut)
	if !tf.WaitForScreen("[s]      log in with SSO", 10*time.Second) {
		t.Fatalf("no SSO login offer:\n%s", tf.Screen())
	}
	server := "{server: '" + srv.URL + "'"
	withGrpcWeb := strings.Replace(loggedOut, "servers:\n  - "+server, "servers:\n  - "+server+", grpc-web: true", 1)
	if err := os.WriteFile(run.configPath, []byte(withGrpcWeb), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("s")
	requireAppsLoaded(t, tf)
	want := []string{"login " + srv.URL + directPins + " --name prod --sso" + tlsPins + " --config " + run.configPath + " --grpc-web --grpc-web-root-path="}
	if got := fake.calls(t); !slices.Equal(got, want) {
		t.Errorf("argocd ran with %q, want %q", got, want)
	}
}

func TestCtrlCDuringALoginEndsOnlyArgocd(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	tf.ctrlCSendsASignal = true
	t.Cleanup(tf.Cleanup)
	srv := newLoginServer(t, acceptOnly(newSessionToken))
	fake := newFakeArgocd(t, `echo 'Password: '; wait_for_release`)
	run := &loginRun{tf: tf, fake: fake}
	run.start(t, loginConfig(srv.URL, "auth-token: "+expiredToken(passwordIssuer)))
	if !tf.WaitForScreen("[Enter]  log in", 10*time.Second) {
		t.Fatalf("no login offer:\n%s", tf.Screen())
	}
	_ = tf.Enter()
	if !tf.WaitForPlain("Password: ", 10*time.Second) {
		t.Fatalf("argocd did not start:\n%s", tf.Screen())
	}
	_ = tf.CtrlC()
	if !tf.WaitForPlain("Login did not finish. Press Enter to return.", 10*time.Second) {
		t.Fatalf("no message after ctrl+c:\n%s", tf.Screen())
	}
	_ = tf.Enter()
	if !tf.WaitForScreen("[Enter]  log in", 10*time.Second) {
		t.Fatalf("the login screen did not come back:\n%s", tf.Screen())
	}
}

const (
	waitingForBrowser = "Waiting for your login in the browser…"
	printsBrowserLink = "echo 'Performing authorization_code flow login: https://login.example.com/auth?state=abc'\n"
)

func startBrowserLogin(t *testing.T, tf *TUITestFramework, srv *loginServer, script string) *loginRun {
	t.Helper()
	run := &loginRun{tf: tf, fake: newFakeArgocd(t, printsBrowserLink+script)}
	run.fake.write(t, "new-config", loginConfig(srv.URL, "auth-token: "+newSessionToken))
	run.start(t, loginConfig(srv.URL, "auth-token: "+expiredToken(ssoIssuer)))
	if !tf.WaitForScreen("[Enter]  log in", 10*time.Second) {
		t.Fatalf("no login offer:\n%s", tf.Screen())
	}
	_ = tf.Enter()
	if !tf.WaitForScreen("copy the link", 10*time.Second) || !strings.Contains(tf.Screen(), waitingForBrowser) {
		t.Fatalf("Argonaut does not wait for the browser:\n%s", tf.Screen())
	}
	return run
}

func TestABrowserLoginStaysInsideArgonaut(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	run := startBrowserLogin(t, tf, newLoginServer(t, acceptOnly(newSessionToken)), `wait_for_release; save_new_login "$@"`)
	if strings.Contains(tf.SnapshotPlain(), "Performing authorization_code") {
		t.Error("the output of argocd is on the screen")
	}
	run.fake.write(t, "release", "")
	requireAppsLoaded(t, tf)
	run.requireOneCall(t, "relogin --argocd-context prod")
	run.requireNoTokenLeft(t)
}

func TestACancelledBrowserLoginEndsArgocdAndCanBeTriedAgain(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	run := startBrowserLogin(t, tf, newLoginServer(t, acceptOnly(newSessionToken)), `echo $$ > "$fake/pid"; wait_for_release; save_new_login "$@"`)
	run.requireArgocdEndsAfter(t, tf.Escape)
	if !tf.WaitForScreen("[Enter]  log in", 10*time.Second) {
		t.Fatalf("the login screen did not come back:\n%s", tf.Screen())
	}
	run.fake.write(t, "release", "")
	_ = tf.Enter()
	requireAppsLoaded(t, tf)
}

func TestQuittingDuringABrowserLoginEndsArgocd(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	run := startBrowserLogin(t, tf, newLoginServer(t, acceptOnly(newSessionToken)), `echo $$ > "$fake/pid"; wait_for_release`)
	run.requireArgocdEndsAfter(t, func() error { return tf.Send("q") })
}

func (run *loginRun) requireArgocdEndsAfter(t *testing.T, stop func() error) {
	t.Helper()
	argocdRuns := func() bool {
		pid, err := strconv.Atoi(strings.TrimSpace(run.fake.read(t, "pid")))
		return err == nil && syscall.Kill(pid, 0) == nil
	}
	if !waitUntil(t, argocdRuns, 5*time.Second) {
		t.Fatal("argocd does not run")
	}
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	if !waitUntil(t, func() bool { return !argocdRuns() }, 5*time.Second) {
		t.Error("argocd still runs")
	}
}

const (
	renewalNotice = "Renewing login…"
	directPins    = " --core=false --port-forward=false --port-forward-namespace="
	tlsPins       = " --insecure=false --plaintext=false"
)

func renewedToken(signature string) string {
	return strings.TrimSuffix(expiredToken(ssoIssuer), tokenMarker) + signature
}

func renewalOf(srv *loginServer) string {
	return "account get-user-info --argocd-context prod" + directPins + " --server " + srv.URL + tlsPins
}

func renewableUser() string {
	return "auth-token: " + expiredToken(ssoIssuer) + ", refresh-token: " + tokenMarker + "-refresh"
}

func TestAnExpiredSSOLoginIsRenewedWithoutAKeyPress(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	srv := newLoginServer(t, acceptOnly(renewedToken(tokenMarker+"-new")))
	fake := newFakeArgocd(t, `echo "`+tokenMarker+`-output"
wait_for_release
save_new_login "$@"`)
	fake.write(t, "new-config", loginConfig(srv.URL, "auth-token: "+renewedToken(tokenMarker+"-new")))
	run := &loginRun{tf: tf, fake: fake}
	run.start(t, loginConfig(srv.URL, renewableUser()))
	if !tf.WaitForPlain(renewalNotice, 10*time.Second) {
		t.Errorf("the screen never showed %q:\n%s", renewalNotice, tf.Screen())
	}
	fake.write(t, "release", "")
	requireAppsLoaded(t, tf)
	if strings.Contains(tf.SnapshotPlain(), "AUTHENTICATION REQUIRED") {
		t.Error("the login screen appeared")
	}
	run.requireOneCall(t, renewalOf(srv))
	run.requireNoTokenLeft(t)
}

func TestALoginThatExpiresMidSessionIsRenewedWhenAnAppIsOpened(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	srv := newLoginServer(t, acceptEveryone)
	srv.statusForTree = acceptOnly(renewedToken(tokenMarker + "-new"))
	fake := newFakeArgocd(t, `wait_for_release
save_new_login "$@"`)
	fake.write(t, "new-config", loginConfig(srv.URL, "auth-token: "+renewedToken(tokenMarker+"-new")))
	run := &loginRun{tf: tf, fake: fake}
	run.start(t, loginConfig(srv.URL, renewableUser()))
	requireAppsLoaded(t, tf)
	openResourceTreeOfTheDemoApp(t, tf)
	if !tf.WaitForPlain(renewalNotice, 10*time.Second) {
		t.Fatalf("the screen never showed %q:\n%s", renewalNotice, tf.Screen())
	}
	fake.write(t, "release", "")
	requireAppsLoaded(t, tf)
	run.requireOneCall(t, renewalOf(srv))
	openResourceTreeOfTheDemoApp(t, tf)
	if !tf.WaitForScreen("Application [demo]", 10*time.Second) {
		t.Fatalf("the resource tree did not open with the new login:\n%s", tf.Screen())
	}
	run.requireNoTokenLeft(t)
}

func TestASilentRenewalNeverMovesToAnotherServer(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	connected, other := newLoginServer(t, acceptEveryone), newLoginServer(t, acceptEveryone)
	connected.statusForTree = acceptOnly(newSessionToken)
	run := &loginRun{tf: tf, fake: newFakeArgocd(t, "exit 0")}
	run.start(t, loginConfig(connected.URL, renewableUser()))
	requireAppsLoaded(t, tf)
	redefined := loginConfig(other.URL, "auth-token: token-of-the-other, refresh-token: refresh-of-the-other")
	if err := os.WriteFile(run.configPath, []byte(redefined), 0o600); err != nil {
		t.Fatal(err)
	}
	openResourceTreeOfTheDemoApp(t, tf)
	if !tf.WaitForScreen("Server: "+other.URL, 10*time.Second) {
		t.Fatalf("no login screen with the other server:\n%s", tf.Screen())
	}
	if got := other.recorded("/"); len(got) != 0 {
		t.Errorf("%d requests went to the other server without a key press", len(got))
	}
	if got := run.fake.calls(t); len(got) != 0 {
		t.Errorf("argocd ran with %q", got)
	}
}

func TestAnExpiredLoginOfTheShippedDexOpensTheLoginScreenWithoutARefresh(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	srv := newLoginServer(t, acceptOnly(newSessionToken))
	fake := newFakeArgocd(t, `save_new_login "$@"`)
	fake.write(t, "new-config", loginConfig(srv.URL, "auth-token: "+newSessionToken))
	run := &loginRun{tf: tf, fake: fake}
	shippedDex := srv.URL + "/api/dex"
	run.start(t, loginConfig(srv.URL, "auth-token: "+expiredToken(shippedDex)+", refresh-token: "+tokenMarker+"-refresh"))
	if !tf.WaitForScreen("[Enter]  log in", 10*time.Second) {
		t.Fatalf("no login screen:\n%s", tf.Screen())
	}
	if got := fake.calls(t); len(got) != 0 {
		t.Fatalf("argocd ran with %q before a key press", got)
	}
	_ = tf.Enter()
	requireAppsLoaded(t, tf)
	run.requireOneCall(t, "relogin --argocd-context prod")
	if strings.Contains(tf.SnapshotPlain(), renewalNotice) {
		t.Errorf("the screen showed %q", renewalNotice)
	}
}

func openResourceTreeOfTheDemoApp(t *testing.T, tf *TUITestFramework) {
	t.Helper()
	if err := tf.OpenCommand(); err != nil {
		t.Fatal(err)
	}
	_ = tf.Send("resources demo\r")
}

func TestARejectedRenewalEndsOnTheLoginScreenAfterOneAttempt(t *testing.T) {
	t.Parallel()
	for name, statusForUserinfo := range map[string]int{"401 on the app list": http.StatusOK, "401 on userinfo": http.StatusUnauthorized} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tf := NewTUITest(t)
			t.Cleanup(tf.Cleanup)
			srv := newLoginServer(t, func(*http.Request) int { return http.StatusUnauthorized })
			srv.statusForUserinfo = statusForUserinfo
			fake := newFakeArgocd(t, `echo "  - {name: prod, auth-token: `+renewedToken("")+`fresh-$$, refresh-token: r}" > "$fake/user"
cat "$fake/config-head" "$fake/user" > "$fake/new-config"; save_new_login "$@"`)
			head := strings.SplitAfter(loginConfig(srv.URL, ""), "users:\n")[0]
			fake.write(t, "config-head", head)
			run := &loginRun{tf: tf, fake: fake}
			run.start(t, loginConfig(srv.URL, renewableUser()))
			if !tf.WaitForScreen("[Enter]  log in", 10*time.Second) {
				t.Fatalf("no login screen:\n%s", tf.Screen())
			}
			time.Sleep(longEnoughForASecondRenewal)
			if !strings.Contains(tf.Screen(), "AUTHENTICATION REQUIRED") {
				t.Errorf("the login screen did not stay:\n%s", tf.Screen())
			}
			run.requireOneCall(t, renewalOf(srv))
		})
	}
}

const longEnoughForASecondRenewal = 500 * time.Millisecond

func TestA403NeverStartsARenewal(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		userinfo int
		screen   string
	}{
		"403 on userinfo":     {http.StatusForbidden, "AUTHENTICATION REQUIRED"},
		"403 on the app list": {http.StatusOK, "Failed to list applications"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tf := NewTUITest(t)
			t.Cleanup(tf.Cleanup)
			srv := newLoginServer(t, func(*http.Request) int { return http.StatusForbidden })
			srv.statusForUserinfo = tc.userinfo
			fake := newFakeArgocd(t, "exit 0")
			run := &loginRun{tf: tf, fake: fake}
			run.start(t, loginConfig(srv.URL, renewableUser()))
			if !tf.WaitForScreen(tc.screen, 10*time.Second) {
				t.Fatalf("no %q:\n%s", tc.screen, tf.Screen())
			}
			time.Sleep(longEnoughForASecondRenewal)
			if got := fake.calls(t); len(got) != 0 {
				t.Errorf("argocd ran with %q", got)
			}
		})
	}
}
