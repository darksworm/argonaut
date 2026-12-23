package trust

import (
	"context"
	"errors"
	"net"
	"net/http"
	"testing"
	"testing/synctest"
	"time"
)

func l4UseHangingResolver(t *testing.T) (release func()) {
	t.Helper()
	released := make(chan struct{})
	previous := net.DefaultResolver
	net.DefaultResolver = &net.Resolver{
		PreferGo: true,
		Dial: func(context.Context, string, string) (net.Conn, error) {
			<-released
			return nil, errors.New("released")
		},
	}
	return func() {
		close(released)
		synctest.Wait()
		net.DefaultResolver = previous
	}
}

func l4LoadResolverConfigOutsideTheBubble(t *testing.T) {
	t.Helper()
	refuse := func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("refused") }
	resolver := &net.Resolver{PreferGo: true, Dial: refuse}
	if _, err := resolver.LookupHost(t.Context(), "argocd.invalid."); err == nil {
		t.Fatal("setup: the lookup should fail")
	}
}

func TestL4_ConnectingGivesUpAfterFiveSeconds(t *testing.T) {
	l4LoadResolverConfigOutsideTheBubble(t)
	synctest.Test(t, func(t *testing.T) {
		release := l4UseHangingResolver(t)
		defer release()
		client, _ := NewHTTP(nil, nil, 0, 0)
		start := time.Now()
		_, err := client.Transport.(*http.Transport).DialContext(t.Context(), "tcp", "argocd.invalid.:443")
		if err == nil {
			t.Fatal("dialling a host that never resolves succeeded")
		}
		if took := time.Since(start); took != 5*time.Second {
			t.Errorf("gave up after %v, want 5s", took)
		}
	})
}
