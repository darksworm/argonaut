package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/config"
	appcontext "github.com/darksworm/argonaut/pkg/context"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/portforward"
	"github.com/darksworm/argonaut/pkg/services"
	"github.com/darksworm/argonaut/pkg/theme"
	"github.com/darksworm/argonaut/pkg/trust"
)

// CoreModeError indicates that ArgoCD is running in core mode
type CoreModeError struct{}

func (e *CoreModeError) Error() string {
	return "ArgoCD is running in core mode"
}

// PortForwardModeError indicates that ArgoCD is configured for port-forward mode
type PortForwardModeError struct {
	Token string
}

func (e *PortForwardModeError) Error() string {
	return "ArgoCD is configured for port-forward mode"
}

// appVersion is the Argonaut version shown in the ASCII banner.
// Override at build time: go build -ldflags "-X main.appVersion=1.16.0"
var appVersion = "dev"

// Color definitions for help output (updated by theme system)
var (
	helpTitleColor     = lipgloss.Color("14") // Cyan (fallback)
	helpSectionColor   = lipgloss.Color("11") // Yellow (fallback)
	helpHighlightColor = lipgloss.Color("10") // Green (fallback)
	helpTextColor      = lipgloss.Color("15") // Bright white (fallback)
	helpDimColor       = lipgloss.Color("8")  // Dim (fallback)
	helpUrlColor       = lipgloss.Color("12") // Blue (fallback)
)

// renderColorfulHelp creates a beautifully styled help output
func renderColorfulHelp(fs *flag.FlagSet) string {
	var help strings.Builder
	sectionStyle := lipgloss.NewStyle().Foreground(helpSectionColor).Bold(true)
	writeCLIHelpUsage(&help, sectionStyle)
	writeCLIHelpOptions(&help, sectionStyle, fs)
	writeCLIHelpPrerequisites(&help, sectionStyle)
	writeCLIHelpDependencies(&help, sectionStyle)
	return help.String()
}

func writeCLIHelpUsage(help *strings.Builder, sectionStyle lipgloss.Style) {
	titleStyle := lipgloss.NewStyle().Foreground(helpTitleColor).Bold(true)
	help.WriteString(titleStyle.Render("argonaut"))
	help.WriteString(" - Interactive terminal UI for Argo CD\n\n")

	help.WriteString(sectionStyle.Render("USAGE"))
	help.WriteString("\n  ")
	help.WriteString(lipgloss.NewStyle().Foreground(helpTextColor).Render("argonaut"))
	help.WriteString(lipgloss.NewStyle().Foreground(helpDimColor).Render(" [options]"))
	help.WriteString("\n\n")
}

func writeCLIHelpOptions(help *strings.Builder, sectionStyle lipgloss.Style, fs *flag.FlagSet) {
	help.WriteString(sectionStyle.Render("OPTIONS"))
	help.WriteString("\n")

	var flagBuf strings.Builder
	fs.SetOutput(&flagBuf)
	fs.PrintDefaults()
	flagsOutput := flagBuf.String()

	lines := strings.Split(flagsOutput, "\n")
	for _, line := range lines {
		writeCLIHelpFlagLine(help, line)
	}
}

func writeCLIHelpFlagLine(help *strings.Builder, line string) {
	if line == "" {
		return
	}
	if strings.HasPrefix(line, "  -") {
		// Flag line - format can be "  -flagname" or "  -flagname type"
		writeCLIHelpFlagName(help, strings.Fields(line))
	} else if strings.HasPrefix(line, "    \t") {
		help.WriteString(lipgloss.NewStyle().Foreground(helpDimColor).Render(line))
		help.WriteString("\n")
	}
}

func writeCLIHelpFlagName(help *strings.Builder, parts []string) {
	if len(parts) >= 1 {
		help.WriteString("  ")
		help.WriteString(lipgloss.NewStyle().Foreground(helpHighlightColor).Render(parts[0]))
		if len(parts) > 1 {
			help.WriteString(" " + lipgloss.NewStyle().Foreground(helpTextColor).Render(strings.Join(parts[1:], " ")))
		}
		help.WriteString("\n")
	}
}

