package sort

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

type p13Item struct{ key model.SortKey }

func (i p13Item) SortKey() model.SortKey { return i.key }

// p13Fixture covers status casing, whitespace, empty and unknown values,
// names equal up to case, kinds equal up to case, and an exact duplicate.
func p13Fixture() []p13Item {
	keys := []model.SortKey{
		{Health: "Degraded", Sync: "OutOfSync", Kind: "Deployment", Name: "api"},
		{Health: "healthy", Sync: "synced", Kind: "Service", Name: "Api"},
		{Health: "", Sync: "", Kind: "ConfigMap", Name: "api"},
		{Health: "Weird", Sync: "Strange", Kind: "Deployment", Name: "beta"},
		{Health: " Healthy ", Sync: "Synced ", Kind: "Pod", Name: "alpha"},
		{Health: "Missing", Sync: "Unknown", Kind: "service", Name: "Beta"},
		{Health: "Progressing", Sync: "OutOfSync", Kind: "Deployment", Name: "api"},
		{Health: "Degraded", Sync: "OutOfSync", Kind: "Deployment", Name: "api"},
		{Health: "Suspended", Sync: "Synced", Kind: "Job", Name: "gamma"},
		{Health: "Unknown", Sync: "Unknown", Kind: "Job", Name: "Gamma"},
	}
	items := make([]p13Item, len(keys))
	for i, k := range keys {
		items[i] = p13Item{key: k}
	}
	return items
}

func p13Configs() []model.SortConfig {
	var configs []model.SortConfig
	for _, f := range []model.SortField{model.SortFieldName, model.SortFieldHealth, model.SortFieldSync, "bogus", ""} {
		for _, d := range []model.SortDirection{model.SortAsc, model.SortDesc, "sideways"} {
			configs = append(configs, model.SortConfig{Field: f, Direction: d})
		}
	}
	return configs
}

// p13Matrix prints less(items[i], items[j]) as one row of 0/1 per i.
func p13Matrix(config model.SortConfig, items []p13Item) string {
	less := comparatorGeneric[p13Item](config)
	var b strings.Builder
	fmt.Fprintf(&b, "field=%q direction=%q\n", config.Field, config.Direction)
	for _, a := range items {
		for _, c := range items {
			b.WriteString(map[bool]string{true: "1", false: "0"}[less(a, c)])
		}
		b.WriteString("\n")
	}
	return b.String()
}

func p13Order(items []p13Item) string {
	parts := make([]string, len(items))
	for i, it := range items {
		k := it.key
		parts[i] = fmt.Sprintf("%q/%q/%q/%q", k.Health, k.Sync, k.Kind, k.Name)
	}
	return strings.Join(parts, "\n")
}

func p13Golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "snapshots", "char_p13_"+name+".golden")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %s: %v", path, err)
	}
	if string(want) != got {
		t.Errorf("%s differs:\n got:\n%s\nwant:\n%s", path, got, want)
	}
}

func TestChar_P13_SortComparatorMatrix(t *testing.T) {
	items := p13Fixture()
	var b strings.Builder
	for _, config := range p13Configs() {
		b.WriteString(p13Matrix(config, items))
	}
	p13Golden(t, "comparator_matrix", b.String())
}

func TestChar_P13_SortOrderPerConfig(t *testing.T) {
	var b strings.Builder
	for _, config := range p13Configs() {
		items := p13Fixture()
		Sort(items, config)
		fmt.Fprintf(&b, "field=%q direction=%q\n%s\n\n", config.Field, config.Direction, p13Order(items))
	}
	p13Golden(t, "sort_order", b.String())
}

// p13Key builds an item from "health/sync/kind/name".
func p13Key(spec string) p13Item {
	f := strings.Split(spec, "/")
	return p13Item{key: model.SortKey{Health: f[0], Sync: f[1], Kind: f[2], Name: f[3]}}
}

type p13Case struct {
	what   string
	config model.SortConfig
	a, b   string
	want   bool
}

func p13RunCases(t *testing.T, cases []p13Case) {
	t.Helper()
	for _, c := range cases {
		less := comparatorGeneric[p13Item](c.config)
		if got := less(p13Key(c.a), p13Key(c.b)); got != c.want {
			t.Errorf("%s: less(%q, %q) = %v, want %v", c.what, c.a, c.b, got, c.want)
		}
	}
}

var (
	p13Name       = model.SortConfig{Field: model.SortFieldName, Direction: model.SortAsc}
	p13NameDesc   = model.SortConfig{Field: model.SortFieldName, Direction: model.SortDesc}
	p13Health     = model.SortConfig{Field: model.SortFieldHealth, Direction: model.SortAsc}
	p13HealthDesc = model.SortConfig{Field: model.SortFieldHealth, Direction: model.SortDesc}
	p13Sync       = model.SortConfig{Field: model.SortFieldSync, Direction: model.SortAsc}
)

func TestChar_P13_SortComparatorStatusCases(t *testing.T) {
	p13RunCases(t, []p13Case{
		{"health first", p13Health, "Degraded///z", "Healthy///a", true},
		{"health desc", p13HealthDesc, "Degraded///z", "Healthy///a", false},
		{"health tie falls back to name", p13Health, "Healthy///a", "healthy///B", true},
		{"health tie name desc", p13HealthDesc, "Healthy///a", "healthy///B", false},
		{"empty health is Unknown", p13Health, "///a", "Unknown///a", false},
		{"unknown health is Unknown", p13Health, "Weird///b", "Unknown///a", false},
		{"unknown health after Suspended", p13Health, "Suspended///z", "Weird///a", true},
		{"sync first", p13Sync, "/OutOfSync//z", "/Synced//a", true},
		{"empty sync is Unknown", p13Sync, "///a", "/Unknown//a", false},
		{"unknown sync before Synced", p13Sync, "/Odd//z", "/Synced//a", true},
		{"sync trims and folds case", p13Sync, "/ outofsync //z", "/Unknown//a", true},
		{"status, name equal: kind decides", p13Health, "Healthy//Service/api", "Healthy//Deployment/api", false},
		{"status, name equal: kind desc", p13HealthDesc, "Healthy//Service/api", "Healthy//Deployment/api", true},
	})
}

func TestChar_P13_SortComparatorNameCases(t *testing.T) {
	p13RunCases(t, []p13Case{
		{"name is case-insensitive", p13Name, "///a", "///B", true},
		{"name desc", p13NameDesc, "///a", "///B", false},
		{"name ignores health", p13Name, "Healthy///a", "Degraded///b", true},
		{"same name: kind decides", p13Name, "//Service/api", "//deployment/API", false},
		{"same name: kind decides, reversed", p13Name, "//deployment/API", "//Service/api", true},
		{"same name: kind desc", p13NameDesc, "//deployment/API", "//Service/api", false},
		{"same name: kind desc, reversed", p13NameDesc, "//Service/api", "//deployment/API", true},
		{"equal keys asc", p13Name, "//Pod/api", "//pod/API", false},
		{"equal keys desc", p13NameDesc, "//Pod/api", "//pod/API", false},
		{"unknown field sorts by name", model.SortConfig{Field: "bogus", Direction: model.SortAsc}, "Healthy///a", "Degraded///b", true},
		{"unknown direction is ascending", model.SortConfig{Field: model.SortFieldName, Direction: "up"}, "///a", "///b", true},
	})
}
