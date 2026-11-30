package secrets

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestTransitRefusesCrossHostRedirect(t *testing.T) {
	var leaked atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Vault-Token") != "" || r.ContentLength > 0 {
			leaked.Store(true)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer other.Close()
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/v1/transit/encrypt/master", http.StatusTemporaryRedirect)
	}))
	defer redir.Close()
	v, err := NewVaultTransit(redir.URL, "tok", "master", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Wrap(context.Background(), []byte("plaintext-key")); err == nil {
		t.Fatal("a cross-host redirect must fail the call")
	}
	if leaked.Load() {
		t.Fatal("token or body was resent to another host")
	}
}
