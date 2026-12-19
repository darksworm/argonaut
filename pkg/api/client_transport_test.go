package api

import (
	"crypto/tls"
	"net/http"
	"testing"
	"time"

	"github.com/darksworm/argonaut/pkg/model"
)

func useSharedHTTPClient(t *testing.T, client *http.Client) {
	t.Helper()
	old := customHTTPClient
	SetHTTPClient(client)
	t.Cleanup(func() { SetHTTPClient(old) })
}

func TestNewClient_InsecureServerWithSharedClient_LeavesSharedClientUntouched(t *testing.T) {
	sharedTLS := &tls.Config{ServerName: "shared"}
	sharedTransport := &http.Transport{TLSClientConfig: sharedTLS}
	shared := &http.Client{Transport: sharedTransport}
	useSharedHTTPClient(t, shared)

	NewClient(&model.Server{BaseURL: "https://argo.example", Insecure: true})

	if shared.Transport != sharedTransport {
		t.Error("the shared client's transport was replaced")
	}
	if sharedTransport.TLSClientConfig != sharedTLS {
		t.Error("the shared transport's TLS config was replaced")
	}
	if sharedTLS.InsecureSkipVerify {
		t.Error("the shared TLS config was made insecure")
	}
}

func TestDefaultRequestTransport_TLSHandshakeAllowsSlowCertificateValidation(t *testing.T) {
	transport := newDefaultRequestClient(&model.Server{}).Transport.(*http.Transport)

	if transport.TLSHandshakeTimeout < 10*time.Second {
		t.Errorf("TLSHandshakeTimeout = %v, want at least 10s", transport.TLSHandshakeTimeout)
	}
}

func TestDefaultRequestTransport_ResponseHeaderTimeoutMatchesTLSHandshake(t *testing.T) {
	transport := newDefaultRequestClient(&model.Server{}).Transport.(*http.Transport)

	if transport.ResponseHeaderTimeout != transport.TLSHandshakeTimeout {
		t.Errorf("ResponseHeaderTimeout = %v, TLSHandshakeTimeout = %v, want equal", transport.ResponseHeaderTimeout, transport.TLSHandshakeTimeout)
	}
}

func TestDefaultRequestClient_HasNoTimeoutSoTheCallerContextDecides(t *testing.T) {
	if timeout := newDefaultRequestClient(&model.Server{}).Timeout; timeout != 0 {
		t.Errorf("Timeout = %v, want 0", timeout)
	}
}

func TestStreamClient_HasNoResponseHeaderTimeoutBecauseArgoCDHoldsHeadersUntilFirstEvent(t *testing.T) {
	t.Run("default", func(t *testing.T) {
		useSharedHTTPClient(t, nil)
		client := NewClient(&model.Server{BaseURL: "https://argo.example"})
		if got := client.streamHTTPClient.Transport.(*http.Transport).ResponseHeaderTimeout; got != 0 {
			t.Errorf("ResponseHeaderTimeout = %v, want 0", got)
		}
	})
	t.Run("shared client", func(t *testing.T) {
		useSharedHTTPClient(t, &http.Client{Transport: &http.Transport{ResponseHeaderTimeout: 7 * time.Second}})
		client := NewClient(&model.Server{BaseURL: "https://argo.example"})
		if got := client.streamHTTPClient.Transport.(*http.Transport).ResponseHeaderTimeout; got != 0 {
			t.Errorf("ResponseHeaderTimeout = %v, want 0", got)
		}
	})
}

func TestStreamClient_OfSharedClient_UsesItsTLSConfig(t *testing.T) {
	useSharedHTTPClient(t, &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{ServerName: "custom"}}})

	client := NewClient(&model.Server{BaseURL: "https://argo.example"})

	tlsConfig := client.streamHTTPClient.Transport.(*http.Transport).TLSClientConfig
	if tlsConfig == nil || tlsConfig.ServerName != "custom" {
		t.Errorf("stream TLS config = %+v, want the shared client's", tlsConfig)
	}
}
