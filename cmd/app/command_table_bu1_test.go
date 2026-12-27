package main

import (
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/autocomplete"
)

type bu1Expected struct {
	args    string
	runsCmd bool
	handler func(m *Model) (tea.Model, tea.Cmd)
}

func bu1Call(name, arg string) commandCall {
	return commandCall{raw: name + " " + arg + " extra", name: name, arg: arg, allArgs: arg + " extra"}
}

var bu1SessionCommands = map[string]bu1Expected{
	"events":     {"off always", true, func(m *Model) (tea.Model, tea.Cmd) { return m.handleEventsCommand("off always") }},
	"delta-hint": {"off", true, func(m *Model) (tea.Model, tea.Cmd) { return m.handleDeltaHintCommand("off") }},
	"logs":       {"", false, func(m *Model) (tea.Model, tea.Cmd) { return m.runLogsCommand() }},
	"help":       {"", false, func(m *Model) (tea.Model, tea.Cmd) { return m.handleShowHelp() }},
	"theme":      {"nord extra", true, func(m *Model) (tea.Model, tea.Cmd) { return m.handleThemeCommand("nord") }},
	"sort":       {"health desc", true, func(m *Model) (tea.Model, tea.Cmd) { return m.handleSortCommand("health desc") }},
	"quit":       {"", true, func(m *Model) (tea.Model, tea.Cmd) { return m.runQuitCommand() }},
	"upgrade":    {"", true, func(m *Model) (tea.Model, tea.Cmd) { return m.runUpgradeCommand() }},
	"changelog":  {"", false, func(m *Model) (tea.Model, tea.Cmd) { return m.runChangelogCommand() }},
}

var bu1AppActionCommands = map[string]bu1Expected{
	"sync":       {"api extra", false, func(m *Model) (tea.Model, tea.Cmd) { return m.runSyncCommand("api") }},
	"syncpolicy": {"api extra", false, func(m *Model) (tea.Model, tea.Cmd) { return m.handleSyncPolicyCommand("api") }},
	"terminate":  {"api extra", false, func(m *Model) (tea.Model, tea.Cmd) { return m.runTerminateCommand("api") }},
	"refresh":    {"api extra", true, func(m *Model) (tea.Model, tea.Cmd) { return m.handleRefreshCommand("api", false) }},
	"refresh!":   {"api extra", true, func(m *Model) (tea.Model, tea.Cmd) { return m.handleRefreshCommand("api", true) }},
	"delete":     {"api extra", true, func(m *Model) (tea.Model, tea.Cmd) { return m.runDeleteCommand(bu1Call("delete", "api")) }},
	"rollback":   {"api extra", true, func(m *Model) (tea.Model, tea.Cmd) { return m.runRollbackCommand(bu1Call("rollback", "api")) }},
	"resources":  {"api extra", false, func(m *Model) (tea.Model, tea.Cmd) { return m.runResourcesCommand(bu1Call("resources", "api")) }},
	"diff":       {"api extra", false, func(m *Model) (tea.Model, tea.Cmd) { return m.runDiffCommand(bu1Call("diff", "api")) }},
}

var bu1NavigationCommands = map[string]bu1Expected{
	"all":       {"", true, func(m *Model) (tea.Model, tea.Cmd) { return m.runAllCommand() }},
	"up":        {"", false, func(m *Model) (tea.Model, tea.Cmd) { return m.handleEscape() }},
	"cluster":   {"prod extra", true, func(m *Model) (tea.Model, tea.Cmd) { return m.runClusterCommand("prod") }},
	"namespace": {"web extra", true, func(m *Model) (tea.Model, tea.Cmd) { return m.runNamespaceCommand("web") }},
	"project":   {"batch extra", true, func(m *Model) (tea.Model, tea.Cmd) { return m.runProjectCommand("batch") }},
	"app":       {"api extra", true, func(m *Model) (tea.Model, tea.Cmd) { return m.runAppCommand("api") }},
	"appset":    {"fleet extra", true, func(m *Model) (tea.Model, tea.Cmd) { return m.runAppSetCommand("fleet") }},
	"context":   {"prod extra", false, func(m *Model) (tea.Model, tea.Cmd) { return m.runContextCommand(bu1Call("context", "prod")) }},
}

func bu1ExpectedFor(command string) (bu1Expected, bool) {
	for _, family := range []map[string]bu1Expected{bu1SessionCommands, bu1AppActionCommands, bu1NavigationCommands} {
		if want, ok := family[command]; ok {
			return want, true
		}
	}
	return bu1Expected{}, false
}

type bu1Outcome struct {
	state    string
	cmd      string
	requests string
}

func bu1Run(t *testing.T, want bu1Expected, run func(m *Model) (tea.Model, tea.Cmd)) bu1Outcome {
	t.Helper()
	c3IsolateConfig(t)
	server, log := c3API(t)
	m := tandemModel()
	m.state.Server = server
	m.state.Apps[0].ApplicationSet = charStr("fleet")
	before := charDump(m)
	next, cmd := run(m)
	return bu1Outcome{
		state:    charDiff(before, charDump(next.(*Model))),
		cmd:      bu1CmdSource(cmd) + "\n" + charCmd(t, cmd, want.runsCmd),
		requests: c3SortedLines(log.String()),
	}
}

func bu1CmdSource(cmd tea.Cmd) string {
	if cmd == nil {
		return "no cmd"
	}
	fn := runtime.FuncForPC(reflect.ValueOf(cmd).Pointer())
	file, line := fn.FileLine(fn.Entry())
	return file + ":" + strconv.Itoa(line)
}

func bu1CheckNameRunsHandler(t *testing.T, typed string, want bu1Expected) {
	t.Helper()
	viaCommandBar := bu1Run(t, want, func(m *Model) (tea.Model, tea.Cmd) {
		return tandemTypeCommand(t, m, strings.TrimSpace(typed+" "+want.args))
	})
	viaHandler := bu1Run(t, want, func(m *Model) (tea.Model, tea.Cmd) {
		m.handleEnhancedEnterCommandMode()
		m.closeCommandBarForRun()
		return want.handler(m)
	})
	if viaCommandBar != viaHandler {
		t.Errorf("from the command bar:\n%+v\nfrom the handler:\n%+v", viaCommandBar, viaHandler)
	}
}

func TestChar_BU1_EveryCommandAndAliasRunsItsHandler(t *testing.T) {
	tandemNoExternalTools(t)
	tandemKeepTheme(t)
	tandemTempHome(t)
	names := 0
	for _, command := range autocomplete.NewAutocompleteEngine().GetAllCommands() {
		want, ok := bu1ExpectedFor(command.Command)
		if !ok {
			t.Errorf(":%s has no expected handler in this test", command.Command)
			continue
		}
		for _, name := range command.Aliases {
			names++
			t.Run(name, func(t *testing.T) { bu1CheckNameRunsHandler(t, name, want) })
		}
	}
	if names < 69 {
		t.Errorf("checked %d names, want at least 69", names)
	}
}
