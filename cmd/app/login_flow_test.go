//go:build unix

package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

const prodURL = "https://prod.example.com"

func withToken(token string) string { return "auth-token: '" + token + "'" }

func passwordConfig(t *testing.T) string {
	return loginConfigYAML(prodURL, withToken(fakeJWT(t, passwordIssuer, "alice:login")), withToken(fakeJWT(t, dexIssuer, "x")))
}

func TestOpeningTheAuthScreenOffersALogin(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	m := modelOnAuthScreen(t, passwordConfig(t))
	if m.login.offer == nil || m.login.offer.args(loginMethodPassword)[0] != "relogin" {
		t.Errorf("offer %+v, want a relogin", m.login.offer)
	}
}

func TestAStructuredAuthErrorOffersALogin(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	m, cmd := updated(loginTestModel(t, passwordConfig(t)), model.StructuredErrorMsg{Error: rejectedWithStatus(403)})
	if m.state.Mode != model.ModeAuthRequired {
		t.Fatalf("mode %s, want %s", m.state.Mode, model.ModeAuthRequired)
	}
	if offer := messageOfType[loginOfferMsg](t, cmd).offer; offer == nil {
		t.Error("no offer")
	}
}

func TestA401InsideAnotherErrorOpensTheAuthScreen(t *testing.T) {
	for status, want := range map[int]model.Mode{401: model.ModeAuthRequired, 403: model.ModeError, 500: model.ModeError} {
		m := s0Model()
		m.state.Mode = model.ModeLoading
		m, _ = updated(m, model.StructuredErrorMsg{Error: wrappedByTheServiceLayer(rejectedWithStatus(status))})
		if m.state.Mode != want {
			t.Errorf("status %d: mode %s, want %s", status, m.state.Mode, want)
		}
	}
}

func TestNoLoginOfferWithoutTheArgocdCLI(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if m := modelOnAuthScreen(t, passwordConfig(t)); m.login.offer != nil {
		t.Errorf("offer %+v, want none", m.login.offer)
	}
}

func TestNoLoginOfferWithoutAReadableConfig(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	if m := modelOnAuthScreen(t, "contexts: ["); m.login.offer != nil {
		t.Errorf("offer %+v, want none", m.login.offer)
	}
}

func TestLoginMessagesOfAnOldEpochAreDropped(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	m := modelOnAuthScreen(t, passwordConfig(t))
	m.login.running = true
	offer, server := m.login.offer, m.state.Server
	stale := m.switchEpoch - 1
	for _, msg := range []tea.Msg{
		loginOfferMsg{switchEpoch: stale},
		loginRecheckedMsg{method: loginMethodPassword, switchEpoch: stale},
		loginFinishedMsg{switchEpoch: stale},
		loginReloadMsg{result: model.ContextSwitchResultMsg{Server: &model.Server{}, ContextName: "prod"}, switchEpoch: stale},
	} {
		next, cmd := updated(m, msg)
		if next != m || cmd != nil || m.login.offer != offer || m.state.Server != server || !m.login.running {
			t.Errorf("%T of an old epoch was applied", msg)
		}
	}
}