func writeCLIHelpPrerequisites(help *strings.Builder, sectionStyle lipgloss.Style) {
	help.WriteString("\n")
	help.WriteString(sectionStyle.Render("PREREQUISITES"))
	help.WriteString("\n")
	help.WriteString("  • ")
	help.WriteString(lipgloss.NewStyle().Foreground(helpHighlightColor).Render("ArgoCD CLI"))
	help.WriteString(lipgloss.NewStyle().Foreground(helpTextColor).Render(" must be installed and configured"))
	help.WriteString("\n  • Run ")
	help.WriteString(lipgloss.NewStyle().Foreground(helpHighlightColor).Render("'argocd login <server>'"))
	help.WriteString(lipgloss.NewStyle().Foreground(helpTextColor).Render(" to authenticate before using argonaut"))
	help.WriteString("\n\n")
}

func writeCLIHelpDependencies(help *strings.Builder, sectionStyle lipgloss.Style) {
	help.WriteString(sectionStyle.Render("OPTIONAL DEPENDENCIES"))
	help.WriteString("\n  • ")
	help.WriteString(lipgloss.NewStyle().Foreground(helpHighlightColor).Render("delta"))
	help.WriteString(lipgloss.NewStyle().Foreground(helpTextColor).Render(" - Enhanced diff viewer for better syntax highlighting"))
	help.WriteString("\n    Install: ")
	help.WriteString(lipgloss.NewStyle().Foreground(helpUrlColor).Underline(true).Render("https://github.com/dandavison/delta"))
	help.WriteString("\n\n")

	help.WriteString("For more information, visit: ")
	help.WriteString(lipgloss.NewStyle().Foreground(helpUrlColor).Underline(true).Render("https://github.com/darksworm/argonaut"))
	help.WriteString("\n")
}

func main() {
	setupLogging()
	flags := parseStartupFlags()
	if flags.showVersion {
		fmt.Println(appVersion)
		return
	}
	if flags.showHelp {
		fmt.Print(renderColorfulHelp(flags.fs))
		return
	}

	setupTLSTrust(flags.tlsConfig())
	startup := loadStartupConfig()
	m := newStartupModel(startup, flags.theme)

	cblog.With("component", "app").Info("Loading Argo CD config…")
	m.storeStartupArgoContexts(flags.cfgPath)

	pfManager := m.connectStartupServer(flags.cfgPath, startup.cfg)
	if pfManager != nil {
		defer pfManager.Stop()
	}

	// Start with empty apps - they will be loaded from API
	m.state.Apps = []model.App{}

	runStartupProgram(m)
}

type startupFlags struct {
	fs          *flag.FlagSet
	cfgPath     string
	caCert      string
	caPath      string
	clientCert  string
	clientKey   string
	theme       string
	showVersion bool
	showHelp    bool
}

func parseStartupFlags() *startupFlags {
	flags := &startupFlags{}
	flags.fs = newStartupFlagSet(flags)
	if err := flags.fs.Parse(os.Args[1:]); err != nil {
		if err == flag.ErrHelp {
			flags.showHelp = true
		} else {
			fmt.Fprintf(os.Stderr, "Error parsing flags: %v\n", err)
			os.Exit(1)
		}
	}
	return flags
}

func newStartupFlagSet(flags *startupFlags) *flag.FlagSet {
	fs := flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&flags.showVersion, "version", false, "Show version information and exit")
	fs.BoolVar(&flags.showHelp, "help", false, "Show help information and exit")
	fs.StringVar(&flags.cfgPath, "argocd-config", "", "Path to ArgoCD CLI config file")
	fs.StringVar(&flags.cfgPath, "config", "", "Path to ArgoCD CLI config file (alias)")
	fs.StringVar(&flags.caCert, "ca-cert", "", "Path to CA certificate bundle (PEM format)")
	fs.StringVar(&flags.caPath, "ca-path", "", "Directory containing CA certificates (*.pem, *.crt)")
	// Backward-compatible aliases
	fs.StringVar(&flags.caCert, "cacert", "", "Path to CA certificate bundle (alias)")
	fs.StringVar(&flags.caPath, "capath", "", "Directory containing CA certificates (alias)")
	fs.StringVar(&flags.clientCert, "client-cert", "", "Path to client certificate file (PEM format)")
	fs.StringVar(&flags.clientKey, "client-cert-key", "", "Path to client certificate private key file (PEM format)")
	fs.StringVar(&flags.theme, "theme", "", fmt.Sprintf("UI theme preset (%s)", strings.Join(theme.Names(), ", ")))
	return fs
}

