package autocomplete

import (
	"slices"
	"sort"
	"strings"

	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/theme"
)

type CommandAlias struct {
	Command     string
	Aliases     []string
	Description string
	TakesArg    bool
	ArgType     string
}

type AliasMap map[string]string

type AutocompleteEngine struct {
	commands []CommandAlias
	aliasMap AliasMap
}

func NewAutocompleteEngine() *AutocompleteEngine {
	commands := slices.Concat(
		autocompleteViewCommands(),
		autocompleteAppActionCommands(),
		autocompleteToggleCommands(),
		autocompleteNavigationCommands(),
		autocompleteGeneralCommands(),
		autocompleteServerCommands(),
	)

	return &AutocompleteEngine{
		commands: commands,
		aliasMap: autocompleteAliasMap(commands),
	}
}

func autocompleteViewCommands() []CommandAlias {
	return []CommandAlias{
		{Command: "cluster", Aliases: []string{"cluster", "clusters", "cls"},
			Description: "Navigate to clusters view", TakesArg: true, ArgType: "cluster"},
		{Command: "namespace", Aliases: []string{"namespace", "namespaces", "ns"},
			Description: "Navigate to namespaces view", TakesArg: true, ArgType: "namespace"},
		{Command: "project", Aliases: []string{"project", "projects", "proj"},
			Description: "Navigate to projects view", TakesArg: true, ArgType: "project"},
		{Command: "app", Aliases: []string{"app", "apps", "application", "applications"},
			Description: "Navigate to applications view", TakesArg: true, ArgType: "app"},
		{Command: "appset", Aliases: []string{"appset", "appsets", "applicationset", "applicationsets", "as"},
			Description: "Navigate to ApplicationSets view", TakesArg: true, ArgType: "appset"},
	}
}

func autocompleteAppActionCommands() []CommandAlias {
	return []CommandAlias{
		{Command: "sync", Aliases: []string{"sync", "s"},
			Description: "Sync selected applications", TakesArg: true, ArgType: "app"},
		{Command: "syncpolicy", Aliases: []string{"syncpolicy"},
			Description: "Edit auto-sync, prune, and self heal", TakesArg: true, ArgType: "app"},
		{Command: "diff", Aliases: []string{"diff", "d"},
			Description: "Show diff for application", TakesArg: true, ArgType: "app"},
		{Command: "rollback", Aliases: []string{"rollback", "rb", "revert"},
			Description: "Rollback application to previous revision", TakesArg: true, ArgType: "app"},
		{Command: "delete", Aliases: []string{"delete", "del", "rm"},
			Description: "Delete application", TakesArg: true, ArgType: "app"},
		{Command: "resources", Aliases: []string{"resources", "res", "r"},
			Description: "Show resources for application", TakesArg: true, ArgType: "app"},
	}
}

func autocompleteToggleCommands() []CommandAlias {
	return []CommandAlias{
		{Command: "events", Aliases: []string{"events"},
			Description: "Auto-open the events pane: on|off, add 'always' to persist", TakesArg: true, ArgType: "events"},
		{Command: "delta-hint", Aliases: []string{"delta-hint"},
			Description: "Tip to install delta for coloured diffs: on|off (saved to config)", TakesArg: true, ArgType: "on-off"},
	}
}

func autocompleteNavigationCommands() []CommandAlias {
	return []CommandAlias{
		{Command: "logs", Aliases: []string{"logs", "log", "l"},
			Description: "Show application logs", TakesArg: false, ArgType: ""},
		{Command: "all", Aliases: []string{"all", "clear", "reset"},
			Description: "Clear all filters and selections", TakesArg: false, ArgType: ""},
		{Command: "up", Aliases: []string{"up", "back", ".."},
			Description: "Go up one level in navigation", TakesArg: false, ArgType: ""},
	}
}

func autocompleteGeneralCommands() []CommandAlias {
	return []CommandAlias{
		{Command: "theme", Aliases: []string{"theme", "themes"},
			Description: "Switch UI theme (built-in presets or 'custom')", TakesArg: true, ArgType: "theme"},
		{Command: "quit", Aliases: []string{"quit", "q", "q!", "wq", "wq!", "exit"},
			Description: "Exit the application", TakesArg: false, ArgType: ""},
		{Command: "help", Aliases: []string{"help", "h", "?"},
			Description: "Show help modal", TakesArg: false, ArgType: ""},
		{Command: "upgrade", Aliases: []string{"upgrade", "update"},
			Description: "Upgrade to the latest version", TakesArg: false, ArgType: ""},
		{Command: "sort", Aliases: []string{"sort"},
			Description: "Sort apps by field and direction (e.g., :sort name asc)", TakesArg: true, ArgType: "sort"},
		{Command: "changelog", Aliases: []string{"changelog", "whatsnew", "news"},
			Description: "View release changelog", TakesArg: false, ArgType: ""},
	}
}

