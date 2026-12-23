package main

import (
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestL7_CommandWordRunsInAnyCase(t *testing.T) {
	for _, typed := range []string{"CLUSTER in-cluster", "Cls in-cluster"} {
		m := s4Model(t)
		s4Enter(m, typed)
		if got := m.state.Navigation.View; got != model.ViewNamespaces {
			t.Errorf(":%s leads to the %s view, want the %s of that cluster", typed, got, model.ViewNamespaces)
		}
	}
}

func TestL7_EachCommandThatChecksItsArgumentHasAnUnknownText(t *testing.T) {
	m := s4Model(t)
	checked := map[string]bool{}
	for _, c := range m.autocompleteEngine.GetAllCommands() {
		if m.commandArgExists(commandCall{name: c.Command, arg: "no-such-thing"}) {
			continue
		}
		checked[c.Command] = true
		if text := unknownArgStatus[c.Command]; !strings.HasPrefix(text, "Unknown ") || !strings.HasSuffix(text, ": ") {
			t.Errorf(":%s checks its argument, but its unknown text is %q", c.Command, text)
		}
	}
	for name := range unknownArgStatus {
		if !checked[name] {
			t.Errorf(":%s has an unknown text, but its argument is not checked", name)
		}
	}
	if len(checked) < 6 {
		t.Fatalf("%d commands check their argument, want at least 6", len(checked))
	}
}

func TestL7_ScopeArgumentThatMatchesNothingComesBackAsTyped(t *testing.T) {
	m := s4Model(t)
	for _, kind := range []string{"cluster", "namespace", "project", "appset"} {
		if name, ok := m.scopeArgName(kind, "No-Such-Thing"); ok || name != "No-Such-Thing" {
			t.Errorf("%s: got %q, %v, want the typed name and false", kind, name, ok)
		}
	}
}
