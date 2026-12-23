//go:build unix

package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	appcontext "github.com/darksworm/argonaut/pkg/context"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
)

func withRefreshToken(token string) string {
	return withToken(token) + ", refresh-token: '" + loginMarker + "-refresh'"
}

func renewedToken(t *testing.T) string {
	return strings.Replace(fakeJWT(t, oidcIssuer, "x"), ".c2ln", ".bmV3", 1)
}

func renewableConfig(t *testing.T, serverURL string) string {
	expired := withRefreshToken(fakeJWT(t, oidcIssuer, "x"))
	return loginConfigYAML(serverURL, expired, expired)
}

type countingArgocd struct{ calls string }

func putCountingArgocdOnPath(t *testing.T, script string) countingArgocd {
	t.Helper()
	calls := filepath.Join(t.TempDir(), "calls")
	putFakeArgocdOnPath(t, "echo \"$*\" >> '"+calls+"'\n"+script)
	return countingArgocd{calls: calls}
}

func (fake countingArgocd) argsOfCalls(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(fake.calls)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.FieldsFunc(string(data), func(r rune) bool { return r == '\n' })
}

func scriptThatSavesAFreshToken(configPath, before string) string {
	return "sed 's/" + before + "/" + before + "x/' '" + configPath + "' > '" + configPath + ".new' && mv '" + configPath + ".new' '" + configPath + "'"
}

func settleLogin(t *testing.T, m *Model, msg tea.Msg) *Model {
	t.Helper()
	const moreThanAnyLoginNeeds = 50
	queue := []tea.Msg{msg}
	for handled := 0; len(queue) > 0; handled++ {
		if handled == moreThanAnyLoginNeeds {
			t.Fatal("the login does not come to an end")
		}
		next, cmd := updated(m, queue[0])
		queue = queue[1:]
		m = next
		queue = append(queue, loginRelated(messagesOf(cmd))...)
	}
	return m
}

func loginRelated(msgs []tea.Msg) []tea.Msg {
	return slices.DeleteFunc(msgs, func(msg tea.Msg) bool {
		switch msg.(type) {
		case loginOfferMsg, loginRenewalCheckedMsg, loginRenewedMsg, model.SetModeMsg,
			model.AuthValidationResultMsg, model.StructuredErrorMsg, model.AuthErrorMsg:
			return false
		}
		return true
	})
}

