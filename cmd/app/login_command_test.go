package main

import (
	"encoding/base64"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
)

const (
	passwordIssuer = "argocd"
	dexIssuer      = "https://argocd.example.com/api/dex"
	oidcIssuer     = "https://login.example.com/realms/dev"
)

func fakeJWT(t *testing.T, issuer, subject string) string {
	t.Helper()
	payload, err := json.Marshal(map[string]any{"iss": issuer, "sub": subject, "exp": 1})
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	return encode([]byte(`{"alg":"HS256"}`)) + "." + encode(payload) + ".c2ln"
}

func TestTokenIdentity(t *testing.T) {
	notJSON := "e30." + base64.RawURLEncoding.EncodeToString([]byte("not json")) + ".c2ln"
	for name, tc := range map[string]struct {
		token string
		want  tokenIdentity
	}{
		"password":                   {fakeJWT(t, passwordIssuer, "alice:login"), tokenIdentity{loginMethodPassword, "alice"}},
		"password without a suffix":  {fakeJWT(t, passwordIssuer, "admin"), tokenIdentity{loginMethodPassword, "admin"}},
		"password without a subject": {fakeJWT(t, passwordIssuer, ""), tokenIdentity{loginMethodPassword, ""}},
		"API key":                    {fakeJWT(t, passwordIssuer, "robot:apiKey"), tokenIdentity{loginMethodPassword, "robot"}},
		"Dex":                        {fakeJWT(t, dexIssuer, "CgVhbGljZQ"), tokenIdentity{loginMethodSSO, ""}},
		"another OIDC issuer":        {fakeJWT(t, oidcIssuer, "alice:login"), tokenIdentity{loginMethodSSO, ""}},
		"no issuer":                  {fakeJWT(t, "", "alice"), tokenIdentity{loginMethodUnknown, ""}},
		"empty":                      {"", tokenIdentity{loginMethodUnknown, ""}},
		"not a JWT":                  {"unused", tokenIdentity{loginMethodUnknown, ""}},
		"2 dots but no base64":       {"a.%%%.c", tokenIdentity{loginMethodUnknown, ""}},
		"base64 that is not JSON":    {notJSON, tokenIdentity{loginMethodUnknown, ""}},
	} {
		if got := identityFromToken(tc.token); got != tc.want {
			t.Errorf("%s: got %+v, want %+v", name, got, tc.want)
		}
	}
}

func loginTestConfig(token string) *config.ArgoCLIConfig {
	return &config.ArgoCLIConfig{
		CurrentContext: "prod",
		Contexts: []config.ArgoContext{
			{Name: "prod", Server: "prod.example.com", User: "prod"},
			{Name: "dev", Server: "dev.example.com:8080", User: "dev"},
			{Name: "pf", Server: "port-forward", User: "pf"},
			{Name: "core", Server: "kubernetes", User: "core"},
			{Name: "no-server-entry", Server: "gone.example.com", User: "prod"},
			{Name: "shared-user", Server: "prod.example.com", User: "alice"},
		},
		Servers: []config.ArgoServer{
			{Server: "prod.example.com", Insecure: true, GrpcWeb: true, GrpcWebRootPath: "/argo"},
			{Server: "dev.example.com:8080", Insecure: true, PlainText: true, GrpcWeb: true, GrpcWebRootPath: "/argo"},
			{Server: "port-forward", PlainText: true},
			{Server: "kubernetes", Core: true},
		},
		Users: []config.ArgoUser{
			{Name: "prod", AuthToken: token}, {Name: "dev", AuthToken: token}, {Name: "pf", AuthToken: token},
			{Name: "core", AuthToken: token}, {Name: "alice", AuthToken: token},
		},
	}
}

type loginArgsCase struct {
	name    string
	current string
	context string
	token   string
	chosen  loginMethod
	want    string
}

func loginArgsCases(t *testing.T) []loginArgsCase {
	password, sso := fakeJWT(t, passwordIssuer, "alice:login"), fakeJWT(t, dexIssuer, "x")
	const prodFlags = " --config /tmp/argo config --grpc-web --grpc-web-root-path=/argo"
	const direct = " --core=false --port-forward=false --port-forward-namespace="
	const loginProd = "login prod.example.com" + direct + " --name prod"
	const loginDev = "login dev.example.com:8080" + direct + " --name dev"
	const prodTLS = " --insecure=true --plaintext=false"
	const devFlags = " --insecure=true --plaintext=true" + prodFlags
	const loginPF = "login --core=false --port-forward --port-forward-namespace argo-ns --kube-context kind-prod --name pf"
	const pfFlags = " --insecure=false --plaintext=true --config /tmp/argo config --grpc-web-root-path="
	return []loginArgsCase{
		{"current context, password", "prod", "prod", password, loginMethodPassword, "relogin --argocd-context prod" + prodFlags},
		{"current context, SSO", "prod", "prod", sso, loginMethodSSO, "relogin --argocd-context prod" + prodFlags},
		{"current context, no token, password", "prod", "prod", "", loginMethodPassword, loginProd + prodTLS + prodFlags},
		{"current context, no token, SSO", "prod", "prod", "", loginMethodSSO, loginProd + " --sso" + prodTLS + prodFlags},
		{"current context, token is no JWT", "prod", "prod", "unused", loginMethodPassword, loginProd + prodTLS + prodFlags},
		{"other context, password", "prod", "dev", password, loginMethodPassword, loginDev + " --username alice" + devFlags},
		{"other context, SSO", "prod", "dev", sso, loginMethodSSO, loginDev + " --sso" + devFlags},
		{"no current context", "", "dev", sso, loginMethodSSO, loginDev + " --sso" + devFlags},
		{"port-forward, password", "pf", "pf", password, loginMethodPassword, loginPF + " --username alice" + pfFlags},
		{"port-forward, SSO", "pf", "pf", sso, loginMethodSSO, loginPF + " --sso" + pfFlags},
		{"port-forward, no token", "pf", "pf", "", loginMethodPassword, loginPF + pfFlags},
		{"relogin would save the token under a name the context does not use", "shared-user", "shared-user", sso, loginMethodSSO,
			"login prod.example.com" + direct + " --name shared-user --sso" + prodTLS + prodFlags},
	}
}

