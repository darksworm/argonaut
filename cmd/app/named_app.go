package main

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

func (m *Model) appNamedInCommandOrNotice(arg string) (app model.App, refusal tea.Cmd) {
	if len(m.appsNamed(arg)) == 0 {
		return model.App{}, m.syncPolicyNotice("App not found: " + arg)
	}
	return m.appNamedInCommand(arg)
}

func (m *Model) appNamedInCommand(arg string) (app model.App, refusal tea.Cmd) {
	matches := m.appsNamed(arg)
	switch len(matches) {
	case 0:
		return model.App{}, commandStatusCmd("App not found: " + arg)
	case 1:
		return matches[0], nil
	default:
		return model.App{}, m.refuseAmbiguousAppName(matches[0].Name)
	}
}

func (m *Model) refuseAmbiguousAppName(name string) tea.Cmd {
	return m.syncPolicyNotice("Multiple apps named " + name + " — pass namespace/name or select one")
}

func (m *Model) appsNamed(arg string) []model.App {
	namespace, name, qualified := splitNamedApp(arg)
	var matches []model.App
	for i := range m.state.Apps {
		app := m.state.Apps[i]
		if !strings.EqualFold(app.Name, name) {
			continue
		}
		if qualified && !strings.EqualFold(appNamespaceOrEmpty(app.AppNamespace), namespace) {
			continue
		}
		matches = append(matches, app)
	}
	return matches
}

func splitNamedApp(arg string) (namespace, name string, qualified bool) {
	namespace, name, ok := strings.Cut(arg, "/")
	if !ok || namespace == "" || name == "" || strings.Contains(name, "/") {
		return "", arg, false
	}
	return namespace, name, true
}
