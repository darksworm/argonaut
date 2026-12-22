package main

import "testing"

func v5Offer(offer loginOffer) func(m *Model) {
	return func(m *Model) { m.login.offer = &offer }
}

func TestChar_V5_AuthRequiredWithALoginOffer_Frames(t *testing.T) {
	v5PinTheme(t)
	password := tokenIdentity{method: loginMethodPassword, username: "alice"}
	unknown := tokenIdentity{method: loginMethodUnknown}
	cases := []v5Case{
		{"method_known", v5Offer(loginOffer{identity: password})},
		{"method_unknown", v5Offer(loginOffer{identity: unknown})},
		{"becomes_current", v5Offer(loginOffer{identity: password, becomesCurrent: true})},
	}
	v5CheckCases(t, v5Screen{"auth_login", v5Sizes, func(m *Model) string { return m.renderAuthRequiredView() }}, cases)
}
