package api

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	appcontext "github.com/darksworm/argonaut/pkg/context"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/trust"
)

type dialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

func dialServerAnsweringAfter(delay time.Duration) dialFunc {
	return func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		go func() {
			defer server.Close()
			if _, err := http.ReadRequest(bufio.NewReader(server)); err != nil {
				return
			}
			waitUntilTheClientHangsUpOr(delay, server)
			_, _ = io.WriteString(server, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\n{}")
		}()
		return client, nil
	}
}

func waitUntilTheClientHangsUpOr(delay time.Duration, server net.Conn) {
	_ = server.SetReadDeadline(time.Now().Add(delay))
	_, _ = io.Copy(io.Discard, server)
}

func setRequestTimeout(t *testing.T, timeout time.Duration) {
	t.Helper()
	old := appcontext.DefaultTimeouts
	appcontext.SetRequestTimeout(timeout)
	t.Cleanup(func() { appcontext.DefaultTimeouts = old })
}

func clientDialling(dial dialFunc) *Client {
	return clientDiallingTo("http://argo.example", dial)
}

func clientDiallingTo(baseURL string, dial dialFunc) *Client {
	client := NewClient(&model.Server{BaseURL: baseURL, Token: "t"})
	client.httpClient.Transport.(*http.Transport).DialContext = dial
	return client
}

func postWithConfiguredTimeout(client *Client) error {
	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	defer cancel()
	_, err := client.Post(ctx, "/api/v1/applications/demo/sync", nil)
	return err
}

func onEachTransport(t *testing.T, test func(t *testing.T)) {
	t.Helper()
	trusted, _ := trust.NewHTTP(nil, nil, tls.VersionTLS12, 0)
	for name, shared := range map[string]*http.Client{"default transport": nil, "transport with custom TLS trust": trusted} {
		t.Run(name, func(t *testing.T) {
			useSharedHTTPClient(t, shared)
			synctest.Test(t, test)
		})
	}
}

func TestRequest_AnswerAfterTenSecondsSucceedsWithinTheConfiguredTimeout(t *testing.T) {
	setRequestTimeout(t, 30*time.Second)
	onEachTransport(t, func(t *testing.T) {
		client := clientDialling(dialServerAnsweringAfter(29 * time.Second))
		if err := postWithConfiguredTimeout(client); err != nil {
			t.Errorf("an answer after 29s failed with request_timeout 30s: %v", err)
		}
	})
}

func dialServerThatNeverAnswers() dialFunc {
	return func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		go func() {
			defer server.Close()
			_, _ = io.Copy(io.Discard, server)
		}()
		return client, nil
	}
}

type timeoutFailure struct {
	code  string
	after time.Duration
}

func expectTimeout(t *testing.T, client *Client, want timeoutFailure) {
	t.Helper()
	start := time.Now()
	err := postWithConfiguredTimeout(client)
	if took := time.Since(start); took != want.after {
		t.Errorf("gave up after %v, want %v", took, want.after)
	}
	var argoErr *apperrors.ArgonautError
	if !errors.As(err, &argoErr) || argoErr.Code != want.code {
		t.Fatalf("err = %v, want code %s", err, want.code)
	}
	if !strings.Contains(argoErr.Message, "timed out after "+want.after.String()) || argoErr.Context["timeout"] != want.after.String() {
		t.Errorf("message %q with timeout %v, want both to name %v", argoErr.Message, argoErr.Context["timeout"], want.after)
	}
}

func TestRequest_ServerThatNeverAnswersEndsAtTheConfiguredTimeout(t *testing.T) {
	for _, configured := range []time.Duration{1500 * time.Millisecond, 30 * time.Second} {
		t.Run(configured.String(), func(t *testing.T) {
			setRequestTimeout(t, configured)
			onEachTransport(t, func(t *testing.T) {
				expectTimeout(t, clientDialling(dialServerThatNeverAnswers()), timeoutFailure{"REQUEST_TIMEOUT", configured})
			})
		})
	}
}

func TestRequest_TLSHandshakeThatNeverEndsStopsAfterTenSecondsAndSaysSo(t *testing.T) {
	setRequestTimeout(t, 30*time.Second)
	onEachTransport(t, func(t *testing.T) {
		client := clientDiallingTo("https://argo.example", dialServerThatNeverAnswers())
		expectTimeout(t, client, timeoutFailure{"NETWORK_TIMEOUT", 10 * time.Second})
	})
}

func dialThatTimesOutAfter(limit time.Duration) dialFunc {
	return func(context.Context, string, string) (net.Conn, error) {
		time.Sleep(limit)
		return nil, os.ErrDeadlineExceeded
	}
}

func TestRequest_ConnectionThatTimesOutNamesTheTimeItTook(t *testing.T) {
	setRequestTimeout(t, 30*time.Second)
	for _, limit := range []time.Duration{400 * time.Millisecond, 5 * time.Second} {
		t.Run(limit.String(), func(t *testing.T) {
			onEachTransport(t, func(t *testing.T) {
				expectTimeout(t, clientDialling(dialThatTimesOutAfter(limit)), timeoutFailure{"NETWORK_TIMEOUT", limit})
			})
		})
	}
}