func (f *startupFlags) tlsConfig() TLSConfig {
	return TLSConfig{
		CACertFile:     f.caCert,
		CACertDir:      f.caPath,
		ClientCertFile: f.clientCert,
		ClientKeyFile:  f.clientKey,
	}
}

func newStartupModel(startup startupConfig, themeFlag string) *Model {
	argonautConfig := startup.cfg
	applyStartupTheme(argonautConfig, themeFlag)
	applyStartupRequestTimeout(argonautConfig)

	m := NewModel(argonautConfig)
	m.applyStartupConfig(startup, appVersion)
	m.applySavedSortConfig(argonautConfig)
	return m
}

func applyStartupTheme(argonautConfig *config.ArgonautConfig, themeFlag string) {
	if themeFlag != "" {
		argonautConfig.Appearance.Theme = themeFlag
	}
	palette := theme.FromConfig(argonautConfig)
	applyTheme(palette)
}

func applyStartupRequestTimeout(argonautConfig *config.ArgonautConfig) {
	requestTimeout := argonautConfig.GetRequestTimeout()
	appcontext.SetRequestTimeout(requestTimeout)
	cblog.With("component", "app").Debug("Applied request timeout", "timeout", requestTimeout.String())
}

func (m *Model) applySavedSortConfig(argonautConfig *config.ArgonautConfig) {
	if argonautConfig.Sort.Field != "" {
		m.state.UI.Sort = model.SortConfig{
			Field:     model.SortField(argonautConfig.Sort.Field),
			Direction: model.SortDirection(argonautConfig.Sort.Direction),
		}
	}
}

func (m *Model) storeStartupArgoContexts(cfgPathFlag string) {
	effectiveConfigPath := cfgPathFlag
	if effectiveConfigPath == "" {
		effectiveConfigPath = config.GetConfigPath()
	}
	m.argoConfigPath = effectiveConfigPath

	if cliCfg, cfgErr := config.ReadCLIConfigFromPath(effectiveConfigPath); cfgErr == nil {
		m.state.ContextNames = cliCfg.GetContextNames()
		m.currentContextName = cliCfg.CurrentContext
	}
}

func (m *Model) connectStartupServer(cfgPathFlag string, argonautConfig *config.ArgonautConfig) *portforward.Manager {
	server, err := loadArgoConfig(cfgPathFlag)
	if err == nil {
		cblog.With("component", "app").Info("Loaded Argo CD config", "server", server.BaseURL)
		m.state.Server = server
		// Server is configured - the Init() method will handle showing loading screen
		return nil
	}
	if pfErr, isPortForward := err.(*PortForwardModeError); isPortForward {
		return m.startStartupPortForward(pfErr, argonautConfig)
	}
	if _, isCoreError := err.(*CoreModeError); isCoreError {
		cblog.With("component", "app").Info("ArgoCD core installation detected")
		m.state.Mode = model.ModeCoreDetected
		m.state.Server = nil
		return nil
	}
	cblog.With("component", "app").Error("Could not load Argo CD config", "err", err)
	cblog.With("component", "app").Info("Please run 'argocd login' to configure and authenticate")
	// Set to nil - the app will show auth-required mode
	m.state.Server = nil
	return nil
}

func (m *Model) startStartupPortForward(pfErr *PortForwardModeError, argonautConfig *config.ArgonautConfig) *portforward.Manager {
	cblog.With("component", "app").Info("Port-forward mode detected, starting kubectl port-forward")
	requireStartupKubectl()

	namespace := argonautConfig.GetPortForwardNamespace()
	pfManager := newStartupPortForwardManager(namespace)
	localPort := establishStartupPortForward(pfManager, namespace)

	cblog.With("component", "app").Info("Port-forward established", "localPort", localPort, "namespace", namespace)

	m.state.Server = &model.Server{
		BaseURL:  fmt.Sprintf("http://127.0.0.1:%d", localPort),
		Token:    pfErr.Token,
		Insecure: true, // Local connection doesn't need TLS verification
	}
	return pfManager
}

