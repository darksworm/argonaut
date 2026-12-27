package portforward

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	cblog "github.com/charmbracelet/log"
)

const (
	DefaultServerName = "argocd-server"

	DefaultTargetPort = 8080

	maxReconnectAttempts = 5
)

var reconnectDelay = func() time.Duration {
	if v := os.Getenv("ARGONAUT_PF_RECONNECT_DELAY"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= 0 {
			return d
		}
	}
	return 2 * time.Second
}()

var portRegex = regexp.MustCompile(`Forwarding from 127\.0\.0\.1:(\d+)`)

type Manager struct {
	kubeContext string

	namespace  string
	serverName string
	targetPort int

	mu             sync.RWMutex
	cmd            *exec.Cmd
	localPort      int
	running        bool
	stopCh         chan struct{}
	monitorDone    chan struct{}
	reconnectCount int
	onReconnect    func(port int)
	onDisconnect   func(err error)
}

type Options struct {
	Namespace string

	KubeContext string

	ServerName string

	TargetPort int

	OnReconnect func(port int)

	OnDisconnect func(err error)
}

func NewManager(opts Options) *Manager {
	if opts.Namespace == "" {
		opts.Namespace = "argocd"
	}
	if opts.ServerName == "" {
		opts.ServerName = DefaultServerName
	}
	if opts.TargetPort == 0 {
		opts.TargetPort = DefaultTargetPort
	}

	return &Manager{
		kubeContext:  opts.KubeContext,
		namespace:    opts.Namespace,
		serverName:   opts.ServerName,
		targetPort:   opts.TargetPort,
		stopCh:       make(chan struct{}),
		onReconnect:  opts.OnReconnect,
		onDisconnect: opts.OnDisconnect,
	}
}

func (m *Manager) Start(ctx context.Context) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.running {
		return m.localPort, nil
	}

	m.recreateStopChClosedByStop()

	podName, err := m.findReadyPod(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to find ArgoCD server pod: %w", err)
	}

	cblog.With("component", "portforward").Info("Found ArgoCD server pod", "pod", podName, "namespace", m.namespace)

	cmd, port, err := m.startPortForward(ctx, podName)
	if err != nil {
		return 0, err
	}

	m.markPortForwardRunning(cmd, port)

	go m.monitor()

	return port, nil
}

func (m *Manager) recreateStopChClosedByStop() {
	select {
	case <-m.stopCh:
		m.stopCh = make(chan struct{})
	default:
	}
}

func (m *Manager) markPortForwardRunning(cmd *exec.Cmd, port int) {
	m.cmd = cmd
	m.localPort = port
	m.running = true
	m.reconnectCount = 0
	m.monitorDone = make(chan struct{})
}

func (m *Manager) Stop() {
	m.mu.Lock()

	if !m.running {
		m.mu.Unlock()
		return
	}

	close(m.stopCh)
	m.running = false

	if m.cmd != nil && m.cmd.Process != nil {
		_ = m.cmd.Process.Kill()
	}

	// why: once the lock is free, Start can replace m.monitorDone. A later read could
	// make Stop wait for that new monitor, which runs until the next Stop.
	monitorDone := m.monitorDone
	m.mu.Unlock()

	if monitorDone != nil {
		<-monitorDone
	}

	cblog.With("component", "portforward").Info("Port-forward stopped")
}

func (m *Manager) LocalPort() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.localPort
}

func (m *Manager) IsRunning() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.running
}

func (m *Manager) ServerAddress() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return fmt.Sprintf("127.0.0.1:%d", m.localPort)
}

func (m *Manager) findReadyPod(ctx context.Context) (string, error) {
	labelSelector := fmt.Sprintf("app.kubernetes.io/name=%s", m.serverName)

	cmd := exec.CommandContext(ctx, "kubectl", m.inKubeContext("get", "pods",
		"-n", m.namespace,
		"-l", labelSelector,
		"--field-selector=status.phase=Running",
		"-o", "jsonpath={.items[?(@.status.containerStatuses[0].ready==true)].metadata.name}",
	)...)

	output, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return "", fmt.Errorf("kubectl error: %s", string(exitErr.Stderr))
		}
		return "", err
	}

	pods := strings.Fields(string(output))
	if len(pods) == 0 {
		return "", fmt.Errorf("no ready pods found with selector %s in namespace %s", labelSelector, m.namespace)
	}

	return pods[0], nil
}

func (m *Manager) inKubeContext(args ...string) []string {
	if m.kubeContext == "" {
		return args
	}
	return append(args, "--context", m.kubeContext)
}

func (m *Manager) startPortForward(ctx context.Context, podName string) (*exec.Cmd, int, error) {
	cmd, stdout, err := m.launchPortForwardCmd(podName)
	if err != nil {
		return nil, 0, err
	}

	killOnReturn := true
	defer func() {
		if killOnReturn && cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()

	port, err := m.waitForPortForwardPort(ctx, stdout)
	if err != nil {
		return nil, 0, err
	}
	killOnReturn = false
	return cmd, port, nil
}

func (m *Manager) launchPortForwardCmd(podName string) (*exec.Cmd, io.Reader, error) {
	portSpec := fmt.Sprintf(":%d", m.targetPort)

	cmd := exec.Command("kubectl", m.inKubeContext("port-forward", "-n", m.namespace, podName, portSpec)...)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create stdout pipe: %w", err)
	}

	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("failed to start kubectl port-forward: %w", err)
	}

	go logPortForwardStderr(stderr)
	return cmd, stdout, nil
}

