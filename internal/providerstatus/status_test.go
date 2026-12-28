package providerstatus

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCheckCachesAndSkipsUnknown(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"status":{"indicator":"major","description":"Outage"}}`))
	}))
	defer srv.Close()
	c := &Checker{Feeds: map[string]string{GitHub: srv.URL}}
	for range 2 {
		got := c.Check(context.Background(), []string{GitHub, "other", GitHub})
		if len(got) != 1 || !got[0].Degraded() {
			t.Fatalf("status = %+v", got)
		}
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}
