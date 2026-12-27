package apiclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestReplayFlag(t *testing.T) {
	cases := []struct {
		name   string
		header string
		status int
		want   bool
	}{
		{"replayed", "true", http.StatusOK, true},
		{"fresh", "", http.StatusOK, false},
		{"replayed error", "true", http.StatusConflict, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tc.header != "" {
					w.Header().Set("Idempotent-Replayed", tc.header)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{}`))
			}))
			defer srv.Close()
			var replayed bool
			_, err := NewClient(srv.URL, "t").PromoteApp(WithReplayFlag(context.Background(), &replayed), "web", PromoteAppRequest{To: "env_b"})
			if (err != nil) != (tc.status != http.StatusOK) {
				t.Fatalf("err = %v", err)
			}
			if replayed != tc.want {
				t.Errorf("replayed = %v, want %v", replayed, tc.want)
			}
		})
	}
}
