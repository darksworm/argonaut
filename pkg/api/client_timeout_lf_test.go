package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	appcontext "github.com/darksworm/argonaut/pkg/context"
	"github.com/darksworm/argonaut/pkg/model"
)

type lfTimedOutTransport struct{}

func (lfTimedOutTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, context.DeadlineExceeded
}

func TestLF_ATimeoutErrorNamesTheConfiguredTimeoutNotTheTimeLeft(t *testing.T) {
	noTimeLeft, cancelParent := context.WithDeadline(context.Background(), time.Unix(0, 0))
	defer cancelParent()
	configured := appcontext.DefaultTimeouts.API + 35*time.Second
	ctx, cancel := appcontext.WithMinAPITimeout(noTimeLeft, configured)
	defer cancel()
	client := NewClient(&model.Server{BaseURL: "https://argo.example", Token: "t"})
	client.httpClient.Transport = lfTimedOutTransport{}

	_, err := client.Post(ctx, "/api/v1/applications", nil)

	if want := "timed out after " + configured.String(); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error = %v, want it to say %q", err, want)
	}
}