func TestEnterStartsOneLogin(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	m := modelOnAuthScreen(t, passwordConfig(t))
	m, first := updated(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	_, second := updated(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if first == nil || second != nil {
		t.Errorf("first Enter started a login: %t, second Enter started another: %t", first != nil, second != nil)
	}
}

func pressEnterToLogIn(t *testing.T, m *Model) (*Model, tea.Cmd) {
	t.Helper()
	m, cmd := updated(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	return updated(m, messageOfType[loginRecheckedMsg](t, cmd))
}

func TestEnterStartsTheLoginThatTheScreenOffers(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	m, start := pressEnterToLogIn(t, modelOnAuthScreen(t, passwordConfig(t)))
	if start == nil || !m.login.running {
		t.Error("Enter started no login")
	}
}

func TestEnterStartsNoLoginThatTheScreenDoesNotOffer(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	shown := passwordConfig(t)
	sso := withToken(fakeJWT(t, dexIssuer, "x"))
	for name, changed := range map[string]string{
		"another context became current": strings.Replace(shown, "current-context: prod", "current-context: dev", 1),
		"the login method changed":       loginConfigYAML(prodURL, sso, sso),
		"the context got another server": strings.ReplaceAll(shown, prodURL, movedURL),
	} {
		m := modelOnAuthScreen(t, shown)
		writeLoginConfig(t, m.argoConfigPath, changed)
		m, start := pressEnterToLogIn(t, m)
		if start != nil || m.login.running || m.state.Mode != model.ModeAuthRequired {
			t.Errorf("%s: started %t, mode %s, want the login screen with the new offer", name, start != nil, m.state.Mode)
		}
		if _, start = pressEnterToLogIn(t, m); start == nil {
			t.Errorf("%s: a second Enter started no login", name)
		}
	}
}

func TestTheScreenWarnsBeforeEnterMovesTheCurrentContextBack(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	m := modelOnAuthScreen(t, passwordConfig(t))
	requireNoScreenLine(t, m, "current argocd context.")
	writeLoginConfig(t, m.argoConfigPath, strings.Replace(passwordConfig(t), "current-context: prod", "current-context: dev", 1))
	m, _ = pressEnterToLogIn(t, m)
	requireScreenLines(t, m, "Login also makes this the", "current argocd context.")
	want := "login " + prodURL + " --core=false --port-forward=false --port-forward-namespace= --name prod --username alice --insecure=false --plaintext=false --config " + m.argoConfigPath + " --grpc-web-root-path="
	if got := strings.Join(m.login.offer.args(loginMethodPassword), " "); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTheScreenNamesTheServerThatTheLoginGoesTo(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	m := modelOnAuthScreen(t, passwordConfig(t))
	requireScreenLines(t, m, "Server: "+prodURL)
	writeLoginConfig(t, m.argoConfigPath, strings.ReplaceAll(passwordConfig(t), prodURL, movedURL))
	m, _ = pressEnterToLogIn(t, m)
	requireScreenLines(t, m, "Server: "+movedURL)
}

func TestTheScreenNamesTheTunnelInPortForwardMode(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	m := portForwardModel(t, passwordConfig(t))
	m, cmd := updated(m, model.SetModeMsg{Mode: model.ModeAuthRequired})
	m, _ = updated(m, messageOfType[loginOfferMsg](t, cmd))
	requireScreenLines(t, m, "Server: http://127.0.0.1:31007")
}

func TestEnterOffersTheLoginAgainOnceTheConfigIsReadable(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	m := modelOnAuthScreen(t, "contexts: [")
	writeLoginConfig(t, m.argoConfigPath, passwordConfig(t))
	m, cmd := updated(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	m, _ = updated(m, messageOfType[loginOfferMsg](t, cmd))
	requireScreenLines(t, m, "[Enter]  log in")
	if _, start := pressEnterToLogIn(t, m); start == nil {
		t.Error("Enter started no login after the config came back")
	}
}

func TestEnterShowsTheStepsWhenTheConfigBecameUnreadable(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	m := modelOnAuthScreen(t, passwordConfig(t))
	writeLoginConfig(t, m.argoConfigPath, "contexts: [")
	m, start := pressEnterToLogIn(t, m)
	if start != nil || m.login.running {
		t.Error("a login started without a config")
	}
	requireScreenLines(t, m, "Run: argocd login")
}

func TestAContextSwitchDropsTheOfferOfTheOldContext(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	m := modelOnAuthScreen(t, passwordConfig(t))
	m, _ = updated(m, m.performContextSwitch("dev")())
	if m.login.offer != nil || m.login.running {
		t.Errorf("offer %+v, running %t after a context switch, want none", m.login.offer, m.login.running)
	}
}

func TestLoginKeys(t *testing.T) {
	known := &loginOffer{identity: tokenIdentity{method: loginMethodSSO}}
	unknown := &loginOffer{identity: tokenIdentity{method: loginMethodUnknown}}
	for _, tc := range []struct {
		name  string
		offer *loginOffer
		key   string
		want  loginMethod
	}{
		{"known method, enter", known, "enter", loginMethodSSO},
		{"known method, s", known, "s", ""},
		{"unknown method, enter", unknown, "enter", loginMethodPassword},
		{"unknown method, s", unknown, "s", loginMethodSSO},
		{"unknown method, another key", unknown, "x", ""},
		{"no offer, enter", nil, "enter", ""},
		{"no offer, s", nil, "s", ""},
	} {
		if got := tc.offer.methodForKey(tc.key); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestLoginAfterAContextSwitchTargetsTheNewContext(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	m := loginTestModel(t, passwordConfig(t))
	m, _ = updated(m, m.performContextSwitch("dev")())
	m, cmd := updated(m, model.SetModeMsg{Mode: model.ModeAuthRequired})
	m, _ = updated(m, messageOfType[loginOfferMsg](t, cmd))
	got := strings.Join(m.login.offer.args(m.login.offer.methodForKey("enter")), " ")
	want := "login dev.example.com --core=false --port-forward=false --port-forward-namespace= --name dev --sso --insecure=true --plaintext=false --config " + m.argoConfigPath + " --grpc-web-root-path="
	if got != want || !m.login.offer.becomesCurrent {
		t.Errorf("got %q with becomesCurrent %t, want %q with true", got, m.login.offer.becomesCurrent, want)
	}
}

func TestTheClientCertificateSurvivesAContextSwitch(t *testing.T) {
	m := loginTestModel(t, passwordConfig(t))
	m.login.clientCert = clientCertFiles{cert: "/c.pem", key: "/k.pem"}
	m, _ = updated(m, m.performContextSwitch("dev")())
	if got := m.loginTarget().clientCert; got != (clientCertFiles{cert: "/c.pem", key: "/k.pem"}) {
		t.Errorf("client certificate %+v after a context switch", got)
	}
}

func TestTheClientCertificateFlagsReachTheLogin(t *testing.T) {
	flags := &startupFlags{}
	if err := newStartupFlagSet(flags).Parse([]string{"--client-cert", "/c.pem", "--client-cert-key", "/k.pem"}); err != nil {
		t.Fatal(err)
	}
	if got := flags.clientCertFiles(); got != (clientCertFiles{cert: "/c.pem", key: "/k.pem"}) {
		t.Errorf("client certificate %+v", got)
	}
}

type methodRecorder struct {
	mu      sync.Mutex
	methods []string
}

func (rec *methodRecorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	rec.methods = append(rec.methods, r.Method+" "+r.URL.Path)
	_, _ = w.Write([]byte("{}"))
}

func loggedInAgain(t *testing.T, m *Model, newConfig string) (*Model, tea.Cmd) {
	t.Helper()
	server, err := m.loginTarget().serverIn(readConfigForArgocd(m.loginTarget()))
	if err != nil {
		t.Fatal(err)
	}
	writeLoginConfig(t, m.argoConfigPath, newConfig)
	m.login.running = true
	m, cmd := updated(m, loginFinishedMsg{loggedInTo: *server, switchEpoch: m.switchEpoch})
	return updated(m, messageOfType[loginReloadMsg](t, cmd))
}

func TestAfterLoginNoAppIsCheckedAndNoActionIsRepeated(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	rec := &methodRecorder{}
	srv := httptest.NewServer(rec)
	defer srv.Close()
	m := modelOnAuthScreen(t, loginConfigYAML(srv.URL, withToken(""), withToken("")))
	m.state.Selections.SelectedApps = map[string]bool{"web": true, "api": true}
	m.state.Modals.ConfirmTarget = charStr("__MULTI__")
	m.state.Modals.ConfirmSyncLoading = true
	m, cmd := loggedInAgain(t, m, loginConfigYAML(srv.URL, withToken("new-token"), withToken("")))
	if m.state.Server.Token != "new-token" || m.state.Mode == model.ModeAuthRequired {
		t.Errorf("server %#v in mode %s, want the new token and no login screen", m.state.Server.Token, m.state.Mode)
	}
	if len(m.state.Selections.SelectedApps) != 0 || m.state.Modals.ConfirmTarget != nil || m.state.Modals.ConfirmSyncLoading {
		t.Errorf("the old selection or action is still there: %+v", m.state.Selections)
	}
	messagesOf(cmd)
	for _, request := range rec.methods {
		if !strings.HasPrefix(request, http.MethodGet+" ") {
			t.Errorf("the reload sent %s", request)
		}
	}
}

func TestLoginInPortForwardModeKeepsTheTunnel(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	m := portForwardModel(t, passwordConfig(t))
	m, _ = loggedInAgain(t, m, loginConfigYAML(prodURL, withToken("new-token"), withToken("")))
	want := model.Server{BaseURL: "http://127.0.0.1:31007", Token: "new-token", Insecure: true}
	if *m.state.Server != want {
		t.Errorf("server %+v, want %+v", m.state.Server, want)
	}
}

func TestALoginDoesNotFollowAContextThatIsRedefinedMeanwhile(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	redefined := redefinedContexts(t)
	delete(redefined, "no more certificate check")
	for change, content := range redefined {
		m := modelOnAuthScreen(t, renewableConfig(t, prodURL))
		m.state.Server = &model.Server{BaseURL: prodURL, Token: "old"}
		after, _ := loggedInAgain(t, m, content)
		requireStillOn(t, m, after, change)
		if after.login.running {
			t.Errorf("%s: the login screen takes no keys", change)
		}
	}
}

func TestTheLoginScreenShowsTheServerAfterAContextWasRedefinedMeanwhile(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	m := modelOnAuthScreen(t, passwordConfig(t))
	m, cmd := loggedInAgain(t, m, strings.ReplaceAll(passwordConfig(t), prodURL, movedURL))
	m, _ = updated(m, messageOfType[loginOfferMsg](t, cmd))
	requireScreenLines(t, m, "Server: "+movedURL)
}

func TestALoginKeepsWhatTheUserAcceptedInArgocd(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	plain := strings.ReplaceAll(passwordConfig(t), prodURL, "prod.example.com")
	m := modelOnAuthScreen(t, plain)
	accepted := strings.Replace(plain, "{server: 'prod.example.com'}", "{server: 'prod.example.com', plain-text: true, insecure: true}", 1)
	m, _ = loggedInAgain(t, m, accepted)
	if m.state.Server.BaseURL != "http://prod.example.com" || !m.state.Server.Insecure {
		t.Errorf("server %+v, want plain text to the same host", m.state.Server)
	}
}

func TestNoLoginOfferWhenTheContextBecamePortForward(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	m := modelOnAuthScreen(t, redefinedContexts(t)["port-forward in place of a host"])
	if m.login.offer != nil {
		t.Errorf("offer %+v without a tunnel, want none", m.login.offer)
	}
}

func TestASessionThatLeftItsTunnelTakesNoPortForwardLogin(t *testing.T) {
	fake := putCountingArgocdOnPath(t, "exit 0")
	direct := portForwardModel(t, renewableConfig(t, prodURL))
	direct.currentContextName = "prod"
	direct.state.Server = &model.Server{BaseURL: prodURL, Token: "old"}
	writeLoginConfig(t, direct.argoConfigPath, redefinedContexts(t)["port-forward in place of a host"])
	after := settleLogin(t, direct, rejections(0)["auth error"])
	requireStillOn(t, direct, after, "context became port-forward")
	if after.loginTarget().tunnelled || after.login.offer != nil {
		t.Errorf("tunnelled %t, offer %+v, want a direct session without an offer", after.loginTarget().tunnelled, after.login.offer)
	}
	if got := fake.argsOfCalls(t); len(got) != 0 {
		t.Errorf("argocd ran with %q", got)
	}
}

func TestTheScreenNamesTheRootPathOfTheServer(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	m := modelOnAuthScreen(t, redefinedContexts(t)["another root path, same host"])
	requireScreenLines(t, m, "Server: "+prodURL+"/other")
}

func TestAFailedLoginStaysOnTheAuthScreenAndCanBeTriedAgain(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 1")
	m := modelOnAuthScreen(t, passwordConfig(t))
	m, _ = updated(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	m, cmd := updated(m, loginFinishedMsg{err: errors.New("exit status 1"), switchEpoch: m.switchEpoch})
	if m.state.Mode != model.ModeAuthRequired {
		t.Errorf("mode %s, want %s", m.state.Mode, model.ModeAuthRequired)
	}
	m, _ = updated(m, messageOfType[loginOfferMsg](t, cmd))
	if _, again := updated(m, tea.KeyPressMsg{Code: tea.KeyEnter}); again == nil {
		t.Error("Enter does not start a login after a failed one")
	}
}

func TestAnUnreadableConfigAfterLoginKeepsTheAuthScreen(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	m := modelOnAuthScreen(t, passwordConfig(t))
	before := m
	m, _ = loggedInAgain(t, m, "contexts: [")
	if m != before || m.state.Mode != model.ModeAuthRequired || m.login.running {
		t.Errorf("mode %s, running %t, want the login screen ready for another try", m.state.Mode, m.login.running)
	}
}

func TestTheAuthScreenShowsNoToken(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	logs := captureDebugLogs(t)
	m := modelOnAuthScreen(t, loginConfigYAML(prodURL, withToken(loginMarker), withToken("")))
	m, _ = loggedInAgain(t, m, loginConfigYAML(prodURL, withToken(loginMarker+"-new"), withToken("")))
	if screen := m.renderAuthRequiredView(); strings.Contains(screen, loginMarker) {
		t.Errorf("the token is on the screen:\n%s", screen)
	}
	if strings.Contains(logs.String(), loginMarker) {
		t.Errorf("the token is in the log:\n%s", logs)
	}
}

func TestTheChildGetsNoArgocdSessionFromTheEnvironment(t *testing.T) {
	t.Setenv("ARGOCD_AUTH_TOKEN", loginMarker)
	t.Setenv("ARGOCD_SERVER", "wrong.example.com")
	t.Setenv("ARGOCD_OPTS", "--http-retry-max 2")
	env := newArgocdCommand(t.Context(), []string{"relogin"}).Env
	for _, entry := range env {
		if strings.HasPrefix(entry, "ARGOCD_AUTH_TOKEN=") || strings.HasPrefix(entry, "ARGOCD_SERVER=") {
			t.Errorf("the child gets %s", strings.SplitN(entry, "=", 2)[0])
		}
	}
	if len(env) != len(os.Environ())-2 {
		t.Errorf("the child gets %d variables, want all but 2 of %d", len(env), len(os.Environ()))
	}
}

func TestTheAuthScreenShowsItsKeysUncut(t *testing.T) {
	footer := "Press l to view logs, q to quit."
	unknown := &loginOffer{identity: tokenIdentity{method: loginMethodUnknown}, becomesCurrent: true}
	known := &loginOffer{identity: tokenIdentity{method: loginMethodSSO}}
	for _, cols := range []int{80, 40} {
		m := v5Model(cols, 24)
		m.login.offer = known
		requireScreenLines(t, m, "[Enter]  log in", footer)
		requireNoScreenLine(t, m, "log in with")
		requireNoScreenLine(t, m, "current argocd context")
		requireNoScreenLine(t, m, "Re-run argonaut")
		m.login.offer = unknown
		requireScreenLines(t, m, "[Enter]  log in with a password", "[s]      log in with SSO", "Login also makes this the", "current argocd context.", footer)
	}
}

func requireScreenLines(t *testing.T, m *Model, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !screenHasLine(m, want) {
			t.Errorf("%d columns: no line with %q:\n%s", m.state.Terminal.Cols, want, strings.Join(screenLines(m), "\n"))
		}
	}
}

func requireNoScreenLine(t *testing.T, m *Model, unwanted string) {
	t.Helper()
	if screenHasLine(m, unwanted) {
		t.Errorf("%d columns: %q is on the screen", m.state.Terminal.Cols, unwanted)
	}
}

func screenHasLine(m *Model, text string) bool {
	for _, line := range screenLines(m) {
		if strings.Contains(line, text) {
			return true
		}
	}
	return false
}

func TestTheHeaderFlagsReachTheApiAndTheLogin(t *testing.T) {
	flags := &startupFlags{}
	err := newStartupFlagSet(flags).Parse([]string{"--header", "cf-access-token: abc", "-header", "X-Team:a"})
	if err != nil {
		t.Fatal(err)
	}
	header := flags.headers.httpHeader()
	if header.Get("Cf-Access-Token") != "abc" || header.Get("X-Team") != "a" {
		t.Errorf("http headers %v", header)
	}
	want := "--header cf-access-token:abc --header X-Team:a"
	if got := strings.Join(flags.headers.argocdArgs(), " "); got != want {
		t.Errorf("argocd args %q, want %q", got, want)
	}
}

func TestAMalformedHeaderFlagIsRejected(t *testing.T) {
	flags := &startupFlags{}
	if err := newStartupFlagSet(flags).Parse([]string{"--header", "no-colon"}); err == nil {
		t.Error("a header without a colon was accepted")
	}
}

func TestNoHeaderFlagsMeanNoExtraHeaders(t *testing.T) {
	flags := &startupFlags{}
	if err := newStartupFlagSet(flags).Parse(nil); err != nil {
		t.Fatal(err)
	}
	if flags.headers.httpHeader() != nil || len(flags.headers.argocdArgs()) != 0 {
		t.Errorf("headers %v without a flag", flags.headers)
	}
}

func TestTheHeadersSurviveAContextSwitch(t *testing.T) {
	m := loginTestModel(t, passwordConfig(t))
	m.login.headers = headerFlags{"cf-access-token:abc"}
	m, _ = updated(m, m.performContextSwitch("dev")())
	if got := m.loginTarget().headers; strings.Join(got, ",") != "cf-access-token:abc" {
		t.Errorf("headers %v after a context switch", got)
	}
}
