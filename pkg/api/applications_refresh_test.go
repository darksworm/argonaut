package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func TestRefreshApplication_HardOrNormal_SetsRefreshQuery(t *testing.T) {
	cases := []struct {
		name string
		opts *RefreshOptions
		want string
	}{
		{"normal", nil, "true"},
		{"hard", &RefreshOptions{Hard: true}, "hard"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = r.URL.Query().Get("refresh")
				w.Write([]byte("{}"))
			}))
			defer server.Close()
			svc := NewApplicationService(&model.Server{BaseURL: server.URL, Token: "t"})

			if err := svc.RefreshApplication(context.Background(), "demo", tc.opts); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("refresh = %q, want %q", got, tc.want)
			}
		})
	}
}