func newStatusServer(t *testing.T, statusOfApps int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v1/applications") {
			w.WriteHeader(statusOfApps)
		}
		_, _ = w.Write([]byte("{}"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func renewableModel(t *testing.T, serverURL string) *Model {
	t.Helper()
	m := loginTestModel(t, renewableConfig(t, serverURL))
	m.state.Server = &model.Server{BaseURL: serverURL, Token: fakeJWT(t, oidcIssuer, "x")}
	return m
}

func saveNewSession(t *testing.T, m *Model) string {
	t.Helper()
	renewed := filepath.Join(t.TempDir(), "renewed")
	writeLoginConfig(t, renewed, loginConfigYAML(m.state.Server.BaseURL, withRefreshToken(renewedToken(t)), withToken("")))
	return "cp '" + renewed + "' '" + m.argoConfigPath + "'"
}

func rejections(epoch int) map[string]tea.Msg {
	return map[string]tea.Msg{
		"auth error":             model.AuthErrorMsg{Error: rejectedWithStatus(401), SwitchEpoch: epoch},
		"structured error":       model.StructuredErrorMsg{Error: rejectedWithStatus(401), SwitchEpoch: epoch},
		"wrapped app list error": model.StructuredErrorMsg{Error: wrappedByTheServiceLayer(rejectedWithStatus(401)), SwitchEpoch: epoch},
		"userinfo":               model.AuthValidationResultMsg{Mode: model.ModeAuthRequired, Rejected: true, SwitchEpoch: epoch},
	}
}

func TestA401RenewsTheLoginAndReloads(t *testing.T) {
	srv := newStatusServer(t, http.StatusOK)
	for name, msg := range rejections(0) {
		t.Run(name, func(t *testing.T) {
			m := renewableModel(t, srv.URL)
			fake := putCountingArgocdOnPath(t, saveNewSession(t, m))
			m.state.Selections.SelectedApps = map[string]bool{"web": true}
			renewed := settleLogin(t, m, msg)
			if renewed == m || renewed.state.Server.Token != renewedToken(t) || renewed.state.Mode == model.ModeAuthRequired {
				t.Errorf("mode %s with a new model %t, want the apps with the new token", renewed.state.Mode, renewed != m)
			}
			if len(renewed.state.Selections.SelectedApps) != 0 {
				t.Error("an app is still checked")
			}
			want := []string{"account get-user-info --argocd-context prod --core=false --port-forward=false --port-forward-namespace= --server " + srv.URL + " --insecure=false --plaintext=false --config " + m.argoConfigPath + " --grpc-web-root-path="}
			if got := fake.argsOfCalls(t); !slices.Equal(got, want) {
				t.Errorf("argocd ran with %q, want %q", got, want)
			}
		})
	}
}

func TestARenewedTokenThatIsRejectedTooEndsOnTheLoginScreenAfterOneAttempt(t *testing.T) {
	srv := newStatusServer(t, http.StatusUnauthorized)
	m := renewableModel(t, srv.URL)
	fake := putCountingArgocdOnPath(t, scriptThatSavesAFreshToken(m.argoConfigPath, "c2ln"))
	last := settleLogin(t, m, rejections(0)["wrapped app list error"])
	if last == m || last.state.Mode != model.ModeAuthRequired {
		t.Errorf("mode %s with a new model %t, want the login screen after a reload", last.state.Mode, last != m)
	}
	if last.login.offer == nil {
		t.Error("the login screen offers no login")
	}
	if got := fake.argsOfCalls(t); len(got) != 1 {
		t.Errorf("argocd ran %d times, want 1", len(got))
	}
}

func TestAFailedRenewalEndsOnTheLoginScreenAfterOneAttempt(t *testing.T) {
	srv := newStatusServer(t, http.StatusUnauthorized)
	for name, script := range map[string]string{"argocd fails": "exit 20", "argocd changes nothing": "exit 0"} {
		for path, msg := range rejections(0) {
			m := renewableModel(t, srv.URL)
			fake := putCountingArgocdOnPath(t, script)
			last := settleLogin(t, settleLogin(t, m, msg), msg)
			if last != m || last.state.Mode != model.ModeAuthRequired {
				t.Errorf("%s, %s: mode %s after a reload %t, want the login screen without one", name, path, last.state.Mode, last != m)
			}
			if got := fake.argsOfCalls(t); len(got) != 1 {
				t.Errorf("%s, %s: argocd ran %d times, want 1", name, path, len(got))
			}
		}
	}
}

func forbiddenWithAnAuthWordInItsBody() *apperrors.ArgonautError {
	return apperrors.New(apperrors.ErrorAuth, "AUTHENTICATION_FAILED", "unauthorized").WithContext("statusCode", 403)
}

func resourceTreeAnswer(t *testing.T, m *Model, status int) tea.Msg {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) }))
	defer srv.Close()
	connected := m.state.Server
	defer func() { m.state.Server = connected }()
	m.state.Server = &model.Server{BaseURL: srv.URL}
	return m.startLoadingResourceTree(model.App{Name: "web"})()
}

func openedTree(m *Model) {
	m.state.Navigation.View = model.ViewTree
	m.state.UI.TreeApp = &model.TreeAppInfo{Name: "web"}
	m.treeLoading = true
}

func TestA401OnTheResourceTreeRenewsTheLoginAndReloads(t *testing.T) {
	m := renewableModel(t, newStatusServer(t, http.StatusOK).URL)
	fake := putCountingArgocdOnPath(t, saveNewSession(t, m))
	openedTree(m)
	renewed := settleLogin(t, m, resourceTreeAnswer(t, m, http.StatusUnauthorized))
	if renewed == m || renewed.state.Server.Token != renewedToken(t) || renewed.state.Mode == model.ModeAuthRequired {
		t.Errorf("mode %s with a new model %t, want the apps with the new token", renewed.state.Mode, renewed != m)
	}
	if got := fake.argsOfCalls(t); len(got) != 1 {
		t.Errorf("argocd ran %d times, want 1", len(got))
	}
}

