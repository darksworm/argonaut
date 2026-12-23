//go:build e2e && unix

package main

import (
	"strings"
	"testing"
	"time"
)

func TestK9s_NotFound_ShowsErrorModal(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerWithResources()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfig(cfgPath, srv.URL); err != nil {
		t.Fatalf("write config: %v", err)
	}

	kubeconfigPath := setupSingleContextKubeconfig(t, tf.workspace, "cluster-a")

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath},
		"ARGONAUT_K9S_COMMAND=/nonexistent/k9s",
		"KUBECONFIG="+kubeconfigPath,
	); err != nil {
		t.Fatalf("start app: %v", err)
	}

	if !tf.WaitForPlain("cluster-a", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("clusters not visible")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatalf("open command: %v", err)
	}
	_ = tf.Send("resources demo")
	_ = tf.Enter()

	if !tf.WaitForPlain("Deployment", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("tree view not loaded")
	}

	_ = tf.Send("j")

	_ = tf.Send("K")

	if !tf.WaitForPlain("k9s Error", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("k9s error modal not shown")
	}

	snapshot := tf.SnapshotPlain()
	if !strings.Contains(snapshot, "k9s not found") {
		t.Log(snapshot)
		t.Fatal("error message about k9s not found is missing")
	}

	_ = tf.Enter()
	if !tf.WaitForPlain("Application [demo]", 2*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("should be back in tree view after dismissing error modal")
	}
}

func TestK9s_OpenApplicationCR(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerWithResources()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfig(cfgPath, srv.URL); err != nil {
		t.Fatalf("write config: %v", err)
	}

	mockK9s, argsFile := createMockK9s(t, tf.workspace, 0)
	kubeconfigPath := setupMultipleContextsKubeconfigNoCurrent(t, tf.workspace, []string{
		"mgmt-cluster",
		"workload-cluster",
	})

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath},
		"ARGONAUT_K9S_COMMAND="+mockK9s,
		"KUBECONFIG="+kubeconfigPath,
	); err != nil {
		t.Fatalf("start app: %v", err)
	}

	if !tf.WaitForPlain("cluster-a", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("clusters not visible")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatalf("open command: %v", err)
	}
	_ = tf.Send("resources demo")
	_ = tf.Enter()

	if !tf.WaitForPlain("Application [demo]", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("tree view not loaded with Application root")
	}

	snapshot := tf.SnapshotPlain()
	if !strings.Contains(snapshot, "Ready • 1/5") {
		t.Log(snapshot)
		t.Fatal("expected cursor at position 1 (Application node)")
	}

	_ = tf.Send("K")

	if !tf.WaitForPlain("Select Kubernetes Context", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("context picker should appear for Application CR")
	}

	_ = tf.Enter()

	if !tf.WaitForPlain("Mock k9s", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("mock k9s was not launched")
	}

	args := readMockK9sArgs(t, argsFile)
	if args == "" {
		t.Fatal("k9s was not invoked")
	}

	if !strings.Contains(args, "-c applications.argoproj.io /demo") {
		t.Errorf("expected args to contain '-c applications.argoproj.io /demo', got: %s", args)
	}

	if !strings.Contains(args, "-n argocd") {
		t.Errorf("expected args to contain '-n argocd', got: %s", args)
	}

	if !strings.Contains(args, "--context mgmt-cluster") {
		t.Errorf("expected args to contain '--context mgmt-cluster', got: %s", args)
	}
}

func TestK9s_OpenApplicationFromAppsList(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerWithResources()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfig(cfgPath, srv.URL); err != nil {
		t.Fatalf("write config: %v", err)
	}

	mockK9s, argsFile := createMockK9s(t, tf.workspace, 0)
	kubeconfigPath := setupMultipleContextsKubeconfigNoCurrent(t, tf.workspace, []string{
		"mgmt-cluster",
		"workload-cluster",
	})

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath},
		"ARGONAUT_K9S_COMMAND="+mockK9s,
		"KUBECONFIG="+kubeconfigPath,
	); err != nil {
		t.Fatalf("start app: %v", err)
	}

	if !tf.WaitForPlain("cluster-a", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("clusters not visible")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatalf("open command: %v", err)
	}
	_ = tf.Send("apps")
	_ = tf.Enter()

	if !tf.WaitForPlain("demo", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("apps not visible")
	}

	_ = tf.Send("K")

	if !tf.WaitForPlain("Select Kubernetes Context", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("context picker should appear for Application CR from app list")
	}

	_ = tf.Enter()

	if !tf.WaitForPlain("Mock k9s", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("mock k9s was not launched")
	}

	args := readMockK9sArgs(t, argsFile)
	if args == "" {
		t.Fatal("k9s was not invoked")
	}

	if !strings.Contains(args, "-c applications.argoproj.io /demo") {
		t.Errorf("expected args to contain '-c applications.argoproj.io /demo', got: %s", args)
	}

	if !strings.Contains(args, "-n argocd") {
		t.Errorf("expected args to contain '-n argocd', got: %s", args)
	}

	if !strings.Contains(args, "--context mgmt-cluster") {
		t.Errorf("expected args to contain '--context mgmt-cluster', got: %s", args)
	}
}

