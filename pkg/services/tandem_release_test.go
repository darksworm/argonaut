package services

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"text/template"

	"gopkg.in/yaml.v3"
)

const (
	tandemB2ReleaseFile     = "../../.goreleaser.release.yml"
	tandemB2DownloadURL     = "https://dl.example/"
	tandemB2VersionVariable = "appVersion"
)

type tandemB2ReleaseConfig struct {
	ProjectName string `yaml:"project_name"`
	Builds      []struct{ Goos, Goarch []string }
	Archives    []struct {
		Formats      []string
		NameTemplate string `yaml:"name_template"`
	}
	NFPMs []struct {
		Formats          []string
		FileNameTemplate string `yaml:"file_name_template"`
	} `yaml:"nfpms"`
}

type tandemB2Platform struct{ os, arch string }

func tandemB2LoadReleaseConfig(t *testing.T) tandemB2ReleaseConfig {
	t.Helper()
	var cfg tandemB2ReleaseConfig
	if err := yaml.Unmarshal([]byte(tandemB2ReadFile(t, tandemB2ReleaseFile)), &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Builds) != 1 || len(cfg.Archives) != 1 || len(cfg.NFPMs) == 0 {
		t.Fatalf("%d builds, %d archives and %d nfpms, want 1, 1 and at least 1", len(cfg.Builds), len(cfg.Archives), len(cfg.NFPMs))
	}
	return cfg
}

func tandemB2ReadFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func (cfg tandemB2ReleaseConfig) platforms() []tandemB2Platform {
	var platforms []tandemB2Platform
	for _, goos := range cfg.Builds[0].Goos {
		for _, goarch := range cfg.Builds[0].Goarch {
			platforms = append(platforms, tandemB2Platform{goos, goarch})
		}
	}
	return platforms
}

func (cfg tandemB2ReleaseConfig) baseName(t *testing.T, nameTemplate string, p tandemB2Platform) string {
	t.Helper()
	tmpl, err := template.New("asset").Option("missingkey=error").Parse(nameTemplate)
	if err != nil {
		t.Fatal(err)
	}
	var name strings.Builder
	fields := map[string]string{"ProjectName": cfg.ProjectName, "Version": "9.8.7", "Os": p.os, "Arch": p.arch}
	if err := tmpl.Execute(&name, fields); err != nil {
		t.Fatal(err)
	}
	return name.String()
}

func (cfg tandemB2ReleaseConfig) archiveName(t *testing.T, p tandemB2Platform) string {
	t.Helper()
	return cfg.baseName(t, cfg.Archives[0].NameTemplate, p) + "." + cfg.Archives[0].Formats[0]
}

func (cfg tandemB2ReleaseConfig) linuxPackageNames(t *testing.T, p tandemB2Platform) []string {
	t.Helper()
	var names []string
	for _, pkg := range cfg.NFPMs {
		for _, format := range pkg.Formats {
			names = append(names, cfg.baseName(t, pkg.FileNameTemplate, p)+"."+format)
		}
	}
	return names
}

func (cfg tandemB2ReleaseConfig) releaseListedByName(t *testing.T) *GitHubRelease {
	t.Helper()
	names := []string{"checksums.txt"}
	for _, p := range cfg.platforms() {
		names = append(names, cfg.archiveName(t, p))
		if p.os == "linux" {
			names = append(names, cfg.linuxPackageNames(t, p)...)
		}
	}
	slices.Sort(names)
	if distinct := len(slices.Compact(slices.Clone(names))); distinct != len(names) || distinct < 11 {
		t.Fatalf("the release holds %d assets with %d distinct names, want at least 11, all distinct: %v", len(names), distinct, names)
	}
	for i := range names {
		names[i] = tandemB2DownloadURL + names[i]
	}
	return p8Release(names...)
}

func TestTandem_ReleaseNames_TheUpdaterPicksTheArchiveGoreleaserNames(t *testing.T) {
	cfg := tandemB2LoadReleaseConfig(t)
	release := cfg.releaseListedByName(t)
	archiveURLs := map[tandemB2Platform]string{}
	for _, p := range cfg.platforms() {
		archiveURLs[p] = tandemB2DownloadURL + cfg.archiveName(t, p)
		if got, _ := findExactAssetURL(release, p.os, p.arch); got != archiveURLs[p] {
			t.Errorf("%s/%s: the updater picks %q, want %q", p.os, p.arch, got, archiveURLs[p])
		}
	}
	if len(archiveURLs) < 4 {
		t.Fatalf("checked %d platforms, want at least 4", len(archiveURLs))
	}
	want := archiveURLs[tandemB2Platform{runtime.GOOS, runtime.GOARCH}]
	if got := (&UpdateServiceImpl{}).findDownloadURL(release); got != want {
		t.Errorf("on this platform the updater picks %q, want %q", got, want)
	}
}

var tandemB2LinkerVariable = regexp.MustCompile(`-X[ =]([^\s=]+)=`)

func TestTandem_ReleaseNames_EveryBuildSetsTheVersionVariableOfTheApp(t *testing.T) {
	builds := []string{tandemB2ReleaseFile, "../../e2e/testmain_test.go", "../../packaging/aur/argonaut-git/PKGBUILD"}
	for _, build := range builds {
		targets := tandemB2LinkerVariable.FindAllStringSubmatch(tandemB2ReadFile(t, build), -1)
		if len(targets) != 1 || targets[0][1] != "main."+tandemB2VersionVariable {
			t.Errorf("%s sets the linker variables %v, want only main.%s", build, targets, tandemB2VersionVariable)
		}
	}
	if declared := tandemB2StringVariables(t, "../../cmd/app"); !slices.Contains(declared, tandemB2VersionVariable) {
		t.Errorf("cmd/app declares the string variables %v, want %s among them", declared, tandemB2VersionVariable)
	}
}

func tandemB2StringVariables(t *testing.T, dir string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	parsed := 0
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, tandemB2StringVariablesOf(file)...)
		parsed++
	}
	if parsed < 20 {
		t.Fatalf("parsed %d files in %s, want at least 20", parsed, dir)
	}
	return names
}

func tandemB2StringVariablesOf(file *ast.File) []string {
	var names []string
	for _, decl := range file.Decls {
		vars, ok := decl.(*ast.GenDecl)
		if !ok || vars.Tok != token.VAR {
			continue
		}
		for _, spec := range vars.Specs {
			names = append(names, tandemB2StringVariable(spec.(*ast.ValueSpec))...)
		}
	}
	return names
}

func tandemB2StringVariable(spec *ast.ValueSpec) []string {
	if len(spec.Names) != 1 || len(spec.Values) != 1 {
		return nil
	}
	if value, ok := spec.Values[0].(*ast.BasicLit); !ok || value.Kind != token.STRING {
		return nil
	}
	return []string{spec.Names[0].Name}
}
