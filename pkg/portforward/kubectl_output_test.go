//go:build linux

package portforward

import (
	"context"
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestKubectlIsNotBlockedByTheLinesItWritesForEachConnection(t *testing.T) {
	fake := p11NewFake(t, []string{"ok pod-a"}, []string{"chatty 31001"})
	m := p11Manager(t, Options{})
	p11Check(t, p11Start(t, context.Background(), m), "31001 <nil>")
	fake.waitWroteAll(t)
}

func TestKubectlIsNotBlockedByAVeryLongErrorLine(t *testing.T) {
	fake := p11NewFake(t, []string{"ok pod-a"}, []string{"longstderr 31001"})
	m := p11Manager(t, Options{})
	p11Check(t, p11Start(t, context.Background(), m), "31001 <nil>")
	fake.waitWroteAll(t)
}

func TestStopWhileKubectlWritesLeavesNoGoroutine(t *testing.T) {
	p11NewFake(t, []string{"ok pod-a"}, []string{"chatty 31001"})
	m := p11Manager(t, Options{})
	p11Check(t, p11Start(t, context.Background(), m), "31001 <nil>")
	if goroutinesStartedByAManager() == 0 {
		t.Fatal("a running port-forward has no goroutine, so this test cannot see one that stays")
	}
	p11StopWithin(t, m)
	p11WaitFor(t, "the goroutines of the port-forward to end", func() bool { return goroutinesStartedByAManager() == 0 })
}

func goroutinesStartedByAManager() int {
	stacks := make([]byte, 1<<20)
	stacks = stacks[:runtime.Stack(stacks, true)]
	return strings.Count(string(stacks), "created by github.com/darksworm/argonaut/pkg/portforward.(*Manager).")
}

func (f *p11Fake) waitWroteAll(t *testing.T) {
	t.Helper()
	p11WaitFor(t, "kubectl to write all its output", func() bool {
		_, err := os.Stat(f.path("wrote-all"))
		return err == nil
	})
}
