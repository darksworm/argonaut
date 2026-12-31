package main

import (
	"slices"
	"testing"
)

func TestWordsAreTheDistinctTextsBetweenTheBoxesInReadingOrder(t *testing.T) {
	screens := `
 ╭──────────────────────╮╭─ Pod web ────────────╮
 │ ├── Service [web]    ││ Health      Healthy  │
 ╰──────────────────────╯╰──────────────────────╯
────────────────────────────────────────────────────────────────────────────────
 │ ├── Service [web]    ││ EVENTS               │
`
	want := []string{"Pod web", "Service [web]", "Health Healthy", "EVENTS"}
	if got := wordsOn(screens); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestWordsIgnoreWhatDiffersInEachRecording(t *testing.T) {
	cases := map[string][2]string{
		"an age":                  {"updated 4s ago", "updated 12s ago"},
		"an age in words":         {"synced 1 minute ago", "synced 5 minutes ago"},
		"a long age":              {"Age 59m", "Age 1h2m"},
		"a duration":              {"Active for 2m43s", "Active for 850ms"},
		"a part of a second":      {"Pulled in 1.234s (1.5s including waiting)", "Pulled in 902ms (12.75s including waiting)"},
		"a date":                  {"Date 2026-08-08 19:39", "Date 2027-01-02 07:01"},
		"a short commit":          {"#12 7148a354 feat: web", "#12 c7bac3fe feat: web"},
		"a commit like an age":    {"#12 7148354d feat: web", "#12 c7bac3fe feat: web"},
		"a full commit":           {"COMMIT 7148a35406006a3478b966ae82aac6e40aaee14a", "COMMIT 03c89c7506006a3478b966ae82aac6e40aaee14b"},
		"the random end of a pod": {"Pod [demo/web-595d8d78b6-kx2vz]", "Pod [demo/web-69f8ff4d78-9mqtl]"},
		"a pod that is cut off":   {"Pod [demo/web-595d8d78b6-k…", "Pod [demo/web-595d8d78b6-…"},
		"a ReplicaSet":            {"ReplicaSet [demo/web-595d8d78b6]", "ReplicaSet [demo/web-69f8ff4d78]"},
		"a pod like an age":       {"Pod [demo/web-676767676d]", "Pod [demo/web-595d8d78b6]"},
		"how often an event came": {"Started x1 · 2m ago", "Started x14 · 3m ago"},
		"the spinner":             {"⣾ Loading", "⣽ Loading"},
	}
	for name, recordings := range cases {
		t.Run(name, func(t *testing.T) {
			if first, second := wordsOn(recordings[0]), wordsOn(recordings[1]); !slices.Equal(first, second) {
				t.Errorf("got %q and %q", first, second)
			}
		})
	}
}

func TestWordsKeepWhatOnlyLooksLikeNoise(t *testing.T) {
	for _, text := range []string{
		"app-of-apps", "rollout-bluegreen", "skip-current-step", "ArgoCD: v3.6.7", "localhost:8080", "nginx:1.26", "#12", "release r9", "Ready • 1/6", ":theme",
	} {
		if got := wordsOn(text); !slices.Equal(got, []string{text}) {
			t.Errorf("%q became %q", text, got)
		}
	}
}
