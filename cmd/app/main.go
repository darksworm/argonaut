package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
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

type CoreModeError struct{}

func (e *CoreModeError) Error() string {
	return "ArgoCD is running in core mode"
}

type PortForwardModeError struct {
	Token string
}

func (e *PortForwardModeError) Error() string {
	return "ArgoCD is configured for port-forward mode"
}

var appVersion = "dev"

const logFileEnvVar = "ARGONAUT_LOG_FILE"

var (
	helpTitleColor     = lipgloss.Color("14")
	helpSectionColor   = lipgloss.Color("11")
	helpHighlightColor = lipgloss.Color("10")
	helpTextColor      = lipgloss.Color("15")
	helpDimColor       = lipgloss.Color("8")
	helpUrlColor       = lipgloss.Color("12")
)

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
	api.SetExtraHeaders(flags.headers.httpHeader())
	startup := loadStartupConfig()
	m := newStartupModel(startup, flags.theme)
	m.login.clientCert = flags.clientCertFiles()
	m.login.headers = flags.headers

	cblog.With("component", "app").Info("Loading Argo CD config…")
	m.storeStartupArgoContexts(flags.cfgPath)

	pfManager := m.connectStartupServer(flags.cfgPath, startup.cfg)
	if pfManager != nil {
		defer pfManager.Stop()
	}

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
	headers     headerFlags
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
	fs.StringVar(&flags.caCert, "cacert", "", "Path to CA certificate bundle (alias)")
	fs.StringVar(&flags.caPath, "capath", "", "Directory containing CA certificates (alias)")
	fs.StringVar(&flags.clientCert, "client-cert", "", "Path to client certificate file (PEM format)")
	fs.StringVar(&flags.clientKey, "client-cert-key", "", "Path to client certificate private key file (PEM format)")
	fs.StringVar(&flags.theme, "theme", "", fmt.Sprintf("UI theme preset (%s)", strings.Join(theme.Names(), ", ")))
	fs.Var(&flags.headers, "header", "Extra HTTP header for every Argo CD request, as 'Name: value' (repeatable)")
	return fs
}

type headerFlags []string

func (h *headerFlags) String() string {
	return strings.Join(*h, ", ")
}

func (h *headerFlags) Set(raw string) error {
	name, value, err := api.ParseHeader(raw)
	if err != nil {
		return err
	}
	*h = append(*h, name+":"+value)
	return nil
}

func (h headerFlags) httpHeader() http.Header {
	if len(h) == 0 {
		return nil
	}
	header := http.Header{}
	for _, raw := range h {
		name, value, _ := api.ParseHeader(raw)
		header.Add(name, value)
	}
	return header
}

func (h headerFlags) argocdArgs() []string {
	args := make([]string, 0, 2*len(h))
	for _, raw := range h {
		args = append(args, "--header", raw)
	}
	return args
}

func (f *startupFlags) tlsConfig() TLSConfig {
	return TLSConfig{
		CACertFile:     f.caCert,
		CACertDir:      f.caPath,
		ClientCertFile: f.clientCert,
		ClientKeyFile:  f.clientKey,
	}
}

func (f *startupFlags) clientCertFiles() clientCertFiles {
	return clientCertFiles{cert: f.clientCert, key: f.clientKey}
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
	m.state.Server = nil
	return nil
}

func (m *Model) startStartupPortForward(pfErr *PortForwardModeError, argonautConfig *config.ArgonautConfig) *portforward.Manager {
	cblog.With("component", "app").Info("Port-forward mode detected, starting kubectl port-forward")
	requireStartupKubectl()

	namespace := argonautConfig.GetPortForwardNamespace()
	m.login.tunnelKubeContext = startupKubeContext()
	pfManager := newStartupPortForwardManager(namespace, m.login.tunnelKubeContext)
	localPort := establishStartupPortForward(pfManager, namespace)

	cblog.With("component", "app").Info("Port-forward established", "localPort", localPort, "namespace", namespace)

	m.state.Server = &model.Server{
		BaseURL:  fmt.Sprintf("http://127.0.0.1:%d", localPort),
		Token:    pfErr.Token,
		Insecure: true,
	}
	m.login.tunnelURL = m.state.Server.BaseURL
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

func startupKubeContext() string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return portforward.CurrentKubeContext(ctx)
}

func newStartupPortForwardManager(namespace, kubeContext string) *portforward.Manager {
	return portforward.NewManager(portforward.Options{
		Namespace:   namespace,
		KubeContext: kubeContext,
		OnDisconnect: func(pfDisconnectErr error) {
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

	m.SetProgram(p)

	final, err := p.Run()
	stopBrowserLoginOf(final)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error running program: %v\n", err)
		os.Exit(1)
	}
}

func setupLogging() {
	f, err := os.CreateTemp("", "a9s-*.log")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create temp log file: %v\n", err)
		return
	}
	_ = os.Setenv(logFileEnvVar, f.Name())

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

func loadArgoConfig(overridePath string) (*model.Server, error) {
	cfg, err := readArgoCLIConfig(overridePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read CLI config: %w", err)
	}

	token := cfg.TokenForContext(cfg.CurrentContext)
	if isPortForward, pfErr := cfg.IsPortForwardMode(); pfErr == nil && isPortForward {
		return nil, &PortForwardModeError{Token: token}
	}
	if isCore, coreErr := cfg.IsCurrentServerCore(); coreErr == nil && isCore && token == "" {
		return nil, &CoreModeError{}
	}

	server, err := cfg.ToServerConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to parse server config: %w", err)
	}

	return server, nil
}

func readArgoCLIConfig(overridePath string) (*config.ArgoCLIConfig, error) {
	if overridePath != "" {
		return config.ReadCLIConfigFromPath(overridePath)
	}
	return config.ReadCLIConfig()
}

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