func requireStartupKubectl() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	if kubectlErr := portforward.CheckKubectl(ctx); kubectlErr != nil {
		cancel()
		fmt.Fprintf(os.Stderr, "Error: kubectl is required for port-forward mode but was not found.\n")
		fmt.Fprintf(os.Stderr, "Please install kubectl and ensure it's in your PATH.\n")
		os.Exit(1)
	}
	cancel()
}

func newStartupPortForwardManager(namespace string) *portforward.Manager {
	return portforward.NewManager(portforward.Options{
		Namespace: namespace,
		OnDisconnect: func(pfDisconnectErr error) {
			// Port-forward failed permanently - exit with error
			fmt.Fprintf(os.Stderr, "Error: port-forward connection lost: %v\n", pfDisconnectErr)
			os.Exit(1)
		},
	})
}

func establishStartupPortForward(pfManager *portforward.Manager, namespace string) int {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	localPort, pfStartErr := pfManager.Start(ctx)
	cancel()
	if pfStartErr != nil {
		fmt.Fprintf(os.Stderr, "Error: failed to establish port-forward: %v\n", pfStartErr)
		fmt.Fprintf(os.Stderr, "\nTroubleshooting tips:\n")
		fmt.Fprintf(os.Stderr, "  • Ensure ArgoCD is installed in namespace '%s'\n", namespace)
		fmt.Fprintf(os.Stderr, "  • Check that you have kubectl access to the cluster\n")
		fmt.Fprintf(os.Stderr, "  • Verify the argocd-server pod is running\n")
		os.Exit(1)
	}
	return localPort
}

func runStartupProgram(m *Model) {
	p := tea.NewProgram(
		m,
	)

	// Store program pointer for terminal hand-off (pager integration)
	m.SetProgram(p)

	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error running program: %v\n", err)
		os.Exit(1)
	}
}

// setupLogging configures logging to write to a file instead of stdout
func setupLogging() {
	// Create temp log file and expose path via env for the logs view
	f, err := os.CreateTemp("", "a9s-*.log")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create temp log file: %v\n", err)
		return
	}
	_ = os.Setenv("ARGONAUT_LOG_FILE", f.Name())

	// Standard library log to same file (for any remaining log.Printf)
	log.SetOutput(f)
	log.SetFlags(log.LstdFlags | log.Lshortfile)

	logger := cblog.NewWithOptions(f, cblog.Options{ReportTimestamp: true})
	logger.SetLevel(startupLogLevel())
	cblog.SetDefault(logger)

	cblog.With("component", "app").Info("Argo CD Apps started", "version", appVersion, "logFile", f.Name())
}

func startupLogLevel() cblog.Level {
	switch strings.ToUpper(os.Getenv("ARGONAUT_LOG_LEVEL")) {
	case "DEBUG":
		return cblog.DebugLevel
	case "WARN":
		return cblog.WarnLevel
	case "ERROR":
		return cblog.ErrorLevel
	case "FATAL":
		return cblog.FatalLevel
	default:
		return cblog.InfoLevel
	}
}

// loadArgoConfig loads ArgoCD CLI configuration (matches TypeScript app-orchestrator.ts)
func loadArgoConfig(overridePath string) (*model.Server, error) {
	cfg, err := readArgoCLIConfig(overridePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read CLI config: %w", err)
	}

	if isPortForward, pfErr := cfg.IsPortForwardMode(); pfErr == nil && isPortForward {
		token, tokenErr := cfg.GetCurrentToken()
		if tokenErr != nil {
			return nil, fmt.Errorf("port-forward mode requires authentication: %w", tokenErr)
		}
		return nil, &PortForwardModeError{Token: token}
	}

	server, err := cfg.ToServerConfig()
	if err != nil {
		return nil, argoServerConfigError(cfg, err)
	}

	return server, nil
}

func readArgoCLIConfig(overridePath string) (*config.ArgoCLIConfig, error) {
	if overridePath != "" {
		return config.ReadCLIConfigFromPath(overridePath)
	}
	// Still respect ARGOCD_CONFIG environment variable via ReadCLIConfig()
	return config.ReadCLIConfig()
}

func argoServerConfigError(cfg *config.ArgoCLIConfig, err error) error {
	if isCore, coreErr := cfg.IsCurrentServerCore(); coreErr == nil && isCore {
		if strings.Contains(err.Error(), "auth token") || strings.Contains(err.Error(), "no token") {
			return &CoreModeError{}
		}
	}
	return fmt.Errorf("failed to parse server config: %w", err)
}

