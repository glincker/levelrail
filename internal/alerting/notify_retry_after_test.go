package alerting

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseRetryAfter(t *testing.T) {
	for raw, want := range map[string]time.Duration{
		"": 0, "junk": 0, "-3": 0, "2": 2 * time.Second, "0.5": 500 * time.Millisecond, "1e30": 24 * time.Hour,
		time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat): 0,
	} {
		h := http.Header{}
		h.Set("Retry-After", raw)
		if got := parseRetryAfter(h); got != want {
			t.Errorf("parseRetryAfter(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestNotifyHonorsRetryAfter(t *testing.T) {
	old := notifyRetryBaseDelay
	notifyRetryBaseDelay = time.Millisecond
	defer func() { notifyRetryBaseDelay = old; notifyRetryAfterMaxSource.Store(nil) }()

	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if hits.Add(1) == 1 {
			w.Header().Set("Retry-After", "0.2")
			w.WriteHeader(http.StatusTooManyRequests)
		}
	}))
	defer srv.Close()

	SetNotifyRetryAfterMaxSource(func() time.Duration { return time.Second })
	start := time.Now()
	if err := postJSON(context.Background(), srv.Client(), srv.URL, map[string]string{}); err != nil {
		t.Fatal(err)
	}
	if waited := time.Since(start); waited < 200*time.Millisecond || hits.Load() != 2 {
		t.Fatalf("waited %v over %d attempts", waited, hits.Load())
	}

	hits.Store(0)
	SetNotifyRetryAfterMaxSource(func() time.Duration { return 100 * time.Millisecond })
	if err := postJSON(context.Background(), srv.Client(), srv.URL, map[string]string{}); err == nil || hits.Load() != 1 {
		t.Fatalf("above the cap: err = %v after %d attempts, want one failed attempt", err, hits.Load())
	}
}
