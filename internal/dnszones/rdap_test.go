package dnszones

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRDAPExpirationFailureHasReasonAndIsRetried(t *testing.T) {
	t.Parallel()
	var down atomic.Bool
	down.Store(true)
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/dns.json":
			_, _ = w.Write([]byte(`{"services":[[["com"],["` + srv.URL + `/"]]]}`))
		case down.Load():
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			_, _ = w.Write([]byte(`{"events":[{"eventAction":"expiration","eventDate":"2030-01-02T00:00:00Z"}]}`))
		}
	}))
	defer srv.Close()
	r := NewRDAP(srv.Client(), RDAPOptions{Timeout: 5 * time.Second, CacheTTL: time.Hour, MaxBytes: 1 << 20})
	r.BootstrapURL = srv.URL + "/dns.json"

	if _, err := r.ExpirationReason(t.Context(), "example.com"); err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("err = %v, want the registry status", err)
	}
	if _, err := r.ExpirationReason(t.Context(), "example.zz"); err == nil || !strings.Contains(err.Error(), ".zz") {
		t.Errorf("err = %v, want unsupported TLD", err)
	}
	down.Store(false)
	if at, ok := r.Expiration(t.Context(), "example.com"); !ok || at.Year() != 2030 {
		t.Errorf("after recovery: %v %v", at, ok)
	}
}