func autocompleteServerCommands() []CommandAlias {
	return []CommandAlias{
		{Command: "context", Aliases: []string{"context", "contexts", "argocd", "ctx"},
			Description: "Switch or browse ArgoCD server contexts", TakesArg: true, ArgType: "argocd-context"},
		{Command: "terminate", Aliases: []string{"terminate", "term"},
			Description: "Terminate the running sync of the named, current or checked apps", TakesArg: true, ArgType: "app"},
		{Command: "refresh", Aliases: []string{"refresh", "ref"},
			Description: "Refresh application (compare with git)", TakesArg: true, ArgType: "app"},
		{Command: "refresh!", Aliases: []string{"refresh!"},
			Description: "Hard refresh application (invalidate cache)", TakesArg: true, ArgType: "app"},
	}
}

func autocompleteAliasMap(commands []CommandAlias) AliasMap {
	aliasMap := make(AliasMap)
	for _, cmd := range commands {
		for _, alias := range cmd.Aliases {
			aliasMap[alias] = cmd.Command
		}
	}
	return aliasMap
}

func (e *AutocompleteEngine) ResolveAlias(input string) string {
	if canonical, exists := e.aliasMap[strings.ToLower(input)]; exists {
		return canonical
	}
	return input
}

func (e *AutocompleteEngine) GetCommandInfo(input string) *CommandAlias {
	canonical := e.ResolveAlias(input)
	for _, cmd := range e.commands {
		if cmd.Command == canonical {
			return &cmd
		}
	}
	return nil
}

func (e *AutocompleteEngine) GetCommandAutocomplete(input string, state *model.AppState) []string {
	hasTrailingSpace := strings.HasSuffix(input, " ")

	input = strings.TrimSpace(input)
	if !strings.HasPrefix(input, ":") {
		return nil
	}

	parts := strings.Fields(input[1:])

	switch {
	case len(parts) == 0:
		return e.getAllCommandSuggestions("")
	case len(parts) == 1 && hasTrailingSpace:
		return e.getArgumentSuggestions(parts[0], "", state)
	case len(parts) == 1:
		return e.getAllCommandSuggestions(parts[0])
	case len(parts) == 2 && hasTrailingSpace:
		return e.getSecondArgumentSuggestions(parts[0], parts[1], "", true, state)
	case len(parts) == 2:
		return e.getTypedFirstArgumentSuggestions(parts[0], parts[1], state)
	case len(parts) == 3:
		return e.getSecondArgumentSuggestions(parts[0], parts[1], parts[2], hasTrailingSpace, state)
	}

	return nil
}

func (e *AutocompleteEngine) getTypedFirstArgumentSuggestions(command, firstArg string, state *model.AppState) []string {
	if e.isCompleteFirstArgument(command, firstArg) {
		return e.getSecondArgumentSuggestions(command, firstArg, "", false, state)
	}
	return e.getArgumentSuggestions(command, firstArg, state)
}

func (e *AutocompleteEngine) isCompleteFirstArgument(command, firstArg string) bool {
	for _, s := range e.firstArgumentOptionsWithSecondArg(command) {
		if strings.EqualFold(s, firstArg) {
			return true
		}
	}
	return false
}

func (e *AutocompleteEngine) firstArgumentOptionsWithSecondArg(command string) []string {
	cmdInfo := e.GetCommandInfo(command)
	if cmdInfo == nil {
		return nil
	}
	switch cmdInfo.Command {
	case "sort":
		return e.getSortSuggestions("")
	case "events":
		return e.getOnOffSuggestions("")
	}
	return nil
}

func (e *AutocompleteEngine) getAllCommandSuggestions(prefix string) []string {
	suggestions := e.uniqueAliasSuggestionsWithPrefix(strings.ToLower(prefix))
	sort.Strings(suggestions)
	return suggestions
}

