package main

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/services"
)

const s2PrintDelaysEnv = "S2_PRINT_WATCH_DELAYS"

func s2WatchDelays() string {
	return "delays: scope " + watchScopeDebounce.String() + ", batch " + watchBatchDrain.String() +
		", reconnect " + watchReconnectDelay.String()
}

func s2WatchDelaysOfNewProcess(t *testing.T, env []string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestS2_WatchDelaysComeFromTheEnvironmentOrTheirDefaults$", "-test.v")
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "ARGONAUT_WATCH_") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, s2PrintDelaysEnv+"=1")
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	_, delays, found := strings.Cut(string(out), "delays: ")
	if !found {
		t.Fatalf("no delays printed:\n%s", out)
	}
	line, _, _ := strings.Cut(delays, "\n")
	return line
}

func TestS2_WatchDelaysComeFromTheEnvironmentOrTheirDefaults(t *testing.T) {
	if os.Getenv(s2PrintDelaysEnv) != "" {
		t.Log(s2WatchDelays())
		return
	}
	defaults := "scope 500ms, batch 500ms, reconnect 1s"
	for name, c := range map[string]struct {
		scope, batch, reconnect string
		want                    string
	}{
		"unset":      {want: defaults},
		"set":        {"1ms", "2ms", "3ms", "scope 1ms, batch 2ms, reconnect 3ms"},
		"zero":       {"0s", "0s", "0s", "scope 0s, batch 0s, reconnect 0s"},
		"negative":   {"-1s", "-1s", "-1s", defaults},
		"unreadable": {"soon", "soon", "soon", defaults},
	} {
		t.Run(name, func(t *testing.T) {
			got := s2WatchDelaysOfNewProcess(t, []string{
				"ARGONAUT_WATCH_SCOPE_DEBOUNCE=" + c.scope,
				"ARGONAUT_WATCH_BATCH_DRAIN=" + c.batch,
				"ARGONAUT_WATCH_RECONNECT_DELAY=" + c.reconnect,
			})
			if got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func s2WatchedModel() *Model {
	m := &Model{state: model.NewAppState()}
	m.state.Server = &model.Server{BaseURL: "https://argocd.invalid", Token: "x"}
	return m
}

func TestS2_RapidScopeChangesRestartTheWatchOnceAfterTheDebounce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := s2WatchedModel()
		start := time.Now()
		m.state.Selections.ScopeProjects = map[string]bool{"shop": true}
		first := m.maybeRestartWatchForScope()
		m.state.Selections.ScopeProjects = map[string]bool{"batch": true}
		second := m.maybeRestartWatchForScope()
		if first == nil || second == nil {
			t.Fatal("a scope change schedules no tick")
		}

		firstTick, secondTick := first(), second()
		if waited := time.Since(start); waited != watchScopeDebounce {
			t.Errorf("the ticks came after %s, want %s", waited, watchScopeDebounce)
		}
		if _, restart := m.Update(firstTick); restart != nil {
			t.Error("the tick of the superseded scope restarted the watch")
		}
		if _, restart := m.Update(secondTick); restart == nil {
			t.Error("the tick of the last scope did not restart the watch")
		}
	})
}

func TestS2_EndedWatchReconnectsOnlyAfterTheReconnectDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := s2WatchedModel()
		start := time.Now()
		_, reconnect := m.Update(watchEndedMsg{})
		if _, ok := reconnect().(watchReconnectMsg); !ok {
			t.Fatal("the end of the watch schedules no reconnect")
		}
		if waited := time.Since(start); waited != watchReconnectDelay {
			t.Errorf("reconnects after %s, want %s", waited, watchReconnectDelay)
		}
	})
}

func TestS2_ScopedRestartKeepsTheOldWatchUntilTheNewOneStarted(t *testing.T) {
	m := s2WatchedModel()
	oldStopped := false
	m.appWatchCleanup = func() { oldStopped = true }
	m.state.Selections.ScopeProjects = map[string]bool{"shop": true}

	if m.restartWatchWithScope() == nil {
		t.Fatal("the restart gives no command")
	}
	if oldStopped {
		t.Fatal("the old watch stopped before the new one started")
	}

	m.Update(watchStartedMsg{eventChan: make(chan services.ArgoApiEvent), startSequenceNum: m.watchStartSequence})
	if !oldStopped {
		t.Error("the old watch goes on after the new one started")
	}
	m.cleanupAppWatcher()
	<-m.watchDone
}

func TestS2_ClosedWatchFlushesTheBatchWithoutWaitingForTheDrainTimer(t *testing.T) {
	old := watchBatchDrain
	watchBatchDrain = 3 * time.Second
	t.Cleanup(func() { watchBatchDrain = old })
	m := &Model{watchChan: make(chan services.ArgoApiEvent, 1)}
	m.watchChan <- services.ArgoApiEvent{Type: "app-updated", App: &model.App{Name: "web"}}
	close(m.watchChan)

	start := time.Now()
	batch, ok := m.consumeWatchEvents()().(model.AppsBatchUpdateMsg)
	if !ok || len(batch.Updates) != 1 {
		t.Fatalf("got %+v, want a batch with 1 update", batch)
	}
	if waited := time.Since(start); waited >= watchBatchDrain {
		t.Errorf("the batch came after %s", waited)
	}
}

func s2SendTwentyUpdates(ch chan<- services.ArgoApiEvent, pause time.Duration) {
	defer close(ch)
	for range 20 {
		ch <- services.ArgoApiEvent{Type: "app-updated", App: &model.App{Name: "web"}}
		time.Sleep(pause)
	}
}

func TestS2_BusyWatchFlushesTheBatchOnceTheDrainTimeIsOver(t *testing.T) {
	old := watchBatchDrain
	watchBatchDrain = 500 * time.Millisecond
	t.Cleanup(func() { watchBatchDrain = old })
	synctest.Test(t, func(t *testing.T) {
		ch := make(chan services.ArgoApiEvent)
		start := time.Now()
		go s2SendTwentyUpdates(ch, watchBatchDrain*3/10)

		batch, ok := (&Model{watchChan: ch}).consumeWatchEvents()().(model.AppsBatchUpdateMsg)

		if waited := time.Since(start); !ok || waited != watchBatchDrain {
			t.Errorf("a busy stream flushed after %s, want %s", waited, watchBatchDrain)
		}
		if len(batch.Updates) != 4 {
			t.Errorf("the batch holds %d updates, want the 4 of the first %s", len(batch.Updates), watchBatchDrain)
		}
		for range ch {
		}
	})
}

func TestS2_PlainWatchErrorShowsThePrefixBeforeItsText(t *testing.T) {
	msg := appWatchErrorMsg(errors.New("connection refused"), "Failed to start watch: ", 4)

	want := model.ApiErrorMsg{Message: "Failed to start watch: connection refused", SwitchEpoch: 4}
	if msg != any(want) {
		t.Errorf("got %+v, want %+v", msg, want)
	}
}

func TestS2_TreeWatchSkipsAnEventWithoutATree(t *testing.T) {
	m := NewModel(nil)

	m.deliverTreeEvent(&treeEventForward{appName: "web"}, nil)

	if n := len(m.treeStream); n != 0 {
		t.Errorf("%d tree events delivered, want 0", n)
	}
}