func TestK9s_OpenDeploymentResource(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerWithResources()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfig(cfgPath, srv.URL); err != nil {
		t.Fatalf("write config: %v", err)
	}

	mockK9s, argsFile := createMockK9s(t, tf.workspace, 0)
	kubeconfigPath := setupSingleContextKubeconfig(t, tf.workspace, "cluster-a")

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath},
		"ARGONAUT_K9S_COMMAND="+mockK9s,
		"KUBECONFIG="+kubeconfigPath,
	); err != nil {
		t.Fatalf("start app: %v", err)
	}

	if !tf.WaitForPlain("cluster-a", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("clusters not visible")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatalf("open command: %v", err)
	}
	_ = tf.Send("resources demo")
	_ = tf.Enter()

	if !tf.WaitForPlain("Deployment", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("tree view not loaded")
	}

	_ = tf.Send("j")

	_ = tf.Send("K")

	if !tf.WaitForPlain("Mock k9s", 5*time.Second) {
		snapshot := tf.SnapshotPlain()
		if strings.Contains(snapshot, "Select Kubernetes Context") {
			t.Fatal("context picker appeared - kubeconfig may have multiple contexts")
		}
		t.Log(snapshot)
		t.Fatal("mock k9s was not launched")
	}

	args := readMockK9sArgs(t, argsFile)
	if args == "" {
		t.Fatal("k9s was not invoked")
	}

	if !strings.Contains(args, "-c deploy /demo-deploy") {
		t.Errorf("expected args to contain '-c deploy /demo-deploy', got: %s", args)
	}

	if !strings.Contains(args, "-n default") {
		t.Errorf("expected args to contain '-n default', got: %s", args)
	}

	if !strings.Contains(args, "--context cluster-a") {
		t.Errorf("expected args to contain '--context cluster-a', got: %s", args)
	}
}

func TestK9s_OpenServiceResource(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerWithResources()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfig(cfgPath, srv.URL); err != nil {
		t.Fatalf("write config: %v", err)
	}

	mockK9s, argsFile := createMockK9s(t, tf.workspace, 0)
	kubeconfigPath := setupSingleContextKubeconfig(t, tf.workspace, "cluster-a")

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath},
		"ARGONAUT_K9S_COMMAND="+mockK9s,
		"KUBECONFIG="+kubeconfigPath,
	); err != nil {
		t.Fatalf("start app: %v", err)
	}

	if !tf.WaitForPlain("cluster-a", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("clusters not visible")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatalf("open command: %v", err)
	}
	_ = tf.Send("resources demo")
	_ = tf.Enter()

	if !tf.WaitForPlain("Service", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("tree view not loaded with Service")
	}

	const downPastDeploymentReplicaSetAndPod = "jjjj"
	_ = tf.Send(downPastDeploymentReplicaSetAndPod + "K")

	if !tf.WaitForPlain("Mock k9s", 5*time.Second) {
		snapshot := tf.SnapshotPlain()
		if strings.Contains(snapshot, "Select Kubernetes Context") {
			t.Fatal("context picker appeared - kubeconfig may have multiple contexts")
		}
		t.Log(snapshot)
		t.Fatal("mock k9s was not launched")
	}

	args := readMockK9sArgs(t, argsFile)
	if args == "" {
		t.Fatal("k9s was not invoked")
	}

	if !strings.Contains(args, "-c svc /demo-svc") {
		t.Errorf("expected args to contain '-c svc /demo-svc', got: %s", args)
	}
}

func TestK9s_TerminalRestoredAfterExit(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerWithResources()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfig(cfgPath, srv.URL); err != nil {
		t.Fatalf("write config: %v", err)
	}

	mockK9s, _ := createMockK9s(t, tf.workspace, 0)
	kubeconfigPath := setupSingleContextKubeconfig(t, tf.workspace, "cluster-a")

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath},
		"ARGONAUT_K9S_COMMAND="+mockK9s,
		"KUBECONFIG="+kubeconfigPath,
	); err != nil {
		t.Fatalf("start app: %v", err)
	}

	if !tf.WaitForPlain("cluster-a", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("clusters not visible")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatalf("open command: %v", err)
	}
	_ = tf.Send("resources demo")
	_ = tf.Enter()

	if !tf.WaitForPlain("Deployment", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("tree view not loaded")
	}

	_ = tf.Send("jK")

	if !tf.WaitForPlain("Mock k9s", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("mock k9s was not launched")
	}

	_ = tf.Send("jk")
	if err := tf.OpenCommand(); err != nil {
		t.Fatalf("command mode failed after k9s exit: %v", err)
	}
	_ = tf.Send("\x1b")

	if !tf.WaitForPlain("Application [demo]", 2*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("UI not functional after k9s exit")
	}
}