func (e *AutocompleteEngine) uniqueAliasSuggestionsWithPrefix(prefix string) []string {
	var suggestions []string
	seen := make(map[string]bool)
	for _, alias := range e.allCommandAliases() {
		if strings.HasPrefix(strings.ToLower(alias), prefix) && !seen[alias] {
			suggestions = append(suggestions, ":"+alias)
			seen[alias] = true
		}
	}
	return suggestions
}

func (e *AutocompleteEngine) allCommandAliases() []string {
	var aliases []string
	for _, cmd := range e.commands {
		aliases = append(aliases, cmd.Aliases...)
	}
	return aliases
}

func (e *AutocompleteEngine) GetArgumentSuggestions(command, argPrefix string, state *model.AppState) []string {
	return e.getArgumentSuggestions(command, argPrefix, state)
}

func (e *AutocompleteEngine) getArgumentSuggestions(command, argPrefix string, state *model.AppState) []string {
	cmdInfo := e.GetCommandInfo(command)
	if cmdInfo == nil || !cmdInfo.TakesArg {
		return nil
	}

	suggestions := e.argumentValuesForArgType(cmdInfo.ArgType, strings.ToLower(argPrefix), state)
	return prefixAutocompleteSuggestions(":"+command+" ", suggestions)
}

func (e *AutocompleteEngine) argumentValuesForArgType(argType, argPrefix string, state *model.AppState) []string {
	switch argType {
	case "cluster":
		return e.getClusterSuggestions(argPrefix, state)
	case "namespace":
		return e.getNamespaceSuggestions(argPrefix, state)
	case "project":
		return e.getProjectSuggestions(argPrefix, state)
	case "app":
		return e.getAppSuggestions(argPrefix, state)
	case "appset":
		return e.getAppSetSuggestions(argPrefix, state)
	case "theme":
		return e.getThemeSuggestions(argPrefix)
	case "sort":
		return e.getSortSuggestions(argPrefix)
	case "events", "on-off":
		return e.getOnOffSuggestions(argPrefix)
	case "argocd-context":
		return e.getArgocdContextSuggestions(argPrefix, state)
	}
	return nil
}

func prefixAutocompleteSuggestions(head string, suggestions []string) []string {
	prefixedSuggestions := make([]string, len(suggestions))
	for i, suggestion := range suggestions {
		prefixedSuggestions[i] = head + suggestion
	}
	return prefixedSuggestions
}

func (e *AutocompleteEngine) getClusterSuggestions(prefix string, state *model.AppState) []string {
	var suggestions []string
	seen := make(map[string]bool)

	for _, app := range state.Apps {
		if app.ClusterLabel == nil {
			continue
		}
		cluster := strings.ToLower(*app.ClusterLabel)
		if strings.HasPrefix(cluster, prefix) && !seen[cluster] {
			suggestions = append(suggestions, *app.ClusterLabel)
			seen[cluster] = true
		}
	}

	sort.Strings(suggestions)
	return suggestions
}

func (e *AutocompleteEngine) getNamespaceSuggestions(prefix string, state *model.AppState) []string {
	var suggestions []string
	seen := make(map[string]bool)

	for _, app := range state.Apps {
		if app.ClusterLabel == nil || app.Namespace == nil {
			continue
		}
		if !autocompleteScopeAllows(state.Selections.ScopeClusters, app.ClusterLabel) {
			continue
		}

		namespace := strings.ToLower(*app.Namespace)
		if strings.HasPrefix(namespace, prefix) && !seen[namespace] {
			suggestions = append(suggestions, *app.Namespace)
			seen[namespace] = true
		}
	}

	sort.Strings(suggestions)
	return suggestions
}

func autocompleteScopeAllows(scope map[string]bool, value *string) bool {
	if len(scope) == 0 {
		return true
	}
	return value != nil && model.HasInStringSet(scope, *value)
}

func (e *AutocompleteEngine) getProjectSuggestions(prefix string, state *model.AppState) []string {
	var suggestions []string
	seen := make(map[string]bool)

	for _, app := range state.Apps {
		if app.ClusterLabel == nil || app.Namespace == nil || app.Project == nil {
			continue
		}
		if !autocompleteScopeAllows(state.Selections.ScopeClusters, app.ClusterLabel) ||
			!autocompleteScopeAllows(state.Selections.ScopeNamespaces, app.Namespace) {
			continue
		}

		project := strings.ToLower(*app.Project)
		if strings.HasPrefix(project, prefix) && !seen[project] {
			suggestions = append(suggestions, *app.Project)
			seen[project] = true
		}
	}

	sort.Strings(suggestions)
	return suggestions
}