func TestA401OnTheResourceTreeWithoutARenewalOpensTheLoginScreen(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	m := loginTestModel(t, passwordConfig(t))
	openedTree(m)
	m = settleLogin(t, m, resourceTreeAnswer(t, m, http.StatusUnauthorized))
	if m.state.Mode != model.ModeAuthRequired || m.login.offer == nil {
		t.Errorf("mode %s, offer %+v, want the login screen with an offer", m.state.Mode, m.login.offer)
	}
}

func TestTheRenewalNoticeReplacesTheSpinnerOfTheResourceTree(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	m := renewableModel(t, prodURL)
	openedTree(m)
	m, cmd := updated(m, resourceTreeAnswer(t, m, http.StatusUnauthorized))
	m, _ = updated(m, messageOfType[loginRenewalCheckedMsg](t, cmd))
	if screen := stripANSI(m.renderMainLayout()); !strings.Contains(screen, "Renewing login…") {
		t.Errorf("the screen does not mention the renewal:\n%s", screen)
	}
}

func TestOtherErrorsOnTheResourceTreeShowTheErrorScreen(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusNotFound} {
		m := renewableModel(t, prodURL)
		fake := putCountingArgocdOnPath(t, "exit 0")
		openedTree(m)
		m = settleLogin(t, m, resourceTreeAnswer(t, m, status))
		if m.state.Mode != model.ModeError || len(fake.argsOfCalls(t)) != 0 {
			t.Errorf("status %d: mode %s and %d renewals, want the error screen and none", status, m.state.Mode, len(fake.argsOfCalls(t)))
		}
	}
}

const (
	movedURL    = "https://moved.example.com"
	otherIssuer = "https://other-login.example.com"
)

func redefinedContexts(t *testing.T) map[string]string {
	t.Helper()
	original := renewableConfig(t, prodURL)
	entry := "{server: '" + prodURL + "'"
	return map[string]string{
		"another host":                    renewableConfig(t, movedURL),
		"another root path, same host":    strings.Replace(original, entry, entry+", grpc-web-root-path: /other", 1),
		"no more certificate check":       strings.Replace(original, entry, entry+", insecure: true", 1),
		"port-forward in place of a host": strings.Replace(original, "server: '"+prodURL+"', user: prod", "server: port-forward, user: prod", 1),
	}
}

func requireStillOn(t *testing.T, before, after *Model, situation string) {
	t.Helper()
	if after != before || after.state.Server.BaseURL != prodURL || after.state.Mode != model.ModeAuthRequired {
		t.Errorf("%s: on %s in mode %s after a reload %t, want the login screen and %s",
			situation, after.state.Server.BaseURL, after.state.Mode, after != before, prodURL)
	}
}

func TestNoRenewalWhenTheContextWasRedefined(t *testing.T) {
	for change, content := range redefinedContexts(t) {
		for path, rejection := range rejections(0) {
			m := renewableModel(t, prodURL)
			writeLoginConfig(t, m.argoConfigPath, content)
			fake := putCountingArgocdOnPath(t, "exit 0")
			requireStillOn(t, m, settleLogin(t, m, rejection), change+", "+path)
			if got := fake.argsOfCalls(t); len(got) != 0 {
				t.Errorf("%s, %s: argocd ran with %q", change, path, got)
			}
		}
	}
}

func TestARenewalDoesNotFollowAContextThatIsRedefinedMeanwhile(t *testing.T) {
	for change, content := range redefinedContexts(t) {
		m := renewableModel(t, prodURL)
		redefined := filepath.Join(t.TempDir(), "redefined")
		writeLoginConfig(t, redefined, strings.ReplaceAll(content, ".c2ln", ".bmV3"))
		fake := putCountingArgocdOnPath(t, "cp '"+redefined+"' '"+m.argoConfigPath+"'")
		requireStillOn(t, m, settleLogin(t, m, rejections(0)["auth error"]), change)
		if got := fake.argsOfCalls(t); len(got) != 1 {
			t.Errorf("%s: argocd ran %d times, want 1", change, len(got))
		}
	}
}

