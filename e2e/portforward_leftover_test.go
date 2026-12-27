//go:build e2e && unix

package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPortForward_CleanupLeavesNoProcess(t *testing.T) {
	t.Parallel()
	tf := startAppWithEndlessKubectl(t)

	tf.Cleanup()

	requireNoProcessNaming(t, tf.Workspace())
}

func TestPortForward_KilledTestBinaryLeavesNoProcess(t *testing.T) {
	t.Parallel()
	portForwardUntilKilled := []string{os.Args[0], "-test.run=^TestPortForward_RunsUntilItsParentIsGone$"}
	for name, command := range map[string][]string{
		"started directly": portForwardUntilKilled,
		"started by nohup": append([]string{"nohup"}, portForwardUntilKilled...),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			requireKillLeavesNoProcess(t, exec.Command(command[0], command[1:]...))
		})
	}
}

func requireKillLeavesNoProcess(t *testing.T, testBinary *exec.Cmd) {
	t.Helper()
	tempDir := t.TempDir()
	startUntilCleanup(t, testBinary, tempDir)
	kubectlRuns := func() bool {
		return strings.Contains(strings.Join(processesNaming(t, tempDir), "\n"), "kubectl port-forward")
	}
	started := waitUntil(t, kubectlRuns, 20*time.Second)

	killAndReap(testBinary)

	if !started {
		t.Fatal("the test binary never started the port-forward")
	}
	requireNoProcessNaming(t, tempDir)
}

func startUntilCleanup(t *testing.T, testBinary *exec.Cmd, tempDir string) {
	t.Helper()
	if err := ensureBinary(t); err != nil {
		t.Fatal(err)
	}
	testBinary.Env = append(os.Environ(), "TMPDIR="+tempDir, prebuiltAppEnv+"="+binPath)
	if _, err := testBinary.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	if err := testBinary.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { killAndReap(testBinary) })
}

func killAndReap(testBinary *exec.Cmd) {
	_ = testBinary.Process.Kill()
	_ = testBinary.Wait()
}

func TestPortForward_RunsUntilItsParentIsGone(t *testing.T) {
	if os.Getenv(prebuiltAppEnv) == "" {
		t.Skip("only runs as a child of TestPortForward_KilledTestBinaryLeavesNoProcess")
	}
	startAppWithEndlessKubectl(t)
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func startAppWithEndlessKubectl(t *testing.T) *TUITestFramework {
	t.Helper()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)
	srv, err := MockArgoServer()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteArgoConfigPortForward(cfgPath, "test-token"); err != nil {
		t.Fatal(err)
	}
	opts := DefaultMockKubectlOptions()
	opts.LocalPort = extractPortFromURL(srv.URL)
	kubectl, _ := createMockKubectl(t, tf.Workspace(), opts)
	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath},
		"PATH="+filepath.Dir(kubectl)+":"+os.Getenv("PATH"),
	); err != nil {
		t.Fatal(err)
	}
	if !tf.WaitForScreen("cluster-a", 10*time.Second) {
		t.Fatalf("no apps through the port-forward:\n%s", tf.Screen())
	}
	return tf
}

func requireNoProcessNaming(t *testing.T, dir string) {
	t.Helper()
	if !waitUntil(t, func() bool { return len(processesNaming(t, dir)) == 0 }, 5*time.Second) {
		t.Errorf("still running:\n%s", strings.Join(processesNaming(t, dir), "\n"))
	}
}

func processesNaming(t *testing.T, dir string) []string {
	t.Helper()
	out, err := exec.Command("ps", "-A", "-ww", "-o", "pid=,args=").Output()
	if err != nil {
		t.Fatal(err)
	}
	var naming []string
	for line := range strings.Lines(string(out)) {
		if strings.Contains(line, dir) {
			naming = append(naming, strings.TrimSpace(line))
		}
	}
	return naming
}