func TestK9s_ContextPicker_SingleContext_StillShowsPicker(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerWithResources()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfig(cfgPath, srv.URL); err != nil {
		t.Fatalf("write config: %v", err)
	}

	mockK9s, argsFile := createMockK9s(t, tf.workspace, 0)
	kubeconfigPath := setupSingleContextKubeconfig(t, tf.workspace, "my-single-context")

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath},
		"ARGONAUT_K9S_COMMAND="+mockK9s,
		"KUBECONFIG="+kubeconfigPath,
	); err != nil {
		t.Fatalf("start app: %v", err)
	}

	if !tf.WaitForPlain("cluster-a", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("clusters not visible")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatalf("open command: %v", err)
	}
	_ = tf.Send("resources demo")
	_ = tf.Enter()

	if !tf.WaitForPlain("Deployment", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("tree view not loaded")
	}

	_ = tf.Send("j")

	_ = tf.Send("K")

	if !tf.WaitForPlain("Select Kubernetes Context", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("context picker should appear even with single context, so that K cannot open the wrong cluster")
	}

	if !tf.WaitForPlain("my-single-context", 2*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("context 'my-single-context' not shown in picker")
	}

	_ = tf.Enter()

	if !tf.WaitForPlain("Mock k9s", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("mock k9s was not launched")
	}

	args := readMockK9sArgs(t, argsFile)
	if !strings.Contains(args, "--context my-single-context") {
		t.Errorf("expected context 'my-single-context', got args: %s", args)
	}
}

func TestK9s_ContextPicker_MultipleContexts(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerWithResources()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfig(cfgPath, srv.URL); err != nil {
		t.Fatalf("write config: %v", err)
	}

	mockK9s, argsFile := createMockK9s(t, tf.workspace, 0)
	kubeconfigPath := setupMultipleContextsKubeconfigNoCurrent(t, tf.workspace, []string{
		"dev-cluster",
		"staging-cluster",
		"prod-cluster",
	})

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath},
		"ARGONAUT_K9S_COMMAND="+mockK9s,
		"KUBECONFIG="+kubeconfigPath,
	); err != nil {
		t.Fatalf("start app: %v", err)
	}

	if !tf.WaitForPlain("cluster-a", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("clusters not visible")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatalf("open command: %v", err)
	}
	_ = tf.Send("resources demo")
	_ = tf.Enter()

	if !tf.WaitForPlain("Deployment", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("tree view not loaded")
	}

	_ = tf.Send("j")

	_ = tf.Send("K")

	if !tf.WaitForPlain("Select Kubernetes Context", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("context picker modal not shown")
	}

	snapshot := tf.SnapshotPlain()
	for _, ctx := range []string{"dev-cluster", "staging-cluster", "prod-cluster"} {
		if !strings.Contains(snapshot, ctx) {
			t.Errorf("context %q not visible in picker", ctx)
		}
	}

	_ = tf.Send("j")
	const cursorRendersBeforeEnter = 100 * time.Millisecond
	time.Sleep(cursorRendersBeforeEnter)
	_ = tf.Enter()

	if !tf.WaitForPlain("Mock k9s", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("mock k9s was not launched after context selection")
	}

	args := readMockK9sArgs(t, argsFile)
	if !strings.Contains(args, "--context staging-cluster") {
		t.Errorf("expected context 'staging-cluster', got args: %s", args)
	}
}