func portForwardModel(t *testing.T, content string) *Model {
	t.Helper()
	m := loginTestModel(t, content)
	m.currentContextName = "pf"
	m.login.tunnelURL = "http://127.0.0.1:31007"
	m.login.tunnelKubeContext = "kind-prod"
	m.state.Server = &model.Server{BaseURL: m.login.tunnelURL, Token: fakeJWT(t, oidcIssuer, "x"), Insecure: true}
	return m
}

func TestARenewalInPortForwardModeKeepsTheTunnel(t *testing.T) {
	m := portForwardModel(t, renewableConfig(t, prodURL))
	fake := putCountingArgocdOnPath(t, saveNewSession(t, m))
	m, cmd := updated(m, rejections(0)["auth error"])
	m, cmd = updated(m, messageOfType[loginRenewalCheckedMsg](t, cmd))
	m, _ = updated(m, messageOfType[loginRenewedMsg](t, cmd))
	want := model.Server{BaseURL: "http://127.0.0.1:31007", Token: renewedToken(t), Insecure: true}
	if *m.state.Server != want {
		t.Errorf("server %+v, want %+v", m.state.Server, want)
	}
	if got := fake.argsOfCalls(t); len(got) != 1 || !strings.Contains(got[0], "--port-forward --port-forward-namespace argocd --kube-context kind-prod") {
		t.Errorf("argocd ran with %q, want 1 port-forward call", got)
	}
	if target := m.loginTarget(); !target.tunnelled || target.kubeContext != "kind-prod" {
		t.Errorf("after the reload: tunnelled %t to %q, want the tunnel to kind-prod", target.tunnelled, target.kubeContext)
	}
}

func TestNoLoginThroughATunnelToAnUnknownCluster(t *testing.T) {
	m := portForwardModel(t, renewableConfig(t, prodURL))
	m.login.tunnelKubeContext = ""
	fake := putCountingArgocdOnPath(t, saveNewSession(t, m))
	last := settleLogin(t, m, rejections(0)["auth error"])
	if last != m || last.state.Mode != model.ModeAuthRequired || len(fake.argsOfCalls(t)) != 0 {
		t.Errorf("mode %s, reload %t, argocd ran with %q, want the login screen and no run", last.state.Mode, last != m, fake.argsOfCalls(t))
	}
	if last.login.offer != nil {
		t.Errorf("offer %+v, want none", last.login.offer)
	}
	requireScreenLines(t, last, "Run: argocd login")
}

func TestARenewalNeverChangesWhoIsLoggedIn(t *testing.T) {
	for name, token := range map[string]string{
		"another user":   fakeJWT(t, oidcIssuer, "y"),
		"another issuer": fakeJWT(t, otherIssuer, "x"),
		"no token":       "",
		"not a JWT":      "opaque",
	} {
		m := renewableModel(t, prodURL)
		saved := filepath.Join(t.TempDir(), "saved")
		writeLoginConfig(t, saved, loginConfigYAML(prodURL, withRefreshToken(token), withToken("")))
		putCountingArgocdOnPath(t, "cp '"+saved+"' '"+m.argoConfigPath+"'")
		requireStillOn(t, m, settleLogin(t, m, rejections(0)["auth error"]), name)
	}
}

