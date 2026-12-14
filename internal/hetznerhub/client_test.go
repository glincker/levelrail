package hetznerhub

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testToken = "tok-secret-value-123"

func TestFetchPaginatesAndRetriesRateLimit(t *testing.T) {
	var limited atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Query().Get("page") == "2" && limited.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if r.URL.Query().Get("page") == "2" {
			_, _ = fmt.Fprint(w, `{"firewalls":[{"id":2,"name":"b","rules":[],"applied_to":[]}],"meta":{"pagination":{"page":2,"next_page":null}}}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"firewalls":[{"id":1,"name":"a","rules":[{"direction":"in"}],"applied_to":[{"type":"server"}]}],"meta":{"pagination":{"page":1,"next_page":2}}}`)
	}))
	defer srv.Close()

	var slept time.Duration
	c := NewClient(testToken).WithBase(srv.URL).WithSleep(func(_ context.Context, d time.Duration) { slept = d })
	items, err := c.Fetch(context.Background(), KindFirewalls)
	if err != nil || len(items) != 2 || items[0].Name != "a" || items[1].ID != "2" {
		t.Fatalf("items %+v err %v", items, err)
	}
	if slept <= 0 {
		t.Fatalf("429 was not waited out")
	}
}

func TestErrorsNeverCarryToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = fmt.Fprint(w, `{"error":{"code":"x","message":"bad `+testToken+`"}}`)
	}))
	defer srv.Close()
	_, err := NewClient(testToken).WithBase(srv.URL).Fetch(context.Background(), KindServers)
	if err == nil || strings.Contains(err.Error(), testToken) {
		t.Fatalf("err %v", err)
	}
	if _, err := NewClient(testToken).WithBase("http://127.0.0.1:1").Fetch(context.Background(), KindServers); err == nil || strings.Contains(err.Error(), testToken) {
		t.Fatalf("unreachable err %v", err)
	}
}
