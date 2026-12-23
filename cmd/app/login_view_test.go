package main

import (
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func v5Offer(offer loginOffer) func(m *Model) {
	return func(m *Model) { m.login.offer = &offer }
}

func v5Browser(browser *browserLogin) func(m *Model) {
	browser.offer = &loginOffer{server: model.Server{BaseURL: "https://argocd.example.com"}}
	return func(m *Model) { m.login.browser = browser }
}

func TestChar_V5_AuthRequiredWithALoginOffer_Frames(t *testing.T) {
	v5PinTheme(t)
	password := tokenIdentity{method: loginMethodPassword, username: "alice"}
	unknown := tokenIdentity{method: loginMethodUnknown}
	cases := []v5Case{
		{"method_known", v5Offer(loginOffer{identity: password})},
		{"method_unknown", v5Offer(loginOffer{identity: unknown})},
		{"becomes_current", v5Offer(loginOffer{identity: password, becomesCurrent: true})},
		{"failed", func(m *Model) {
			m.login.offer = &loginOffer{identity: password}
			m.login.problem = "Login did not finish: Temporary HTTP server failed: listen tcp 127.0.0.1:8085: bind: address already in use"
		}},
		{"browser", v5Browser(&browserLogin{link: "https://login.example.com/auth"})},
		{"browser_link_shown", v5Browser(&browserLogin{link: "https://login.example.com/auth?" + strings.Repeat("scope=openid&", 12), linkShown: true})},
	}
	v5CheckCases(t, v5Screen{"auth_login", v5Sizes, func(m *Model) string { return m.renderAuthRequiredView() }}, cases)
}
