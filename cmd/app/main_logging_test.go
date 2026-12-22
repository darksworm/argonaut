package main

import (
	"log"
	"strings"
	"testing"

	cblog "github.com/charmbracelet/log"
)

func s7KeepLogging(t *testing.T) {
	t.Helper()
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("ARGONAUT_LOG_FILE", "")
	t.Setenv("ARGONAUT_LOG_LEVEL", "")
	appLogger, writer, flags := cblog.Default(), log.Writer(), log.Flags()
	t.Cleanup(func() {
		cblog.SetDefault(appLogger)
		log.SetOutput(writer)
		log.SetFlags(flags)
	})
}

func TestS7_LogsViewShowsWhatBothLoggersWrote(t *testing.T) {
	s7KeepLogging(t)
	setupLogging()
	cblog.Info("written-by-the-app-logger")
	log.Print("written-by-the-standard-logger")
	shown := stripANSI(s0Model().readLogContent())
	for _, line := range []string{"written-by-the-app-logger", "written-by-the-standard-logger"} {
		if !strings.Contains(shown, line) {
			t.Errorf("the logs view does not show %q:\n%s", line, shown)
		}
	}
}
