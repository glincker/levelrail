package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/appsleep"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

func TestHoldsPageLoad(t *testing.T) {
	fast, slow := int64(2000), int64(20000)
	// The derived hold stretches with the p95, so it must not be what a page load is judged by.
	if derived := appsleep.ConfigFromEnv(func(string) string { return "" }).HoldTimeout(&slow); derived < time.Duration(slow)*time.Millisecond {
		t.Fatalf("derived hold %s no longer covers the p95", derived)
	}
	nav := map[string]string{"Sec-Fetch-Mode": "navigate", "Accept": "text/html"}
	on := store.AppSleep{HoldPageLoads: true}
	for _, tc := range []struct {
		name    string
		method  string
		headers map[string]string
		setting store.AppSleep
		timing  store.WakeTiming
		want    bool
	}{
		{"get navigation", http.MethodGet, nav, on, store.WakeTiming{ReadyP95Ms: &fast}, true},
		{"head navigation", http.MethodHead, nav, on, store.WakeTiming{}, true},
		{"slow wakes", http.MethodGet, nav, on, store.WakeTiming{ReadyP95Ms: &slow}, false},
		{"post", http.MethodPost, nav, on, store.WakeTiming{}, false},
		{"method unknown", "", nav, on, store.WakeTiming{}, false},
		{"fetch call", http.MethodGet, map[string]string{"Sec-Fetch-Mode": "cors"}, on, store.WakeTiming{}, false},
		{"api client", http.MethodGet, map[string]string{"Accept": "application/json"}, on, store.WakeTiming{}, false},
		{"turned off", http.MethodGet, nav, store.AppSleep{}, store.WakeTiming{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, ingress.WakePath, nil)
			for k, v := range tc.headers {
				r.Header.Set(k, v)
			}
			if tc.method != "" {
				r.Header.Set(ingress.WakeMethodHeader, tc.method)
			}
			if got := holdsPageLoad(r, tc.setting, tc.timing, appsleep.DefaultPageHoldBudget); got != tc.want {
				t.Fatalf("holdsPageLoad = %v, want %v", got, tc.want)
			}
		})
	}
}
