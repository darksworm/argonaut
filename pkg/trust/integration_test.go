package trust

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func createTestCertificateAndKey(caCert *x509.Certificate, caKey *rsa.PrivateKey, hosts []string) (tls.Certificate, error) {
	serverKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return tls.Certificate{}, err
	}

	template := x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject: pkix.Name{
			Organization:  []string{"Test Server"},
			Country:       []string{"US"},
			Province:      []string{""},
			Locality:      []string{"Test"},
			StreetAddress: []string{""},
			PostalCode:    []string{""},
		},
		NotBefore:   time.Now(),
		NotAfter:    time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:    x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
		DNSNames:    hosts,
	}

	certDER, err := x509.CreateCertificate(rand.Reader, &template, caCert, &serverKey.PublicKey, caKey)
	if err != nil {
		return tls.Certificate{}, err
	}

	cert := tls.Certificate{
		Certificate: [][]byte{certDER},
		PrivateKey:  serverKey,
	}

	return cert, nil
}

func TestIntegration_HTTPSServerWithCustomCA(t *testing.T) {
	caCert, caKey, caPEM, err := testCA()
	if err != nil {
		t.Fatalf("Failed to create test CA: %v", err)
	}

	serverCert, err := createTestCertificateAndKey(caCert, caKey, []string{"localhost", "127.0.0.1"})
	if err != nil {
		t.Fatalf("Failed to create server certificate: %v", err)
	}

	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"message": "Hello from HTTPS server"}`)
	}))

	server.TLS = &tls.Config{
		Certificates: []tls.Certificate{serverCert},
	}
	server.StartTLS()
	defer server.Close()

	t.Run("FailsWithoutCA", func(t *testing.T) {
		opts := Options{
			Timeout: 5 * time.Second,
			MinTLS:  tls.VersionTLS12,
		}

		pool, err := LoadPool(opts)
		if err != nil {
			t.Skipf("Cannot create pool without system certs: %v", err)
		}

		client, _ := NewHTTP(pool, nil, opts.MinTLS, opts.Timeout)

		resp, err := client.Get(server.URL)
		if err == nil {
			resp.Body.Close()
			t.Fatal("Expected TLS verification to fail, but request succeeded")
		}

		if !isTLSError(err) {
			t.Errorf("Expected TLS verification error, got: %v", err)
		}
	})

	t.Run("SucceedsWithCA", func(t *testing.T) {
		tmpFile, err := os.CreateTemp("", "test-ca-*.pem")
		if err != nil {
			t.Fatalf("Failed to create temp file: %v", err)
		}
		defer os.Remove(tmpFile.Name())

		if _, err := tmpFile.Write(caPEM); err != nil {
			t.Fatalf("Failed to write CA cert: %v", err)
		}
		tmpFile.Close()

		opts := Options{
			CACertFile: tmpFile.Name(),
			Timeout:    5 * time.Second,
			MinTLS:     tls.VersionTLS12,
		}

		pool, err := LoadPool(opts)
		if err != nil {
			t.Fatalf("Failed to load pool: %v", err)
		}

		client, _ := NewHTTP(pool, nil, opts.MinTLS, opts.Timeout)

		resp, err := client.Get(server.URL)
		if err != nil {
			t.Fatalf("Expected request to succeed with CA, got error: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != 200 {
			t.Errorf("Expected status 200, got %d", resp.StatusCode)
		}
	})

	t.Run("SucceedsWithEnvVar", func(t *testing.T) {
		tmpFile, err := os.CreateTemp("", "test-ca-env-*.pem")
		if err != nil {
			t.Fatalf("Failed to create temp file: %v", err)
		}
		defer os.Remove(tmpFile.Name())

		if _, err := tmpFile.Write(caPEM); err != nil {
			t.Fatalf("Failed to write CA cert: %v", err)
		}
		tmpFile.Close()

		oldEnv := os.Getenv("SSL_CERT_FILE")
		defer os.Setenv("SSL_CERT_FILE", oldEnv)
		os.Setenv("SSL_CERT_FILE", tmpFile.Name())

		opts := Options{
			Timeout: 5 * time.Second,
			MinTLS:  tls.VersionTLS12,
		}

		pool, err := LoadPool(opts)
		if err != nil {
			t.Fatalf("Failed to load pool: %v", err)
		}

		client, _ := NewHTTP(pool, nil, opts.MinTLS, opts.Timeout)

		resp, err := client.Get(server.URL)
		if err != nil {
			t.Fatalf("Expected request to succeed with env var, got error: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != 200 {
			t.Errorf("Expected status 200, got %d", resp.StatusCode)
		}
	})
}

func TestIntegration_OAuth2Context(t *testing.T) {
	caCert, caKey, caPEM, err := testCA()
	if err != nil {
		t.Fatalf("Failed to create test CA: %v", err)
	}

	serverCert, err := createTestCertificateAndKey(caCert, caKey, []string{"localhost", "127.0.0.1"})
	if err != nil {
		t.Fatalf("Failed to create server certificate: %v", err)
	}

	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/userinfo" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"sub": "test-user", "name": "Test User"}`)
			return
		}
		if r.URL.Path == "/token" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"access_token": "test-token", "token_type": "Bearer"}`)
			return
		}
		w.WriteHeader(404)
	}))

	server.TLS = &tls.Config{
		Certificates: []tls.Certificate{serverCert},
	}
	server.StartTLS()
	defer server.Close()

	tmpFile, err := os.CreateTemp("", "test-oauth-ca-*.pem")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(tmpFile.Name())

	if _, err := tmpFile.Write(caPEM); err != nil {
		t.Fatalf("Failed to write CA cert: %v", err)
	}
	tmpFile.Close()

	opts := Options{
		CACertFile: tmpFile.Name(),
		Timeout:    5 * time.Second,
		MinTLS:     tls.VersionTLS12,
	}

	pool, err := LoadPool(opts)
	if err != nil {
		t.Fatalf("Failed to load pool: %v", err)
	}

	client, ctx := NewHTTP(pool, nil, opts.MinTLS, opts.Timeout)

	t.Run("ContextContainsHTTPClient", func(t *testing.T) {
		req, err := http.NewRequestWithContext(ctx, "GET", server.URL+"/userinfo", nil)
		if err != nil {
			t.Fatalf("Failed to create request: %v", err)
		}

		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("Request failed: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != 200 {
			t.Errorf("Expected status 200, got %d", resp.StatusCode)
		}
	})

	t.Run("OAuth2LibrarySimulation", func(t *testing.T) {
		contextClient, ok := ctx.Value(oauth2.HTTPClient).(*http.Client)
		if !ok {
			t.Fatal("Context should contain oauth2.HTTPClient")
		}

		if contextClient != client {
			t.Error("Context HTTP client should be the same as returned client")
		}

		resp, err := contextClient.Get(server.URL + "/token")
		if err != nil {
			t.Fatalf("OAuth2-style request failed: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != 200 {
			t.Errorf("Expected status 200, got %d", resp.StatusCode)
		}
	})
}

func isTLSError(err error) bool {
	if err == nil {
		return false
	}

	errStr := err.Error()
	return containsAny(errStr,
		"certificate verify failed",
		"certificate signed by unknown authority",
		"certificate is not trusted",
		"x509: certificate",
		"tls: bad certificate",
		"tls: handshake failure",
		"tls: failed to verify certificate",
	)
}

func containsAny(s string, substrs ...string) bool {
	for _, substr := range substrs {
		if strings.Contains(s, substr) {
			return true
		}
	}
	return false
}