func TestSameUser(t *testing.T) {
	alice := fakeJWT(t, oidcIssuer, "alice")
	for name, tc := range map[string]struct {
		renewed, expired string
		want             bool
	}{
		"same issuer and subject": {alice, alice, true},
		"another subject":         {fakeJWT(t, oidcIssuer, "bob"), alice, false},
		"another issuer":          {fakeJWT(t, otherIssuer, "alice"), alice, false},
		"no subject in both":      {fakeJWT(t, oidcIssuer, ""), fakeJWT(t, oidcIssuer, ""), false},
		"no issuer in both":       {fakeJWT(t, "", "alice"), fakeJWT(t, "", "alice"), false},
		"no token in both":        {"", "", false},
	} {
		if got := sameUser(tc.renewed, tc.expired); got != tc.want {
			t.Errorf("%s: got %t, want %t", name, got, tc.want)
		}
	}
}

func TestA401WithAnUnreadableBodyRenewsTheLogin(t *testing.T) {
	for _, stalls := range []bool{false, true} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "100")
			w.WriteHeader(http.StatusUnauthorized)
			w.(http.Flusher).Flush()
			if stalls {
				<-r.Context().Done()
			}
		}))
		m := renewableModel(t, srv.URL)
		a1ShortDelays(t)
		appcontext.SetRequestTimeout(200 * time.Millisecond)
		for name, load := range map[string]func() tea.Msg{
			"userinfo": func() tea.Msg { return checkServerAuth(m.state.Server, 0) },
			"app list": func() tea.Msg { return m.startLoadingApplications()() },
			"tree":     func() tea.Msg { return m.startLoadingResourceTree(model.App{Name: "web"})() },
		} {
			m.login.renewal = renewalAllowed
			m, _ := updated(m, load())
			if m.login.renewal != renewalChecking {
				t.Errorf("%s, stalls %t: stage %d, want a started renewal", name, stalls, m.login.renewal)
			}
		}
		srv.CloseClientConnections()
		srv.Close()
	}
}

func TestTheLoginScreenStopsTheTreeWatch(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	for name, msg := range rejections(0) {
		if name == "userinfo" {
			continue
		}
		m := loginTestModel(t, passwordConfig(t))
		openedTree(m)
		stopped, done := 0, m.treeStreamDone
		m.treeWatchCleanups = []func(){func() { stopped++ }}
		m = settleLogin(t, m, msg)
		select {
		case <-done:
		default:
			t.Errorf("%s: the reader of tree events still waits", name)
		}
		if stopped != 1 || m.state.Mode != model.ModeAuthRequired {
			t.Errorf("%s: %d watches stopped in mode %s, want 1 on the login screen", name, stopped, m.state.Mode)
		}
	}
}

func TestATunnelIsNotRenewedWithTheTokenOfADirectServer(t *testing.T) {
	putFakeArgocdOnPath(t, "exit 0")
	m := portForwardModel(t, renewableConfig(t, prodURL))
	content := strings.Replace(renewableConfig(t, prodURL), "server: port-forward, user: pf", "server: dev.example.com, user: pf", 1)
	writeLoginConfig(t, m.argoConfigPath, content)
	last := settleLogin(t, m, rejections(0)["auth error"])
	if last != m || last.state.Mode != model.ModeAuthRequired {
		t.Errorf("mode %s after a reload %t, want the login screen", last.state.Mode, last != m)
	}
	requireScreenLines(t, last, "Server: https://dev.example.com")
}

func TestNoRenewalForAnythingButA401(t *testing.T) {
	forbidden := forbiddenWithAnAuthWordInItsBody()
	for name, msg := range map[string]tea.Msg{
		"403 auth error":       model.AuthErrorMsg{Error: forbidden},
		"403 structured error": model.StructuredErrorMsg{Error: forbidden},
		"403 on userinfo":      model.AuthValidationResultMsg{Mode: model.ModeAuthRequired},
		"error without status": model.AuthErrorMsg{Error: errors.New("401 unauthorized token")},
	} {
		m := renewableModel(t, prodURL)
		fake := putCountingArgocdOnPath(t, "exit 0")
		m = settleLogin(t, m, msg)
		if m.state.Mode != model.ModeAuthRequired || len(fake.argsOfCalls(t)) != 0 {
			t.Errorf("%s: mode %s and %d renewals, want the login screen and none", name, m.state.Mode, len(fake.argsOfCalls(t)))
		}
	}
}

