package api

import "testing"

func TestParseArgoVersion_CutsBuildAndPreReleaseSuffixAfterMinor(t *testing.T) {
	for _, version := range []string{"v3.1+git", "v3.1-rc1", "3.1+abc-rc2"} {
		major, minor, ok := parseArgoVersion(version)
		if !ok || major != 3 || minor != 1 {
			t.Errorf("parseArgoVersion(%q) = %d, %d, %v; want 3, 1, true", version, major, minor, ok)
		}
	}
}
