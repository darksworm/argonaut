package main

import (
	"fmt"
	"slices"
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

func TestL7_EachCommandThatRefusesAValueSaysWhatIsWrongWithIt(t *testing.T) {
	m := s4Model(t)
	refusing := 0
	for _, c := range m.autocompleteEngine.GetAllCommands() {
		typed := c.Command + " no-such-thing"
		if m.validateCommand(typed) {
			continue
		}
		refusing++
		if got := m.invalidCommandReason(typed); got == unknownCommandText {
			t.Errorf(":%s exists, but the command bar says %q", typed, got)
		}
	}
	if refusing < 16 {
		t.Fatalf("%d commands refuse an unknown value, want at least 16", refusing)
	}
}

func TestL7_EachAllowedFormOffersOnlyCommandsThatRun(t *testing.T) {
	m := s4Model(t)
	for name, form := range allowedCommandForms {
		for _, command := range commandsOfForm(form) {
			if !m.validateCommand(command) {
				t.Errorf("the form of :%s offers :%s, which does not run", name, command)
			}
		}
	}
}

func TestL7_TheSortFormOffersEveryFieldAndDirection(t *testing.T) {
	offered := commandsOfForm(allowedCommandForms["sort"])
	for _, field := range model.ValidSortFields() {
		for _, direction := range model.ValidSortDirections() {
			if want := fmt.Sprintf("sort %s %s", field, direction); !slices.Contains(offered, want) {
				t.Errorf("the form of :sort does not offer :%s", want)
			}
		}
	}
}

func commandsOfForm(form string) []string {
	commands := []string{""}
	for _, word := range strings.Fields(strings.TrimPrefix(form, ":")) {
		var longer []string
		for _, command := range commands {
			for _, choice := range strings.Split(strings.Trim(word, "[]"), "|") {
				longer = append(longer, strings.TrimSpace(command+" "+choice))
			}
		}
		commands = longer
	}
	return commands
}

func TestL7_ScopeArgumentThatMatchesNothingComesBackAsTyped(t *testing.T) {
	m := s4Model(t)
	for _, kind := range []string{"cluster", "namespace", "project", "appset"} {
		if name := m.scopeArgName(kind, "No-Such-Thing"); name != "No-Such-Thing" {
			t.Errorf("%s: got %q, want the typed name", kind, name)
		}
	}
}
