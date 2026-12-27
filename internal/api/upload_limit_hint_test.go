package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

func TestUploadLimitHintCountsOnlyEdgeRefusals(t *testing.T) {
	const mib = int64(1 << 20)
	db := openTestDB(t)
	ctx := context.Background()
	stats := ingress.NewRequestStats()
	stats.SetHostOwners(map[string]string{"a.example.com": "alpha-app", "d.example.com": "delta-app"})
	log := ingress.NewAccessLog(100)
	record := func(host, id string, status int, size int64) {
		log.Record(host, ingress.AccessRecord{Time: time.Now(), Host: host, Method: "POST", Path: "/up", Status: status, BytesIn: size, RequestID: id})
	}
	record("a.example.com", "1", http.StatusRequestEntityTooLarge, 14*mib)
	record("a.example.com", "2", http.StatusRequestEntityTooLarge, 12*mib)
	record("a.example.com", "3", http.StatusRequestEntityTooLarge, 2*mib) // the app's own 413
	record("a.example.com", "4", http.StatusRequestEntityTooLarge, 0)     // unknown size
	record("a.example.com", "5", http.StatusOK, 20*mib)
	record("d.example.com", "6", http.StatusRequestEntityTooLarge, 8*mib)

	rt := NewRouter(discardLogger(), testBrand(), db, WithAccessSource(EdgeAccess{Stats: stats, Log: log}))
	domains := map[string][]string{"delta-app": {"d.example.com"}}
	for _, app := range []string{"alpha-app", "delta-app"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: app, Image: "img:1", Port: 80, Domains: domains[app]}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetAppIngressLimit(ctx, store.AppIngressLimit{App: app, MaxBodyBytes: 10 * mib}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetDomainLimits(ctx, store.DomainLimits{Domain: "d.example.com", MaxBodyBytes: 5 * mib}); err != nil {
		t.Fatal(err)
	}

	get := func(app string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/"+app+"/ingress-limits/upload-hint", nil)
		req.SetPathValue("name", app)
		w := httptest.NewRecorder()
		rt.handleGetUploadLimitHint(w, req)
		return w
	}
	decode := func(app string) uploadLimitHint {
		w := get(app)
		if w.Code != http.StatusOK {
			t.Fatalf("status %d body %s", w.Code, w.Body.String())
		}
		var out uploadLimitHint
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	got := decode("alpha-app")
	if got.Count != 2 || got.LimitBytes != 10*mib || got.SuggestedBytes != 16*mib || got.Domain != "" {
		t.Fatalf("app cap hint = %+v", got)
	}
	got = decode("delta-app")
	if got.Count != 1 || got.LimitBytes != 5*mib || got.SuggestedBytes != 0 || got.Domain != "d.example.com" {
		t.Fatalf("domain cap hint = %+v", got)
	}
	if w := get("nope-app"); w.Code != http.StatusNotFound {
		t.Fatalf("unknown app status %d, want 404", w.Code)
	}
}

func TestSuggestBodyCapStaysUnderCeiling(t *testing.T) {
	const mib = int64(1 << 20)
	for _, c := range []struct{ largest, current, ceiling, want int64 }{
		{14 * mib, 10 * mib, 1024 * mib, 16 * mib},
		{900 * mib, 10 * mib, 512 * mib, 512 * mib},
		{900 * mib, 512 * mib, 512 * mib, 0},
	} {
		if got := suggestBodyCap(c.largest, c.current, c.ceiling); got != c.want {
			t.Errorf("suggestBodyCap(%d, %d, %d) = %d, want %d", c.largest, c.current, c.ceiling, got, c.want)
		}
	}
}