func logPortForwardStderr(stderr io.Reader) {
	scanner := bufio.NewScanner(stderr)
	for scanner.Scan() {
		cblog.With("component", "portforward").Debug("kubectl stderr", "line", scanner.Text())
	}
	discardUntilClosed(stderr)
}

func (m *Manager) waitForPortForwardPort(ctx context.Context, stdout io.Reader) (int, error) {
	portCh := make(chan int, 1)
	errCh := make(chan error, 1)
	go scanPortForwardPort(stdout, portCh, errCh)

	select {
	case port := <-portCh:
		cblog.With("component", "portforward").Info("Port-forward established", "localPort", port, "targetPort", m.targetPort)
		return port, nil
	case err := <-errCh:
		return 0, err
	case <-time.After(10 * time.Second):
		return 0, fmt.Errorf("timeout waiting for port-forward to establish")
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

func scanPortForwardPort(stdout io.Reader, portCh chan<- int, errCh chan<- error) {
	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		line := scanner.Text()
		cblog.With("component", "portforward").Debug("kubectl stdout", "line", line)

		if port, ok := parsePortForwardLine(line); ok {
			portCh <- port
			discardUntilClosed(stdout)
			return
		}
	}
	if err := scanner.Err(); err != nil {
		errCh <- err
	} else {
		errCh <- fmt.Errorf("kubectl port-forward exited without providing port")
	}
}

func discardUntilClosed(output io.Reader) {
	_, _ = io.Copy(io.Discard, output)
}

func parsePortForwardLine(line string) (int, bool) {
	matches := portRegex.FindStringSubmatch(line)
	if len(matches) < 2 {
		return 0, false
	}
	port, err := strconv.Atoi(matches[1])
	return port, err == nil
}

func (m *Manager) monitor() {
	defer close(m.monitorDone)

	for {
		if m.portForwardStopRequested() {
			return
		}

		m.waitForPortForwardExit()

		if !m.portForwardRestartAllowed() || !m.waitPortForwardReconnectDelay() {
			return
		}

		cmd, port, ok := m.reconnectPortForward()
		if !ok {
			continue
		}

		if !m.adoptReconnectedPortForward(cmd, port) {
			return
		}
	}
}

func (m *Manager) portForwardStopRequested() bool {
	select {
	case <-m.stopCh:
		m.mu.RLock()
		cmd := m.cmd
		m.mu.RUnlock()
		killAndReapPortForwardCmd(cmd)
		return true
	default:
		return false
	}
}

func killAndReapPortForwardCmd(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
}

func (m *Manager) waitForPortForwardExit() {
	m.mu.RLock()
	cmd := m.cmd
	m.mu.RUnlock()

	if cmd != nil {
		err := cmd.Wait()
		cblog.With("component", "portforward").Warn("Port-forward disconnected", "err", err)
	}
}

func (m *Manager) portForwardRestartAllowed() bool {
	m.mu.Lock()
	if !m.running {
		m.mu.Unlock()
		return false
	}

	m.reconnectCount++
	if m.reconnectCount > maxReconnectAttempts {
		m.running = false
		m.mu.Unlock()
		m.reportPortForwardGaveUp()
		return false
	}
	m.mu.Unlock()

	cblog.With("component", "portforward").Info("Attempting to reconnect", "attempt", m.reconnectCount)
	return true
}

func (m *Manager) reportPortForwardGaveUp() {
	cblog.With("component", "portforward").Error("Max reconnection attempts reached")
	if m.onDisconnect != nil {
		m.onDisconnect(fmt.Errorf("port-forward failed after %d reconnection attempts", maxReconnectAttempts))
	}
}

func (m *Manager) waitPortForwardReconnectDelay() bool {
	select {
	case <-m.stopCh:
		return false
	case <-time.After(reconnectDelay):
		return true
	}
}

func (m *Manager) reconnectPortForward() (*exec.Cmd, int, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)

	podName, err := m.findReadyPod(ctx)
	if err != nil {
		cblog.With("component", "portforward").Warn("Failed to find pod for reconnection", "err", err)
		cancel()
		return nil, 0, false
	}

	cmd, port, err := m.startPortForward(ctx, podName)
	cancel()

	if err != nil {
		cblog.With("component", "portforward").Warn("Failed to reconnect", "err", err)
		return nil, 0, false
	}
	return cmd, port, true
}

func (m *Manager) adoptReconnectedPortForward(cmd *exec.Cmd, port int) bool {
	m.mu.Lock()
	if !m.running {
		m.mu.Unlock()
		killAndReapPortForwardCmd(cmd)
		return false
	}
	m.cmd = cmd
	m.localPort = port
	m.reconnectCount = 0
	m.mu.Unlock()

	cblog.With("component", "portforward").Info("Reconnected successfully", "port", port)

	if m.onReconnect != nil {
		m.onReconnect(port)
	}
	return true
}

func CurrentKubeContext(ctx context.Context) string {
	output, err := exec.CommandContext(ctx, "kubectl", "config", "current-context").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(output))
}

func CheckKubectl(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, "kubectl", "version", "--client", "--output=json")
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("kubectl not found or not configured: %w", err)
	}
	return nil
}
