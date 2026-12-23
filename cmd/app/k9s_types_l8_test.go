//go:build unix

package main

import (
	"slices"
	"testing"
)

func TestL8_K9sOpensFilteredOnTheResourceName(t *testing.T) {
	for _, tc := range []struct {
		name string
		want []string
	}{
		{"web-0", []string{"-c", "pod /web-0"}},
		{"", []string{"-c", "pod"}},
	} {
		if got := k9sResourceFilterArgs(K9sResourceParams{Kind: "Pod", Name: tc.name}); !slices.Equal(got, tc.want) {
			t.Errorf("name %q: k9s arguments = %q, want %q", tc.name, got, tc.want)
		}
	}
}