func TestK9s_ContextPicker_NavigateWithJK(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerWithResources()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfig(cfgPath, srv.URL); err != nil {
		t.Fatalf("write config: %v", err)
	}

	mockK9s, argsFile := createMockK9s(t, tf.workspace, 0)
	kubeconfigPath := setupMultipleContextsKubeconfigNoCurrent(t, tf.workspace, []string{
		"ctx-1",
		"ctx-2",
		"ctx-3",
	})

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath},
		"ARGONAUT_K9S_COMMAND="+mockK9s,
		"KUBECONFIG="+kubeconfigPath,
	); err != nil {
		t.Fatalf("start app: %v", err)
	}

	if !tf.WaitForPlain("cluster-a", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("clusters not visible")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatalf("open command: %v", err)
	}
	_ = tf.Send("resources demo")
	_ = tf.Enter()

	if !tf.WaitForPlain("Deployment", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("tree view not loaded")
	}

	_ = tf.Send("j")
	_ = tf.Send("K")

	if !tf.WaitForPlain("Select Kubernetes Context", 3*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("context picker not shown")
	}

	const cursorRendersBeforeNextKey = 50 * time.Millisecond
	_ = tf.Send("j")
	time.Sleep(cursorRendersBeforeNextKey)
	_ = tf.Send("j")
	time.Sleep(cursorRendersBeforeNextKey)
	_ = tf.Send("k")
	time.Sleep(cursorRendersBeforeNextKey)
	_ = tf.Enter()

	if !tf.WaitForPlain("Mock k9s", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("mock k9s was not launched after context selection")
	}

	args := readMockK9sArgs(t, argsFile)
	if !strings.Contains(args, "--context ctx-2") {
		t.Errorf("expected context 'ctx-2', got args: %s", args)
	}
}

func TestK9s_InCluster_ShowsContextPicker(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerWithInCluster()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfig(cfgPath, srv.URL); err != nil {
		t.Fatalf("write config: %v", err)
	}

	mockK9s, argsFile := createMockK9s(t, tf.workspace, 0)
	kubeconfigPath := setupMultipleContextsKubeconfigWithCurrent(t, tf.workspace,
		[]string{"dev-cluster", "staging-cluster", "prod-cluster"}, "staging-cluster")

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath},
		"ARGONAUT_K9S_COMMAND="+mockK9s,
		"KUBECONFIG="+kubeconfigPath,
	); err != nil {
		t.Fatalf("start app: %v", err)
	}

	if !tf.WaitForPlain("in-cluster", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("clusters not visible")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatalf("open command: %v", err)
	}
	_ = tf.Send("resources demo")
	_ = tf.Enter()

	if !tf.WaitForPlain("Deployment", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("tree view not loaded")
	}

	_ = tf.Send("j")

	_ = tf.Send("K")

	if !tf.WaitForPlain("Select Kubernetes Context", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("context picker should appear for in-cluster apps")
	}

	snapshot := tf.SnapshotPlain()
	for _, ctx := range []string{"dev-cluster", "staging-cluster", "prod-cluster"} {
		if !strings.Contains(snapshot, ctx) {
			t.Errorf("context %q not visible in picker", ctx)
		}
	}

	_ = tf.Enter()

	if !tf.WaitForPlain("Mock k9s", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("mock k9s was not launched")
	}

	args := readMockK9sArgs(t, argsFile)
	if !strings.Contains(args, "--context staging-cluster") {
		t.Errorf("expected pre-selected context 'staging-cluster', got args: %s", args)
	}
}

func TestK9s_KeyboardInputForwarded(t *testing.T) {
	t.Parallel()
	tf := NewTUITest(t)
	t.Cleanup(tf.Cleanup)

	srv, err := MockArgoServerWithResources()
	if err != nil {
		t.Fatalf("mock server: %v", err)
	}
	t.Cleanup(srv.Close)

	cfgPath, err := tf.SetupWorkspace()
	if err != nil {
		t.Fatalf("setup workspace: %v", err)
	}
	if err := WriteArgoConfig(cfgPath, srv.URL); err != nil {
		t.Fatalf("write config: %v", err)
	}

	mockK9s, _, inputFile := createInteractiveMockK9s(t, tf.workspace)
	kubeconfigPath := setupSingleContextKubeconfig(t, tf.workspace, "cluster-a")

	if err := tf.StartAppArgs([]string{"-argocd-config=" + cfgPath},
		"ARGONAUT_K9S_COMMAND="+mockK9s,
		"KUBECONFIG="+kubeconfigPath,
	); err != nil {
		t.Fatalf("start app: %v", err)
	}

	if !tf.WaitForPlain("cluster-a", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("clusters not visible")
	}

	if err := tf.OpenCommand(); err != nil {
		t.Fatalf("open command: %v", err)
	}
	_ = tf.Send("resources demo")
	_ = tf.Enter()

	if !tf.WaitForPlain("Deployment", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("tree view not loaded")
	}

	_ = tf.Send("j")
	_ = tf.Send("K")

	if !tf.WaitForPlain("Mock k9s", 5*time.Second) {
		t.Log(tf.SnapshotPlain())
		t.Fatal("mock k9s was not launched")
	}

	_ = tf.Send("hello")

	var input string
	inputDeadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(inputDeadline) {
		input = readMockK9sInput(t, inputFile)
		if input != "" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	if input != "hello" {
		t.Errorf("expected k9s to receive 'hello', got: %q", input)
	}
}
