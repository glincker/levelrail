package apiclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRevokeTokenTreatsARedirectAsFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.Redirect(w, r, "/login", http.StatusFound)
	}))
	defer srv.Close()

	if err := NewClient(srv.URL, "t").RevokeToken(context.Background(), "tok_1"); err == nil {
		t.Fatal("a redirected revoke reported success")
	}
}