func TestUserinfoTellsA401FromA403(t *testing.T) {
	for status, want := range map[int]bool{401: true, 403: false} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte("unauthorized" + map[int]string{401: ": session timeout"}[status]))
		}))
		got := checkServerAuth(&model.Server{BaseURL: srv.URL}, 0).(model.AuthValidationResultMsg)
		srv.Close()
		if got.Mode != model.ModeAuthRequired || got.Rejected != want {
			t.Errorf("status %d: got %+v, want rejected %t", status, got, want)
		}
	}
}

func TestNoRenewalWhereArgocdCannotRenew(t *testing.T) {
	expired := fakeJWT(t, oidcIssuer, "x")
	renewable := renewableConfig(t, prodURL)
	for name, content := range map[string]string{
		"no refresh token":           loginConfigYAML(prodURL, withToken(expired), withToken("")),
		"core mode":                  strings.Replace(renewable, "server: '"+prodURL+"'}", "server: '"+prodURL+"', core: true}", 1),
		"user has another name":      strings.ReplaceAll(strings.Replace(renewable, "user: prod}", "user: alice}", 1), "{name: prod, auth", "{name: alice, auth"),
		"config that does not parse": "contexts: [",
	} {
		m := renewableModel(t, prodURL)
		writeLoginConfig(t, m.argoConfigPath, content)
		fake := putCountingArgocdOnPath(t, "exit 0")
		m = settleLogin(t, m, model.AuthErrorMsg{Error: rejectedWithStatus(401)})
		if m.state.Mode != model.ModeAuthRequired || len(fake.argsOfCalls(t)) != 0 {
			t.Errorf("%s: mode %s and %d renewals, want the login screen and none", name, m.state.Mode, len(fake.argsOfCalls(t)))
		}
	}
}

func TestNoRenewalThroughTheShippedDexBecauseDex246LocksUpOnARefresh(t *testing.T) {
	for name, token := range map[string]string{
		"shipped Dex":                          fakeJWT(t, dexIssuer, "x"),
		"shipped Dex behind a root path":       fakeJWT(t, "https://example.com/argo/api/dex", "x"),
		"shipped Dex with a slash":             fakeJWT(t, dexIssuer+"/", "x"),
		"issuer that cannot be read":           "opaque",
		"token without an issuer":              fakeJWT(t, "", "x"),
		"no saved token, only a refresh token": "",
	} {
		for path, rejection := range rejections(0) {
			m := renewableModel(t, prodURL)
			m.state.Server.Token = token
			writeLoginConfig(t, m.argoConfigPath, loginConfigYAML(prodURL, withRefreshToken(token), withToken("")))
			fake := putCountingArgocdOnPath(t, "exit 0")
			last := settleLogin(t, m, rejection)
			requireStillOn(t, m, last, name+", "+path)
			if got := fake.argsOfCalls(t); len(got) != 0 {
				t.Errorf("%s, %s: argocd ran with %q", name, path, got)
			}
			if last.login.offer == nil {
				t.Errorf("%s, %s: the login screen offers no login", name, path)
			}
		}
	}
}

func TestTheSavedSessionDecidesWhetherARenewalIsSafe(t *testing.T) {
	m := renewableModel(t, prodURL)
	savedByDex := withRefreshToken(fakeJWT(t, dexIssuer, "x"))
	writeLoginConfig(t, m.argoConfigPath, loginConfigYAML(prodURL, savedByDex, withToken("")))
	fake := putCountingArgocdOnPath(t, "exit 0")
	requireStillOn(t, m, settleLogin(t, m, rejections(0)["auth error"]), "Dex session saved in the config")
	if got := fake.argsOfCalls(t); len(got) != 0 {
		t.Errorf("argocd would refresh the saved Dex session: %q", got)
	}
}

func TestARenewalWorksWithADirectProviderWhoseAddressSpeaksOfDex(t *testing.T) {
	for _, issuer := range []string{"https://dex.example.com", "https://login.example.com/api/dex-realm"} {
		token := fakeJWT(t, issuer, "x")
		if !refreshIsSafe(token) {
			t.Errorf("%s counts as the shipped Dex", issuer)
		}
	}
}

