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

type Options struct {
	CACertFile     string
	CACertDir      string
	ClientCertFile string
	ClientKeyFile  string
	Timeout        time.Duration
	MinTLS         uint16
}

func LoadPool(opts Options) (*x509.CertPool, error) {
	pool := systemPool()

	if f := first(opts.CACertFile, os.Getenv("SSL_CERT_FILE")); f != "" {
		if err := addCertFile(pool, f); err != nil {
			return nil, err
		}
	}

	if d := first(opts.CACertDir, os.Getenv("SSL_CERT_DIR")); d != "" {
		if err := addCertDirs(pool, d, opts); err != nil {
			return nil, err
		}
	}

	return pool, nil
}

func systemPool() *x509.CertPool {
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	if pool == nil {
		pool = x509.NewCertPool()
	}
	return pool
}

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

func NewHTTP(pool *x509.CertPool, clientCert *tls.Certificate, minTLS uint16, timeout time.Duration) (*http.Client, context.Context) {
	tr := newTransport(newTLSConfig(pool, clientCert, minTLS))

	hc := &http.Client{
		Transport: tr,
	}

	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, hc)

	return hc, ctx
}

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

func newTransport(tlsConfig *tls.Config) *http.Transport {
	return &http.Transport{
		TLSClientConfig: tlsConfig,
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		IdleConnTimeout:       30 * time.Second,
		MaxIdleConns:          10,
		MaxIdleConnsPerHost:   2,
	}
}

func first(vs ...string) string {
	for _, v := range vs {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func hasSuffix(s string, suff ...string) bool {
	s = strings.ToLower(s)
	for _, x := range suff {
		if strings.HasSuffix(s, x) {
			return true
		}
	}
	return false
}
