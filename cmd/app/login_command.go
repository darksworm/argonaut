package main

import (
	"encoding/base64"
	"encoding/json"
	"slices"
	"strings"

	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
)

type loginMethod string

const (
	loginMethodUnknown  loginMethod = "unknown"
	loginMethodPassword loginMethod = "password"
	loginMethodSSO      loginMethod = "sso"
)

const (
	issuerOfPasswordTokens = "argocd"
	portForwardServerName  = "port-forward"
)

type tokenIdentity struct {
	method   loginMethod
	username string
}

type clientCertFiles struct {
	cert string
	key  string
}

type loginTarget struct {
	configPath           string
	contextName          string
	portForwardNamespace string
	clientCert           clientCertFiles
	running              *model.Server
	tunnelled            bool
}

type loginOffer struct {
	identity       tokenIdentity
	server         model.Server
	becomesCurrent bool
	reloginWorks   bool
	reloginArgs    []string
	loginArgs      []string
	tlsArgs        []string
	connectionArgs []string
}

func offerLogin(cfg *config.ArgoCLIConfig, target loginTarget) *loginOffer {
	entries, found := cfg.EntriesForContext(target.contextName)
	server, err := target.serverIn(cfg)
	if !found || entries.Server.Core || err != nil {
		return nil
	}
	offer := &loginOffer{
		identity:       identityFromToken(entries.User.AuthToken),
		server:         withoutToken(server),
		becomesCurrent: cfg.CurrentContext != target.contextName,
		reloginArgs:    []string{"relogin", "--argocd-context", target.contextName},
		loginArgs:      loginArgs(entries, target),
		tlsArgs:        tlsArgs(entries.Server),
		connectionArgs: target.connectionArgs(entries.Server),
	}
	offer.reloginWorks = !offer.becomesCurrent &&
		offer.identity.method != loginMethodUnknown &&
		entries.Server.Server != portForwardServerName &&
		argocdSavesTokenWhereContextReadsIt(entries)
	return offer
}

func identityFromToken(token string) tokenIdentity {
	var claims struct {
		Issuer  string `json:"iss"`
		Subject string `json:"sub"`
	}
	payload, err := unverifiedJWTPayload(token)
	if err != nil || json.Unmarshal(payload, &claims) != nil || claims.Issuer == "" {
		return tokenIdentity{method: loginMethodUnknown}
	}
	if claims.Issuer != issuerOfPasswordTokens {
		return tokenIdentity{method: loginMethodSSO}
	}
	username, _, _ := strings.Cut(claims.Subject, ":")
	return tokenIdentity{method: loginMethodPassword, username: username}
}

func unverifiedJWTPayload(token string) ([]byte, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, base64.CorruptInputError(0)
	}
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
}

func loginArgs(entries config.ContextEntries, target loginTarget) []string {
	args := []string{"login"}
	if portForward := target.portForwardArgs(entries.Server); portForward != nil {
		args = append(args, portForward...)
	} else {
		args = append(args, entries.Server.Server)
	}
	return append(args, "--name", target.contextName)
}

func (target loginTarget) portForwardArgs(server config.ArgoServer) []string {
	if server.Server != portForwardServerName {
		return nil
	}
	return []string{"--port-forward", "--port-forward-namespace", target.portForwardNamespace}
}

func tlsArgs(server config.ArgoServer) []string {
	var args []string
	if server.Insecure {
		args = append(args, "--insecure")
	}
	if server.PlainText {
		args = append(args, "--plaintext")
	}
	return args
}

func (target loginTarget) connectionArgs(server config.ArgoServer) []string {
	args := []string{"--config", target.configPath}
	if server.GrpcWeb {
		args = append(args, "--grpc-web")
	}
	if server.GrpcWebRootPath != "" {
		args = append(args, "--grpc-web-root-path", server.GrpcWebRootPath)
	}
	return append(args, target.clientCert.args()...)
}

func (files clientCertFiles) args() []string {
	if files.cert == "" || files.key == "" {
		return nil
	}
	return []string{"--client-crt", files.cert, "--client-crt-key", files.key}
}

func argocdSavesTokenWhereContextReadsIt(entries config.ContextEntries) bool {
	return entries.User.Name == entries.Context.Name
}

func (offer *loginOffer) args(method loginMethod) []string {
	if offer.reloginWorks {
		return slices.Concat(offer.reloginArgs, offer.connectionArgs)
	}
	args := slices.Clone(offer.loginArgs)
	if method == loginMethodSSO {
		args = append(args, "--sso")
	} else if offer.identity.username != "" {
		args = append(args, "--username", offer.identity.username)
	}
	args = append(args, offer.tlsArgs...)
	return append(args, offer.connectionArgs...)
}
