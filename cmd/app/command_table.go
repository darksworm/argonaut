package main

import tea "charm.land/bubbletea/v2"

type commandHandler func(m *Model, call commandCall) (tea.Model, tea.Cmd)

var commandHandlers = map[string]commandHandler{
	"events":     withAllArgs((*Model).handleEventsCommand),
	"delta-hint": withAllArgs((*Model).handleDeltaHintCommand),
	"logs":       withoutArgs((*Model).runLogsCommand),
	"help":       withoutArgs((*Model).handleShowHelp),
	"theme":      withFirstArg((*Model).handleThemeCommand),
	"sort":       withAllArgs((*Model).handleSortCommand),
	"quit":       withoutArgs((*Model).runQuitCommand),
	"upgrade":    withoutArgs((*Model).runUpgradeCommand),
	"changelog":  withoutArgs((*Model).runChangelogCommand),

	"sync":       withFirstArg((*Model).runSyncCommand),
	"syncpolicy": withFirstArg((*Model).handleSyncPolicyCommand),
	"terminate":  withoutArgs((*Model).handleTerminateOperation),
	"refresh":    withFirstArg((*Model).runSoftRefreshCommand),
	"refresh!":   withFirstArg((*Model).runHardRefreshCommand),
	"delete":     (*Model).runDeleteCommand,
	"rollback":   (*Model).runRollbackCommand,
	"resources":  (*Model).runResourcesCommand,
	"diff":       (*Model).runDiffCommand,

	"all":       withoutArgs((*Model).runAllCommand),
	"up":        withoutArgs((*Model).handleEscape),
	"cluster":   withFirstArg((*Model).runClusterCommand),
	"namespace": withFirstArg((*Model).runNamespaceCommand),
	"project":   withFirstArg((*Model).runProjectCommand),
	"app":       withFirstArg((*Model).runAppCommand),
	"appset":    withFirstArg((*Model).runAppSetCommand),
	"context":   (*Model).runContextCommand,
}

func withoutArgs(run func(*Model) (tea.Model, tea.Cmd)) commandHandler {
	return func(m *Model, _ commandCall) (tea.Model, tea.Cmd) { return run(m) }
}

func withFirstArg[M tea.Model](run func(*Model, string) (M, tea.Cmd)) commandHandler {
	return func(m *Model, call commandCall) (tea.Model, tea.Cmd) { return run(m, call.arg) }
}

func withAllArgs[M tea.Model](run func(*Model, string) (M, tea.Cmd)) commandHandler {
	return func(m *Model, call commandCall) (tea.Model, tea.Cmd) { return run(m, call.allArgs) }
}

func (m *Model) runSoftRefreshCommand(arg string) (tea.Model, tea.Cmd) {
	return m.handleRefreshCommand(arg, false)
}

func (m *Model) runHardRefreshCommand(arg string) (tea.Model, tea.Cmd) {
	return m.handleRefreshCommand(arg, true)
}
