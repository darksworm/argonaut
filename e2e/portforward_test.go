//go:build e2e && unix

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPortForward_HappyPath(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServer()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}

	if err := WriteArgoConfigPortForward(cfgPath, "test-token"); err != nil {
		t.Fatalf("write config: %v", err)
	}

	opts := DefaultMockKubectlOptions()
	opts.LocalPort = extractPortFromURL(srv.URL)

	mockKubectl, argsFile := createMockKubectl(t, tf.workspace, opts)

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath},
		"PATH="+filepath.Dir(mockKubectl)+":"+os.Getenv("PATH"),
	); err != nil {
		t.Fatalf("start app: %v", err)
	}

	if !tf.WaitForPlain("cluster-a", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("expected to see 'cluster-a' after port-forward established")
	}

	args := readMockKubectlArgs(t, argsFile)
	if len(args) < 2 {
		t.Fatalf("expected at least 2 kubectl calls (version + get pods), got %d: %v", len(args), args)
	}

	foundGetPods := false
	for _, arg := range args {
		if strings.Contains(arg, "get") &&
			strings.Contains(arg, "pods") &&
			strings.Contains(arg, "-n argocd") &&
			strings.Contains(arg, "app.kubernetes.io/name=argocd-server") {
			foundGetPods = true
			break
		}
	}
	if !foundGetPods {
		t.Errorf("expected kubectl get pods with argocd namespace and selector, got: %v", args)
	}

	foundPortForward := false
	for _, arg := range args {
		if strings.Contains(arg, "port-forward") &&
			strings.Contains(arg, "argocd-server") {
			foundPortForward = true
			break
		}
	}
	if !foundPortForward {
		t.Errorf("expected kubectl port-forward call, got: %v", args)
	}
}

func TestPortForward_NoPodFound(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}

	if err := WriteArgoConfigPortForward(cfgPath, "test-token"); err != nil {
		t.Fatalf("write config: %v", err)
	}

	opts := DefaultMockKubectlOptions()
	opts.PodName = ""

	mockKubectl, _ := createMockKubectl(t, tf.workspace, opts)

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath},
		"PATH="+filepath.Dir(mockKubectl)+":"+os.Getenv("PATH"),
	); err != nil {
		t.Fatalf("start app: %v", err)
	}

	var snapshot string
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snapshot = tf.SnapshotPlain()
		if strings.Contains(snapshot, "Troubleshooting") || strings.Contains(snapshot, "no ready pods") {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	if !strings.Contains(snapshot, "Troubleshooting") && !strings.Contains(snapshot, "no ready pods") {
		t.Logf("Output: %s", snapshot)
		t.Error("expected troubleshooting tips or 'no ready pods' error message")
	}
}

func TestPortForward_Reconnection(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServer()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}

	if err := WriteArgoConfigPortForward(cfgPath, "test-token"); err != nil {
		t.Fatalf("write config: %v", err)
	}

	opts := DefaultMockKubectlOptions()
	opts.LocalPort = extractPortFromURL(srv.URL)
	opts.PFExitAfter = 100 * time.Millisecond

	mockKubectl, argsFile := createMockKubectl(t, tf.workspace, opts)

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath},
		"PATH="+filepath.Dir(mockKubectl)+":"+os.Getenv("PATH"),
		"ARGONAUT_PF_RECONNECT_DELAY=50ms",
	); err != nil {
		t.Fatalf("start app: %v", err)
	}

	if !tf.WaitForPlain("cluster-a", 10*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("expected to see 'cluster-a' initially")
	}

	var args []string
	if !waitUntil(t, func() bool {
		args = readMockKubectlArgs(t, argsFile)
		count := 0
		for _, arg := range args {
			if strings.Contains(arg, "port-forward") {
				count++
			}
		}
		return count >= 2
	}, 3*time.Second) {
		t.Fatalf("expected at least 2 port-forward calls within 3s. Args: %v", args)
	}

	portForwardCount := 0
	for _, arg := range args {
		if strings.Contains(arg, "port-forward") {
			portForwardCount++
		}
	}

	if portForwardCount < 2 {
		t.Errorf("expected at least 2 port-forward calls (initial + reconnection), got %d. Args: %v", portForwardCount, args)
	}

	snapshot := tf.SnapshotPlain()
	if len(snapshot) < 10 {
		t.Errorf("expected app to have some output after reconnection attempt, got: %s", snapshot)
	}
}
