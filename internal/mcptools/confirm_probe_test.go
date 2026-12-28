package mcptools

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestTokenRequiresConfirm(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    string
		want    bool
		wantErr bool
	}{
		{"required", http.StatusOK, `{"confirm_destructive":true}`, true, false},
		{"not required", http.StatusOK, `{}`, false, false},
		{"server without whoami", http.StatusNotFound, `{}`, false, false},
		{"unreadable is refused", http.StatusForbidden, `{"error":"no"}`, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(c.status)
				_, _ = w.Write([]byte(c.body))
			}))
			defer srv.Close()
			got, err := tokenRequiresConfirm(context.Background(), apiclient.NewClient(srv.URL, "test-token"))
			if got != c.want || (err != nil) != c.wantErr {
				t.Fatalf("tokenRequiresConfirm() = %v, %v", got, err)
			}
		})
	}
}
