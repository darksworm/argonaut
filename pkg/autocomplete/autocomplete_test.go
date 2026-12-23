package autocomplete

import (
	"reflect"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func createTestState() *model.AppState {
	prodCluster := "prod"
	stagingCluster := "staging"
	analyticsCluster := "analytics"
	webNamespace := "web"
	apiNamespace := "api"
	dataNamespace := "data"
	metricsNamespace := "metrics"
	ecommerceProject := "ecommerce"
	platformProject := "platform"

	state := &model.AppState{
		Apps: []model.App{
			{Name: "frontend", ClusterLabel: &prodCluster, Namespace: &webNamespace, Project: &ecommerceProject},
			{Name: "backend", ClusterLabel: &prodCluster, Namespace: &apiNamespace, Project: &ecommerceProject},
			{Name: "database", ClusterLabel: &stagingCluster, Namespace: &dataNamespace, Project: &ecommerceProject},
			{Name: "cache", ClusterLabel: &prodCluster, Namespace: &webNamespace, Project: &platformProject},
			{Name: "analytics", ClusterLabel: &analyticsCluster, Namespace: &metricsNamespace, Project: &platformProject},
		},
		Selections: *model.NewSelectionState(),
	}
	return state
}

func TestResolveAlias(t *testing.T) {
	engine := NewAutocompleteEngine()

	tests := []struct {
		input    string
		expected string
	}{
		{"cluster", "cluster"},
		{"clusters", "cluster"},
		{"cls", "cluster"},
		{"namespace", "namespace"},
		{"namespaces", "namespace"},
		{"ns", "namespace"},
		{"app", "app"},
		{"apps", "app"},
		{"applications", "app"},
		{"sync", "sync"},
		{"s", "sync"},
		{"diff", "diff"},
		{"d", "diff"},
		{"logs", "logs"},
		{"log", "logs"},
		{"l", "logs"},
		{"unknown", "unknown"},
	}

	for _, test := range tests {
		result := engine.ResolveAlias(test.input)
		if result != test.expected {
			t.Errorf("ResolveAlias(%s) = %s, expected %s", test.input, result, test.expected)
		}
	}
}

func TestGetCommandInfo(t *testing.T) {
	engine := NewAutocompleteEngine()

	info := engine.GetCommandInfo("cluster")
	if info == nil {
		t.Fatal("GetCommandInfo(cluster) should not return nil")
	}
	if info.Command != "cluster" {
		t.Errorf("Expected command 'cluster', got %s", info.Command)
	}
	if !info.TakesArg {
		t.Error("cluster command should take an argument")
	}

	info = engine.GetCommandInfo("cls")
	if info == nil || info.Command != "cluster" {
		t.Error("GetCommandInfo should resolve alias 'cls' to 'cluster'")
	}

	info = engine.GetCommandInfo("invalid")
	if info != nil {
		t.Error("GetCommandInfo(invalid) should return nil")
	}
}

func TestSyncPolicyCommandRegistered(t *testing.T) {
	engine := NewAutocompleteEngine()
	info := engine.GetCommandInfo("syncpolicy")
	if info == nil {
		t.Fatal("syncpolicy command should be registered")
	}
	if !info.TakesArg || info.ArgType != "app" {
		t.Fatalf("syncpolicy takesArg=%v argType=%q, want app", info.TakesArg, info.ArgType)
	}

	suggestions := engine.GetCommandAutocomplete(":syncpolicy ", createTestState())
	want := ":syncpolicy frontend"
	found := false
	for _, s := range suggestions {
		if s == want {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("suggestions = %v, want %q", suggestions, want)
	}
}

func TestGetCommandAutocomplete_EmptyInput(t *testing.T) {
	engine := NewAutocompleteEngine()
	state := createTestState()

	suggestions := engine.GetCommandAutocomplete(":", state)
	if len(suggestions) == 0 {
		t.Error("Should return command suggestions for ':'")
	}

	primaryCommands := []string{":all", ":app", ":cluster", ":diff", ":logs", ":namespace", ":project", ":resources", ":rollback", ":sync", ":up"}

	for _, exp := range primaryCommands {
		found := false
		for _, sug := range suggestions {
			if sug == exp {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("Expected suggestion '%s' not found in %v", exp, suggestions)
		}
	}
}

func TestGetCommandAutocomplete_CommandCompletion(t *testing.T) {
	engine := NewAutocompleteEngine()
	state := createTestState()

	suggestions := engine.GetCommandAutocomplete(":cl", state)
	expected := []string{":clear", ":cluster", ":clusters", ":cls"}

	for _, exp := range expected {
		found := false
		for _, sug := range suggestions {
			if sug == exp {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("Expected suggestion '%s' not found in %v", exp, suggestions)
		}
	}
}

func TestGetCommandAutocomplete_ArgumentCompletion(t *testing.T) {
	engine := NewAutocompleteEngine()
	state := createTestState()

	directSuggestions := engine.GetArgumentSuggestions("cluster", "", state)
	t.Logf("Direct argument suggestions for 'cluster': %v", directSuggestions)

	suggestions := engine.GetCommandAutocomplete(":cluster ", state)
	t.Logf("GetCommandAutocomplete result for ':cluster ': %v", suggestions)

	expectedClusters := []string{":cluster analytics", ":cluster prod", ":cluster staging"}
	if !reflect.DeepEqual(suggestions, expectedClusters) {
		t.Errorf("Expected %v, got %v", expectedClusters, suggestions)
	}

	suggestions = engine.GetCommandAutocomplete(":cluster p", state)
	expected := []string{":cluster prod"}
	if !reflect.DeepEqual(suggestions, expected) {
		t.Errorf("Expected %v, got %v", expected, suggestions)
	}
}

func TestGetCommandAutocomplete_FilteredSuggestions(t *testing.T) {
	engine := NewAutocompleteEngine()
	state := createTestState()

	state.Selections.ScopeClusters = model.StringSetFromSlice([]string{"prod"})

	suggestions := engine.GetCommandAutocomplete(":namespace ", state)

	expected := []string{":namespace api", ":namespace web"}
	if !reflect.DeepEqual(suggestions, expected) {
		t.Errorf("Expected %v, got %v", expected, suggestions)
	}

	state.Selections.ScopeNamespaces = model.StringSetFromSlice([]string{"web"})

	suggestions = engine.GetCommandAutocomplete(":project ", state)
	expected = []string{":project ecommerce", ":project platform"}
	if !reflect.DeepEqual(suggestions, expected) {
		t.Errorf("Expected %v, got %v", expected, suggestions)
	}

	state.Selections.ScopeProjects = model.StringSetFromSlice([]string{"ecommerce"})
	suggestions = engine.GetCommandAutocomplete(":app ", state)
	expected = []string{":app frontend"}
	if !reflect.DeepEqual(suggestions, expected) {
		t.Errorf("Expected %v, got %v", expected, suggestions)
	}
}

func TestGetCommandAutocomplete_NoArgumentCommands(t *testing.T) {
	engine := NewAutocompleteEngine()
	state := createTestState()

	suggestions := engine.GetCommandAutocomplete(":logs ", state)
	if suggestions != nil {
		t.Error("logs command should not provide argument suggestions")
	}

	suggestions = engine.GetCommandAutocomplete(":all ", state)
	if suggestions != nil {
		t.Error("all command should not provide argument suggestions")
	}
}

func TestGetCommandAutocomplete_InvalidInput(t *testing.T) {
	engine := NewAutocompleteEngine()
	state := createTestState()

	suggestions := engine.GetCommandAutocomplete("cluster", state)
	if suggestions != nil {
		t.Error("Should return nil for input not starting with ':'")
	}

	suggestions = engine.GetCommandAutocomplete("", state)
	if suggestions != nil {
		t.Error("Should return nil for empty input")
	}
}

func TestGetCommandAutocomplete_CaseInsensitive(t *testing.T) {
	engine := NewAutocompleteEngine()
	state := createTestState()

	suggestions1 := engine.GetCommandAutocomplete(":CL", state)
	suggestions2 := engine.GetCommandAutocomplete(":cl", state)

	if !reflect.DeepEqual(suggestions1, suggestions2) {
		t.Error("Command matching should be case insensitive")
	}

	suggestions1 = engine.GetCommandAutocomplete(":cluster P", state)
	suggestions2 = engine.GetCommandAutocomplete(":cluster p", state)

	if !reflect.DeepEqual(suggestions1, suggestions2) {
		t.Error("Argument matching should be case insensitive")
	}
}

func TestSortCommandAutocomplete(t *testing.T) {
	engine := NewAutocompleteEngine()
	state := createTestState()

	info := engine.GetCommandInfo("sort")
	if info == nil {
		t.Fatal("sort command should be registered")
	}
	if !info.TakesArg {
		t.Error("sort command should take an argument")
	}

	suggestions := engine.GetCommandAutocomplete(":sort ", state)
	expectedFields := []string{":sort health", ":sort name", ":sort sync"}
	if !reflect.DeepEqual(suggestions, expectedFields) {
		t.Errorf("Expected %v, got %v", expectedFields, suggestions)
	}

	suggestions = engine.GetCommandAutocomplete(":sort n", state)
	expected := []string{":sort name"}
	if !reflect.DeepEqual(suggestions, expected) {
		t.Errorf("Expected %v, got %v", expected, suggestions)
	}

	suggestions = engine.GetCommandAutocomplete(":sort name ", state)
	expectedDirs := []string{":sort name asc", ":sort name desc"}
	if !reflect.DeepEqual(suggestions, expectedDirs) {
		t.Errorf("Expected %v, got %v", expectedDirs, suggestions)
	}

	suggestions = engine.GetCommandAutocomplete(":sort name d", state)
	expected = []string{":sort name desc"}
	if !reflect.DeepEqual(suggestions, expected) {
		t.Errorf("Expected %v, got %v", expected, suggestions)
	}
}

func TestSortCommandRequiresDirection(t *testing.T) {
	engine := NewAutocompleteEngine()
	state := createTestState()

	suggestions := engine.GetCommandAutocomplete(":sort name", state)

	if len(suggestions) != 2 {
		t.Errorf("Expected 2 direction suggestions for ':sort name', which is not valid without a direction, got %d: %v", len(suggestions), suggestions)
	}

	expected := map[string]bool{":sort name asc": true, ":sort name desc": true}
	for _, s := range suggestions {
		if !expected[s] {
			t.Errorf("Unexpected suggestion: %s", s)
		}
	}
}

func TestEventsCommandAutocomplete(t *testing.T) {
	engine := NewAutocompleteEngine()
	state := createTestState()

	tests := []struct {
		input    string
		expected []string
	}{
		{":events ", []string{":events on", ":events off"}},
		{":events o", []string{":events on", ":events off"}},
		{":events on", []string{":events on always"}},
		{":events off", []string{":events off always"}},
		{":events on ", []string{":events on always"}},
		{":events on al", []string{":events on always"}},
		{":events on x", []string{}},
		{":events foo ", nil},
		{":events foo a", nil},
	}

	for _, test := range tests {
		suggestions := engine.GetCommandAutocomplete(test.input, state)
		if !reflect.DeepEqual(suggestions, test.expected) {
			t.Errorf("input %q: expected %v, got %v", test.input, test.expected, suggestions)
		}
	}
}

func TestEventsCommandHasNoSingularAlias(t *testing.T) {
	engine := NewAutocompleteEngine()

	if got := engine.ResolveAlias("event"); got != "event" {
		t.Errorf("'event' should not resolve to a command, resolved to %q", got)
	}
	if engine.GetCommandInfo("event") != nil {
		t.Error("'event' should not be a known command")
	}
}

func TestThemeCommandAutocomplete(t *testing.T) {
	engine := NewAutocompleteEngine()
	state := createTestState()

	info := engine.GetCommandInfo("theme")
	if info == nil {
		t.Fatal("theme command should be registered")
	}
	if !info.TakesArg {
		t.Error("theme command should take an argument")
	}
	if info.ArgType != "theme" {
		t.Errorf("Expected ArgType 'theme', got %s", info.ArgType)
	}

	suggestions := engine.GetArgumentSuggestions("theme", "", state)
	if len(suggestions) == 0 {
		t.Error("Should return theme suggestions")
	}

	expectedThemes := []string{":theme oxocarbon", ":theme dracula", ":theme nord", ":theme gruvbox", ":theme tokyo-night", ":theme monokai"}
	suggestionMap := make(map[string]bool)
	for _, suggestion := range suggestions {
		suggestionMap[suggestion] = true
	}

	for _, expected := range expectedThemes {
		if !suggestionMap[expected] {
			t.Errorf("Expected theme %q not found in suggestions: %v", expected, suggestions)
		}
	}

	prefixSuggestions := engine.GetArgumentSuggestions("theme", "d", state)
	found := false
	for _, suggestion := range prefixSuggestions {
		if suggestion == ":theme dracula" {
			found = true
			break
		}
	}
	if !found {
		t.Error("Should find ':theme dracula' when searching with prefix 'd'")
	}

	fullSuggestions := engine.GetCommandAutocomplete(":theme ", state)
	if len(fullSuggestions) == 0 {
		t.Error("Should return suggestions for ':theme ' command")
	}
}

func TestAppSetCommandAutocomplete(t *testing.T) {
	engine := NewAutocompleteEngine()

	appset1 := "nerdy-demo"
	appset2 := "production-apps"

	state := &model.AppState{
		Apps: []model.App{
			{Name: "app-from-appset-1", ApplicationSet: &appset1},
			{Name: "app-from-appset-2", ApplicationSet: &appset1},
			{Name: "prod-app-1", ApplicationSet: &appset2},
			{Name: "standalone-app", ApplicationSet: nil},
		},
		Selections: *model.NewSelectionState(),
	}

	info := engine.GetCommandInfo("appset")
	if info == nil {
		t.Fatal("appset command should be registered")
	}
	if !info.TakesArg {
		t.Error("appset command should take an argument")
	}
	if info.ArgType != "appset" {
		t.Errorf("Expected ArgType 'appset', got %s", info.ArgType)
	}

	suggestions := engine.GetArgumentSuggestions("appset", "", state)
	if len(suggestions) != 2 {
		t.Errorf("Expected 2 unique ApplicationSet suggestions, got %d: %v", len(suggestions), suggestions)
	}

	suggestionMap := make(map[string]bool)
	for _, s := range suggestions {
		suggestionMap[s] = true
	}
	if !suggestionMap[":appset nerdy-demo"] {
		t.Error("Should suggest ':appset nerdy-demo'")
	}
	if !suggestionMap[":appset production-apps"] {
		t.Error("Should suggest ':appset production-apps'")
	}

	prefixSuggestions := engine.GetArgumentSuggestions("appset", "n", state)
	if len(prefixSuggestions) != 1 {
		t.Errorf("Expected 1 suggestion for prefix 'n', got %d: %v", len(prefixSuggestions), prefixSuggestions)
	}
	if len(prefixSuggestions) > 0 && prefixSuggestions[0] != ":appset nerdy-demo" {
		t.Errorf("Expected ':appset nerdy-demo', got %s", prefixSuggestions[0])
	}

	if engine.ResolveAlias("appsets") != "appset" {
		t.Error("'appsets' should resolve to 'appset'")
	}
	if engine.ResolveAlias("applicationsets") != "appset" {
		t.Error("'applicationsets' should resolve to 'appset'")
	}
	if engine.ResolveAlias("as") != "appset" {
		t.Error("'as' should resolve to 'appset'")
	}
}

func TestAppSetCommandAutocomplete_NoAppSets(t *testing.T) {
	engine := NewAutocompleteEngine()

	state := &model.AppState{
		Apps: []model.App{
			{Name: "standalone-app-1"},
			{Name: "standalone-app-2"},
		},
		Selections: *model.NewSelectionState(),
	}

	suggestions := engine.GetArgumentSuggestions("appset", "", state)
	if len(suggestions) != 0 {
		t.Errorf("Expected 0 suggestions when no apps have ApplicationSet, got %d: %v", len(suggestions), suggestions)
	}
}

func TestDeltaHintCommandAutocomplete(t *testing.T) {
	engine := NewAutocompleteEngine()
	state := createTestState()

	tests := []struct {
		input    string
		expected []string
	}{
		{":delta-hint ", []string{":delta-hint on", ":delta-hint off"}},
		{":delta-hint of", []string{":delta-hint off"}},
	}
	for _, test := range tests {
		suggestions := engine.GetCommandAutocomplete(test.input, state)
		if !reflect.DeepEqual(suggestions, test.expected) {
			t.Errorf("input %q: expected %v, got %v", test.input, test.expected, suggestions)
		}
	}
}
