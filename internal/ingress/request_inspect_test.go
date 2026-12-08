package ingress

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2/modules/caddyhttp"

	"github.com/glincker/levelrail/internal/reqinspect"
)

// Not parallel: it uses the process-wide capture store.
func TestRequestStatsFeedsTheInspectorOnlyWhileCapturing(t *testing.T) {
	inspect := reqinspect.Default()
	t.Cleanup(func() { inspect.Stop("inspected") })
	send := func(wantWrapped bool) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/hook", strings.NewReader("payload"))
		original := r.Body
		next := caddyhttp.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
			if (r.Body != original) != wantWrapped {
				t.Errorf("body wrapped = %t, want %t", r.Body != original, wantWrapped)
			}
			b, err := io.ReadAll(r.Body)
			if err != nil || string(b) != "payload" {
				t.Errorf("upstream saw %q, %v", b, err)
			}
			w.WriteHeader(http.StatusAccepted)
			return nil
		})
		if err := (requestStatsModule{Key: "inspect.example.com", App: "inspected"}).ServeHTTP(httptest.NewRecorder(), r, next); err != nil {
			t.Fatal(err)
		}
	}
	send(false)
	if _, err := inspect.Start(context.Background(), "inspected", time.Minute); err != nil {
		t.Fatal(err)
	}
	send(true)
	records := inspect.Records(context.Background(), "inspected")
	if len(records) != 1 || records[0].Status != http.StatusAccepted || string(records[0].Body) != "payload" || records[0].Truncated {
		t.Fatalf("records = %+v", records)
	}
	if records[0].Header.Get(headerRequestID) != "" {
		t.Fatal("record must hold what the client sent, not the added correlation id")
	}
}

// Not parallel: it writes the process-wide host owners and capture store.
func TestCaptureOwnerComesFromTheServingConfig(t *testing.T) {
	// A newer config that failed to apply has already published another owner.
	DefaultRequestStats().SetHostOwners(map[string]string{"owned.example.com": "next-owner"})
	inspect := reqinspect.Default()
	t.Cleanup(func() {
		inspect.Stop("next-owner")
		inspect.Stop("serving-owner")
		DefaultRequestStats().SetHostOwners(map[string]string{})
	})
	for _, app := range []string{"next-owner", "serving-owner"} {
		if _, err := inspect.Start(context.Background(), app, time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	opts := &RoutesOptions{HostApps: map[string]string{"owned.example.com": "serving-owner"}}
	h := opts.requestStatsHandler("owned.example.com")
	next := caddyhttp.HandlerFunc(func(http.ResponseWriter, *http.Request) error { return nil })
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if err := (requestStatsModule{Key: h.Key, App: h.App}).ServeHTTP(httptest.NewRecorder(), r, next); err != nil {
		t.Fatal(err)
	}
	if got := len(inspect.Records(context.Background(), "serving-owner")); got != 1 {
		t.Fatalf("serving owner records = %d", got)
	}
	if got := len(inspect.Records(context.Background(), "next-owner")); got != 0 {
		t.Fatalf("published owner records = %d", got)
	}
}

func TestSplitVariantHopDropsTheReplayID(t *testing.T) {
	t.Parallel()
	got := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		reqinspect.Default().ReplayAllowed(r, "variant")
		got <- r.Header.Get(reqinspect.ReplayHeader)
	}))
	t.Cleanup(srv.Close)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set(reqinspect.ReplayHeader, "0123456789abcdef")
	proxyToVariant(httptest.NewRecorder(), r, "variant.example.com", srv.Listener.Addr().String())
	if v := <-got; v != "1" {
		t.Fatalf("variant saw %q", v)
	}
}
