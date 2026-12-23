package packaging_test

import (
	"os"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"
)

type nfpmEntry struct {
	ID          string   `yaml:"id"`
	PackageName string   `yaml:"package_name"`
	Provides    []string `yaml:"provides"`
	Conflicts   []string `yaml:"conflicts"`
}

type goreleaserConfig struct {
	ProjectName string      `yaml:"project_name"`
	NFPMs       []nfpmEntry `yaml:"nfpms"`
}

func loadReleaseConfig(t *testing.T) goreleaserConfig {
	t.Helper()
	raw, err := os.ReadFile("../.goreleaser.release.yml")
	if err != nil {
		t.Fatalf("read goreleaser config: %v", err)
	}
	var cfg goreleaserConfig
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("parse goreleaser config: %v", err)
	}
	if len(cfg.NFPMs) == 0 {
		t.Fatal("goreleaser config has no nfpms entries")
	}
	return cfg
}

// apk treats a package that provides its own name as conflicting with itself,
// so "apk add" refuses it. That broke the argonaut 2.20.1 apk on Alpine.
// dpkg and rpm ignore such entries, so they only ever mattered for apk.
func TestNFPMPackagesDoNotProvideOrConflictWithThemselves(t *testing.T) {
	cfg := loadReleaseConfig(t)
	for _, pkg := range cfg.NFPMs {
		name := pkg.PackageName
		if name == "" {
			name = cfg.ProjectName
		}
		if slices.Contains(pkg.Provides, name) {
			t.Errorf("nfpms %q: package %q provides its own name, so apk add refuses it as conflicting with itself (dpkg and rpm ignore the entry)", pkg.ID, name)
		}
		if slices.Contains(pkg.Conflicts, name) {
			t.Errorf("nfpms %q: package %q conflicts with its own name, so apk add refuses it (dpkg and rpm ignore the entry)", pkg.ID, name)
		}
	}
}