func TestNoRenewalWithoutTheArgocdCLI(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if m := settleLogin(t, renewableModel(t, prodURL), model.AuthErrorMsg{Error: rejectedWithStatus(401)}); m.state.Mode != model.ModeAuthRequired {
		t.Errorf("mode %s, want the login screen", m.state.Mode)
	}
}

func TestNoRenewalBehindTheContextPicker(t *testing.T) {
	m := renewableModel(t, prodURL)
	fake := putCountingArgocdOnPath(t, "exit 0")
	m.state.Navigation.View = model.ViewContexts
	for _, msg := range rejections(0) {
		m = settleLogin(t, m, msg)
	}
	if m.state.Navigation.View != model.ViewContexts || len(fake.argsOfCalls(t)) != 0 {
		t.Errorf("view %s and %d renewals, want the picker and none", m.state.Navigation.View, len(fake.argsOfCalls(t)))
	}
}

func TestAuthErrorsDuringARenewalDoNotOpenTheLoginScreen(t *testing.T) {
	putCountingArgocdOnPath(t, "exit 0")
	for _, stage := range []renewalStage{renewalChecking, renewalRunning} {
		m := renewableModel(t, prodURL)
		m.login.renewal = stage
		m.state.Mode = model.ModeLoading
		for name, msg := range rejections(0) {
			next, cmd := updated(m, msg)
			if len(loginRelated(messagesOf(cmd))) != 0 || next.state.Mode != model.ModeLoading {
				t.Errorf("%s in stage %d interrupts the renewal, mode %s", name, stage, next.state.Mode)
			}
		}
	}
}

func TestRenewalMessagesOutOfTurnAreDropped(t *testing.T) {
	reload := &model.ContextSwitchResultMsg{Server: &model.Server{}, ContextName: "prod"}
	for name, tc := range map[string]struct {
		stage renewalStage
		msg   tea.Msg
	}{
		"check of an old epoch":    {renewalChecking, loginRenewalCheckedMsg{args: []string{"account"}, switchEpoch: -1}},
		"result of an old epoch":   {renewalRunning, loginRenewedMsg{reload: reload, switchEpoch: -1}},
		"check without a renewal":  {renewalAllowed, loginRenewalCheckedMsg{args: []string{"account"}}},
		"result without a renewal": {renewalAllowed, loginRenewedMsg{reload: reload}},
	} {
		m := renewableModel(t, prodURL)
		m.login.renewal = tc.stage
		next, cmd := updated(m, tc.msg)
		if next != m || cmd != nil || m.login.renewal != tc.stage {
			t.Errorf("%s was applied", name)
		}
	}
}

func TestTheNextRenewalIsAllowedOnlyAfterAppsHaveLoaded(t *testing.T) {
	m := renewableModel(t, prodURL)
	m.login.renewal = renewalSpent
	if _, renewing := m.renewLogin(true); renewing {
		t.Error("a second renewal started before the apps loaded")
	}
	m, _ = updated(m, model.AppsLoadedMsg{SwitchEpoch: m.switchEpoch})
	if _, renewing := m.renewLogin(true); !renewing {
		t.Error("no renewal after the apps loaded")
	}
}

func TestAppsThatLoadDuringARenewalDoNotDropTheNewToken(t *testing.T) {
	for _, stage := range []renewalStage{renewalChecking, renewalRunning} {
		m := renewableModel(t, prodURL)
		m.login.renewal = stage
		m, _ = updated(m, model.AppsLoadedMsg{SwitchEpoch: m.switchEpoch})
		if m.login.renewal != stage {
			t.Errorf("stage %d became %d", stage, m.login.renewal)
		}
	}
	m := renewableModel(t, prodURL)
	m.login.renewal = renewalRunning
	m, _ = updated(m, model.AppsLoadedMsg{SwitchEpoch: m.switchEpoch})
	reload := &model.ContextSwitchResultMsg{Server: &model.Server{BaseURL: prodURL, Token: "renewed"}, ContextName: "prod"}
	m, _ = updated(m, loginRenewedMsg{reload: reload, switchEpoch: m.switchEpoch})
	if m.state.Server.Token != "renewed" {
		t.Error("the renewed token was dropped")
	}
}