func loginTestTarget(contextName string) loginTarget {
	return loginTarget{
		configPath: "/tmp/argo config", contextName: contextName, portForwardNamespace: "argo-ns",
		running: &model.Server{BaseURL: "http://127.0.0.1:31007"}, tunnelled: contextName == "pf", kubeContext: "kind-prod",
	}
}

func TestLoginArguments(t *testing.T) {
	for _, tc := range loginArgsCases(t) {
		cfg := loginTestConfig(tc.token)
		cfg.CurrentContext = tc.current
		offer := offerLogin(cfg, loginTestTarget(tc.context))
		if offer == nil {
			t.Errorf("%s: no offer", tc.name)
			continue
		}
		if got := strings.Join(offer.args(tc.chosen), " "); got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.name, got, tc.want)
		}
	}
}

func TestLoginArgumentsKeepAPathWithASpaceInOnePiece(t *testing.T) {
	offer := offerLogin(loginTestConfig(""), loginTestTarget("prod"))
	if offer == nil || !slices.Contains(offer.args(loginMethodPassword), "/tmp/argo config") {
		t.Errorf("offer %+v splits the config path", offer)
	}
}

func TestLoginArgumentsPassTheClientCertificate(t *testing.T) {
	target := loginTestTarget("prod")
	for _, token := range []string{"", fakeJWT(t, dexIssuer, "x")} {
		target.clientCert = clientCertFiles{cert: "/c.pem", key: "/k.pem"}
		args := strings.Join(offerLogin(loginTestConfig(token), target).args(loginMethodSSO), " ")
		if !strings.Contains(args, "--client-crt /c.pem --client-crt-key /k.pem") {
			t.Errorf("no client certificate in %s", args)
		}
		target.clientCert = clientCertFiles{cert: "/c.pem"}
		args = strings.Join(offerLogin(loginTestConfig(token), target).args(loginMethodSSO), " ")
		if strings.Contains(args, "--client-crt") {
			t.Errorf("a certificate without a key is in %s", args)
		}
	}
}

func TestLoginArgumentsPassTheHeaders(t *testing.T) {
	target := loginTestTarget("prod")
	target.headers = headerFlags{"cf-access-token:abc"}
	for _, token := range []string{"", fakeJWT(t, dexIssuer, "x")} {
		args := strings.Join(offerLogin(loginTestConfig(token), target).args(loginMethodSSO), " ")
		if !strings.Contains(args, "--header cf-access-token:abc") {
			t.Errorf("no header in %s", args)
		}
	}
}

func TestLoginArgumentsNeverHoldTheToken(t *testing.T) {
	for _, tc := range loginArgsCases(t) {
		cfg := loginTestConfig(tc.token)
		cfg.CurrentContext = tc.current
		args := strings.Join(offerLogin(cfg, loginTestTarget(tc.context)).args(tc.chosen), " ")
		holdsTheToken := tc.token != "" && strings.Contains(args, tc.token)
		if holdsTheToken || strings.Contains(args, "--auth-token") || strings.Contains(args, "--password") {
			t.Errorf("%s: a secret is in %s", tc.name, args)
		}
	}
}

func TestNoLoginOffer(t *testing.T) {
	for _, contextName := range []string{"", "missing", "core", "no-server-entry"} {
		if offer := offerLogin(loginTestConfig(""), loginTestTarget(contextName)); offer != nil {
			t.Errorf("context %q: got offer %+v, want none", contextName, offer)
		}
	}
}

func TestLoginOfferSaysWhenLoginChangesTheCurrentContext(t *testing.T) {
	for contextName, want := range map[string]bool{"prod": false, "dev": true} {
		if got := offerLogin(loginTestConfig(""), loginTestTarget(contextName)).becomesCurrent; got != want {
			t.Errorf("context %s: becomesCurrent %t, want %t", contextName, got, want)
		}
	}
}