// createFileStatusHandler creates a status handler that logs to file
func createFileStatusHandler() services.StatusChangeHandler {
	return func(msg services.StatusMessage) {
		logger := cblog.With("component", "status")
		switch msg.Level {
		case services.StatusLevelError:
			logger.Error(msg.Message)
		case services.StatusLevelWarn:
			logger.Warn(msg.Message)
		case services.StatusLevelInfo:
			logger.Info(msg.Message)
		case services.StatusLevelDebug:
			logger.Debug(msg.Message)
		}
	}
}

// setupTLSTrust configures TLS trust using the trust package
func setupTLSTrust(cfg TLSConfig) {
	if noCustomTLSTrust(cfg) {
		return
	}

	opts := trust.Options{
		CACertFile:     cfg.CACertFile,
		CACertDir:      cfg.CACertDir,
		ClientCertFile: cfg.ClientCertFile,
		ClientKeyFile:  cfg.ClientKeyFile,
		Timeout:        30 * time.Second,
		MinTLS:         tls.VersionTLS12,
	}

	pool := loadTLSTrustPool(opts)
	clientCert := loadTLSClientCertificate(cfg)

	httpClient, _ := trust.NewHTTP(pool, clientCert, opts.MinTLS, opts.Timeout)
	api.SetHTTPClient(httpClient)

	logTLSTrustSources(cfg, clientCert)
}

func noCustomTLSTrust(cfg TLSConfig) bool {
	return cfg.CACertFile == "" && cfg.CACertDir == "" && cfg.ClientCertFile == "" && cfg.ClientKeyFile == "" &&
		os.Getenv("SSL_CERT_FILE") == "" && os.Getenv("SSL_CERT_DIR") == ""
}

func loadTLSTrustPool(opts trust.Options) *x509.CertPool {
	pool, err := trust.LoadPool(opts)
	if err != nil {
		cblog.With("component", "tls").Error("Failed to load certificate pool", "err", err)
		// Print hint in the same line to avoid race with PTY readers in CI
		fmt.Fprintf(os.Stderr, "TLS configuration failed: %v. Hint: Use --ca-cert or --ca-path to add trusted CAs, or install your CA in the OS trust store\n", err)
		os.Exit(1)
	}
	return pool
}

func loadTLSClientCertificate(cfg TLSConfig) *tls.Certificate {
	var clientCert *tls.Certificate

	if cfg.ClientCertFile != "" && cfg.ClientKeyFile != "" {
		cblog.With("component", "tls").Info("Loading client certificate for mutual TLS authentication",
			"cert", cfg.ClientCertFile, "key", cfg.ClientKeyFile)
		var err error
		clientCert, err = trust.LoadClientCertificate(cfg.ClientCertFile, cfg.ClientKeyFile)
		if err != nil {
			cblog.With("component", "tls").Error("Failed to load client certificate", "err", err)
			// Include hint inline to avoid PTY read races
			fmt.Fprintf(os.Stderr, "Client certificate configuration failed: %v. Hint: Ensure --client-cert and --client-cert-key point to valid certificate files\n", err)
			os.Exit(1)
		}
		cblog.With("component", "tls").Info("Client certificate loaded successfully")
	} else if cfg.ClientCertFile != "" || cfg.ClientKeyFile != "" {
		cblog.With("component", "tls").Warn("Incomplete client certificate configuration - both --client-cert and --client-cert-key are required")
		fmt.Fprintf(os.Stderr, "Warning: Both --client-cert and --client-cert-key must be provided for client certificate authentication\n")
	}
	return clientCert
}

func logTLSTrustSources(cfg TLSConfig, clientCert *tls.Certificate) {
	var certSources []string
	if cfg.CACertFile != "" {
		certSources = append(certSources, "1 file")
	}
	if cfg.CACertDir != "" {
		certSources = append(certSources, "dir certs")
	}

	sourceStr := "system roots"
	if len(certSources) > 0 {
		sourceStr += " + " + strings.Join(certSources, " + ")
	}

	var authMethod string
	if clientCert != nil {
		authMethod = " + client cert auth"
	}

	cblog.With("component", "tls").Info("TLS trust configured", "sources", sourceStr+authMethod)
}
