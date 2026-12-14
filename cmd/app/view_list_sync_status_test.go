package main

import "testing"

func TestSyncStatusColumnText(t *testing.T) {
	cases := []struct {
		phase string
		width int
		want  string
	}{
		{phase: "", width: 12, want: "-"},
		{phase: "Succeeded", width: 12, want: "V Succeeded"},
		{phase: "Failed", width: 12, want: "! Failed"},
		{phase: "Error", width: 12, want: "! Error"},
		{phase: "Running", width: 12, want: ". Running"},
		{phase: "Terminating", width: 12, want: "Terminating"},
		{phase: "Succeeded", width: 2, want: "V"},
		{phase: "", width: 2, want: "-"},
	}
	for _, tc := range cases {
		got := syncStatusColumnText(tc.phase, tc.width)
		if got != tc.want {
			t.Fatalf("syncStatusColumnText(%q, %d) = %q, want %q", tc.phase, tc.width, got, tc.want)
		}
	}
}
