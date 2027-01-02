package apiclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicURL_FallbackNeverShowsTheLogin(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, base, want string }{
		{"plain", "https://panel.example.com/", "https://panel.example.com"},
		{"path kept", "https://panel.example.com/lr/", "https://panel.example.com/lr"},
		{"no scheme", "localhost:8080", "localhost:8080"},
		{"user and password", "https://ada:pw@panel.example.com:8443/lr/", "https://panel.example.com:8443/lr"},
		{"token as user", "https://tok@panel.example.com", "https://panel.example.com"},
		{"login without scheme", "ada:pw@panel.example.com", ""},
		{"unreadable", "https://ada:p%zz@panel.example.com", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := NewClient(tc.base, "").PublicURL(context.Background()); got != tc.want {
				t.Errorf("PublicURL() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPublicURL_ServerErrorFallsBackWithoutTheLogin(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(srv.Close)
	base := strings.Replace(srv.URL, "http://", "http://ada:pw@", 1)
	if got := NewClient(base, "t").PublicURL(context.Background()); got != srv.URL {
		t.Errorf("PublicURL() = %q, want %q", got, srv.URL)
	}
}