func TestASpentRenewalStaysSpentAfterALoginButNotInAnotherContext(t *testing.T) {
	m := renewableModel(t, prodURL)
	for contextName, want := range map[string]renewalStage{"prod": renewalSpent, "dev": renewalAllowed} {
		m.login.renewal = renewalSpent
		next, _ := m.handleContextSwitchResult(model.ContextSwitchResultMsg{Server: &model.Server{}, ContextName: contextName})
		if got := next.(*Model).login.renewal; got != want {
			t.Errorf("after a reload of %s: stage %d, want %d", contextName, got, want)
		}
	}
}

func TestRenewalArguments(t *testing.T) {
	const renew = "account get-user-info --argocd-context "
	for contextName, want := range map[string]string{
		"dev": renew + "dev --core=false --port-forward=false --port-forward-namespace= --server dev.example.com:8080 --insecure=true --plaintext=true --config /tmp/argo config --grpc-web --grpc-web-root-path=/argo --client-crt /c.pem --client-crt-key /k.pem",
		"pf":  renew + "pf --core=false --port-forward --port-forward-namespace argo-ns --kube-context kind-prod --insecure=false --plaintext=true --config /tmp/argo config --grpc-web-root-path= --client-crt /c.pem --client-crt-key /k.pem",
	} {
		cfg := loginTestConfig(fakeJWT(t, oidcIssuer, "x"))
		for i := range cfg.Users {
			cfg.Users[i].RefreshToken = loginMarker
		}
		target := loginTestTarget(contextName)
		target.clientCert = clientCertFiles{cert: "/c.pem", key: "/k.pem"}
		target.running, _ = target.serverIn(cfg)
		if got := strings.Join(renewalArgs(cfg, target), " "); got != want {
			t.Errorf("%s:\n got %s\nwant %s", contextName, got, want)
		}
	}
}

func TestTheRenewalShowsAndLogsNothingFromArgocd(t *testing.T) {
	logs := captureDebugLogs(t)
	m := renewableModel(t, prodURL)
	putCountingArgocdOnPath(t, "echo "+loginMarker+"-out; echo "+loginMarker+"-err >&2; cat; exit 20")
	m = settleLogin(t, m, model.AuthErrorMsg{Error: rejectedWithStatus(401)})
	if strings.Contains(m.renderAuthRequiredView()+logs.String(), loginMarker) {
		t.Errorf("a secret or the output of argocd is on the screen or in the log:\n%s", logs)
	}
	if !strings.Contains(logs.String(), "command=\"account get-user-info\" exitCode=20") {
		t.Errorf("the exit code is not in the log:\n%s", logs)
	}
}

func TestARenewalThatHangsIsStopped(t *testing.T) {
	putFakeArgocdOnPath(t, "exec sleep 60")
	started := time.Now()
	runArgocdQuietly([]string{"account", "get-user-info"}, 50*time.Millisecond)
	if took := time.Since(started); took > 10*time.Second {
		t.Errorf("the renewal took %s", took)
	}
}

func TestTheScreenSaysThatTheLoginIsBeingRenewed(t *testing.T) {
	m := renewableModel(t, prodURL)
	putCountingArgocdOnPath(t, "exit 0")
	m, cmd := updated(m, model.AuthErrorMsg{Error: rejectedWithStatus(401)})
	if screen := stripANSI(m.renderMainLayout()); strings.Contains(screen, "Renewing login…") {
		t.Error("the screen speaks of a renewal before there is one")
	}
	m, _ = updated(m, messageOfType[loginRenewalCheckedMsg](t, cmd))
	if screen := stripANSI(m.renderMainLayout()); !strings.Contains(screen, "Renewing login…") {
		t.Errorf("the screen does not mention the renewal:\n%s", screen)
	}
}
