package config

import "testing"

func TestEntriesForContext(t *testing.T) {
	cfg := p12CLI()
	for context, want := range map[string]ContextEntries{
		"ok":           {Context: cfg.Contexts[0], Server: cfg.Servers[0], User: cfg.Users[0]},
		"dup-user":     {Context: cfg.Contexts[12], Server: cfg.Servers[0], User: cfg.Users[2]},
		"no-user":      {Context: cfg.Contexts[9], Server: cfg.Servers[0]},
		"unknown-user": {Context: cfg.Contexts[10], Server: cfg.Servers[0]},
	} {
		if got, found := cfg.EntriesForContext(context); !found || got != want {
			t.Errorf("%s: got %+v, %t, want %+v", context, got, found, want)
		}
	}
	for _, context := range []string{"", "missing", "no-server", "unknown-server"} {
		if got, found := cfg.EntriesForContext(context); found {
			t.Errorf("%s: got %+v, want none", context, got)
		}
	}
}
