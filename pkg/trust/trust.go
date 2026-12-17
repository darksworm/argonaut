package trust

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/oauth2"
)

// Options configures certificate loading and HTTP client behavior
type Options struct {
	CACertFile     string        // Path to PEM bundle file
	CACertDir      string        // Directory containing *.pem or *.crt files
	ClientCertFile string        // Path to client certificate file
	ClientKeyFile  string        // Path to client certificate private key file
	Timeout        time.Duration // HTTP client timeout
	MinTLS         uint16        // Minimum TLS version
}

// LoadPool creates a certificate pool with system roots plus optional extras
func LoadPool(opts Options) (*x509.CertPool, error) {
	pool := systemPool()

	// Add certificates from file (--ca-cert or SSL_CERT_FILE)
	if f := first(opts.CACertFile, os.Getenv("SSL_CERT_FILE")); f != "" {
		if err := addCertFile(pool, f); err != nil {
			return nil, err
		}
	}

	// Add certificates from directory (--ca-path or SSL_CERT_DIR)
	if d := first(opts.CACertDir, os.Getenv("SSL_CERT_DIR")); d != "" {
		if err := addCertDirs(pool, d, opts); err != nil {
			return nil, err
		}
	}

	// Note: We don't verify pool has subjects here because:
	// 1. On some systems (Windows without CGO), system pool may be empty but still functional
	// 2. User may be providing all certs via flags/env vars
	// 3. Better to let TLS handshake fail with specific error than fail early

	return pool, nil
}

// systemPool returns a copy of the system certificate pool, or an empty pool
// when the system pool cannot be loaded.
func systemPool() *x509.CertPool {
	pool, err := x509.SystemCertPool()
	if err != nil {
		// On some systems (Windows without CGO), SystemCertPool may fail
		pool = x509.NewCertPool()
	}
	if pool == nil {
		pool = x509.NewCertPool()
	}
	return pool
}

// addCertFile adds the certificates of one PEM file to pool.
func addCertFile(pool *x509.CertPool, path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read CA cert file %s: %w", path, err)
	}
	if ok := pool.AppendCertsFromPEM(b); !ok {
		return fmt.Errorf("no valid certificates found in %s", path)
	}
	return nil
}

// addCertDirs adds the certificates of every directory in a colon-separated
// list (OpenSSL standard). A missing directory is skipped, except when it is
// the only one and came from the flag rather than the environment.
func addCertDirs(pool *x509.CertPool, list string, opts Options) error {
	dirs := strings.Split(list, ":")
	missingIsError := opts.CACertDir != "" && len(dirs) == 1

	for _, dir := range dirs {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}

		_, err := os.Stat(dir)
		if os.IsNotExist(err) && missingIsError {
			return fmt.Errorf("failed to load certificates from directory %s: %w", dir, err)
		}
		if os.IsNotExist(err) {
			continue
		}

		if walkErr := addCertDir(pool, dir); walkErr != nil {
			return fmt.Errorf("failed to load certificates from directory %s: %w", dir, walkErr)
		}
	}
	return nil
}

// addCertDir adds every *.pem and *.crt file below dir, case-insensitively.
func addCertDir(pool *x509.CertPool, dir string) error {
	return filepath.WalkDir(dir, func(p string, e fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if e.IsDir() {
			return nil
		}
		if !hasSuffix(p, ".pem", ".crt") {
			return nil
		}
		return addCertFile(pool, p)
	})
}

// LoadClientCertificate loads a client certificate and private key for mutual TLS authentication
func LoadClientCertificate(certFile, keyFile string) (*tls.Certificate, error) {
	if certFile == "" || keyFile == "" {
		return nil, nil
	}

	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("failed to load client certificate: %w", err)
	}

	return &cert, nil
}

// NewHTTP creates an HTTP client with the given certificate pool, client cert, and TLS settings
// The timeout parameter is ignored - timeouts should be controlled per-request via context
func NewHTTP(pool *x509.CertPool, clientCert *tls.Certificate, minTLS uint16, timeout time.Duration) (*http.Client, context.Context) {
	tr := newTransport(newTLSConfig(pool, clientCert, minTLS))

	// Create HTTP client WITHOUT a default timeout
	// Timeouts should be controlled per-request via context to avoid breaking streaming connections
	hc := &http.Client{
		Transport: tr,
		// No timeout here - we use context timeouts for request-specific timing
	}

	// Create context with HTTP client for oauth2 compatibility
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, hc)

	return hc, ctx
}

// newTLSConfig creates the TLS config with the CA pool and optional client certificate.
func newTLSConfig(pool *x509.CertPool, clientCert *tls.Certificate, minTLS uint16) *tls.Config {
	tlsConfig := &tls.Config{
		RootCAs:    pool,
		MinVersion: minTLS,
	}
	if clientCert != nil {
		tlsConfig.Certificates = []tls.Certificate{*clientCert}
	}
	return tlsConfig
}

// newTransport creates a transport with the TLS configuration and reasonable connection timeouts.
func newTransport(tlsConfig *tls.Config) *http.Transport {
	return &http.Transport{
		TLSClientConfig: tlsConfig,
		// Connection establishment timeout - should be fast
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		// Keep connections alive for efficiency
		IdleConnTimeout:     30 * time.Second,
		MaxIdleConns:        10,
		MaxIdleConnsPerHost: 2,
	}
}

// first returns the first non-empty, non-whitespace string
func first(vs ...string) string {
	for _, v := range vs {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// hasSuffix checks if string has any of the given suffixes (case insensitive)
func hasSuffix(s string, suff ...string) bool {
	s = strings.ToLower(s)
	for _, x := range suff {
		if strings.HasSuffix(s, x) {
			return true
		}
	}
	return false
}