func (e *AutocompleteEngine) getAppSetSuggestions(prefix string, state *model.AppState) []string {
	var suggestions []string
	seen := make(map[string]bool)

	for _, app := range state.Apps {
		if app.ApplicationSet == nil {
			continue
		}

		appset := strings.ToLower(*app.ApplicationSet)
		if strings.HasPrefix(appset, prefix) && !seen[appset] {
			suggestions = append(suggestions, *app.ApplicationSet)
			seen[appset] = true
		}
	}

	sort.Strings(suggestions)
	return suggestions
}

func (e *AutocompleteEngine) getAppSuggestions(prefix string, state *model.AppState) []string {
	var suggestions []string

	for _, app := range state.Apps {
		if !appInAutocompleteScope(app, &state.Selections) {
			continue
		}
		if strings.HasPrefix(strings.ToLower(app.Name), prefix) {
			suggestions = append(suggestions, app.Name)
		}
	}

	sort.Strings(suggestions)
	return suggestions
}

func appInAutocompleteScope(app model.App, selections *model.SelectionState) bool {
	return autocompleteScopeAllows(selections.ScopeClusters, app.ClusterLabel) &&
		autocompleteScopeAllows(selections.ScopeNamespaces, app.Namespace) &&
		autocompleteScopeAllows(selections.ScopeProjects, app.Project)
}

func (e *AutocompleteEngine) getThemeSuggestions(prefix string) []string {
	var suggestions []string

	themeNames := theme.GetAvailableThemes()

	for _, themeName := range themeNames {
		if strings.HasPrefix(strings.ToLower(themeName), strings.ToLower(prefix)) {
			suggestions = append(suggestions, themeName)
		}
	}

	sort.Strings(suggestions)
	return suggestions
}

func (e *AutocompleteEngine) getArgocdContextSuggestions(prefix string, state *model.AppState) []string {
	var suggestions []string
	prefix = strings.ToLower(prefix)

	for _, name := range state.ContextNames {
		if strings.HasPrefix(strings.ToLower(name), prefix) {
			suggestions = append(suggestions, name)
		}
	}

	sort.Strings(suggestions)
	return suggestions
}

func (e *AutocompleteEngine) getSortSuggestions(prefix string) []string {
	options := []string{
		"name", "sync", "health",
	}

	var suggestions []string
	prefix = strings.ToLower(prefix)

	for _, opt := range options {
		if strings.HasPrefix(strings.ToLower(opt), prefix) {
			suggestions = append(suggestions, opt)
		}
	}

	sort.Strings(suggestions)
	return suggestions
}

func (e *AutocompleteEngine) getOnOffSuggestions(prefix string) []string {
	var suggestions []string
	prefix = strings.ToLower(prefix)

	for _, opt := range []string{"on", "off"} {
		if strings.HasPrefix(opt, prefix) {
			suggestions = append(suggestions, opt)
		}
	}

	return suggestions
}

func (e *AutocompleteEngine) getSecondArgumentSuggestions(command, firstArg, prefix string, hasTrailingSpace bool, state *model.AppState) []string {
	cmdInfo := e.GetCommandInfo(command)
	if cmdInfo == nil {
		return nil
	}

	options := secondArgumentOptions(cmdInfo.Command, firstArg)
	if options == nil {
		return nil
	}

	suggestions := optionsWithAutocompletePrefix(options, strings.ToLower(prefix))
	return prefixAutocompleteSuggestions(":"+command+" "+firstArg+" ", suggestions)
}

func secondArgumentOptions(command, firstArg string) []string {
	switch command {
	case "sort":
		return []string{"asc", "desc"}
	case "events":
		if !strings.EqualFold(firstArg, "on") && !strings.EqualFold(firstArg, "off") {
			return nil
		}
		return []string{"always"}
	}
	return nil
}

func optionsWithAutocompletePrefix(options []string, prefix string) []string {
	var suggestions []string
	for _, opt := range options {
		if strings.HasPrefix(opt, prefix) {
			suggestions = append(suggestions, opt)
		}
	}
	return suggestions
}

func (e *AutocompleteEngine) GetAllCommands() []CommandAlias {
	return e.commands
}
