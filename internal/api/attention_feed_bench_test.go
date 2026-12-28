package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestGatherAttention_KeepsSourceOrderWithinLimit(t *testing.T) {
	var sources []attentionSource
	release := make(chan struct{})
	for i := range 6 {
		sources = append(sources, func(*http.Request) []attention.Item {
			// The first source finishes after the second, so completion order differs from list order.
			switch i {
			case 0:
				<-release
			case 1:
				close(release)
			}
			return []attention.Item{{ID: strconv.Itoa(i)}}
		})
	}
	got := gatherAttention(httptest.NewRequest(http.MethodGet, "/", nil), 2, sources)
	if len(got) != len(sources) {
		t.Fatalf("items = %d, want %d", len(got), len(sources))
	}
	for i, it := range got {
		if it.ID != strconv.Itoa(i) {
			t.Fatalf("item %d = %q, order changed", i, it.ID)
		}
	}
}

func TestGatherAttention_PanicReachesCaller(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("source panic was swallowed")
		}
	}()
	gatherAttention(httptest.NewRequest(http.MethodGet, "/", nil), 2,
		[]attentionSource{func(*http.Request) []attention.Item { panic("boom") }})
}

// TestAttentionFeed_QueryBudget fails when a feed source starts querying once per app.
func TestAttentionFeed_QueryBudget(t *testing.T) {
	queries := func(apps int) int64 {
		rt, db := newTestRouter(t)
		cookie := loginTestSession(t, rt, db)
		benchSeedApps(t, db, apps)
		handler := rt.Handler()
		fetch := func() {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/attention/feed", ""))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
		}
		fetch() // warm settings and session caches
		before := db.Metrics().Queries
		fetch()
		return db.Metrics().Queries - before
	}
	few, many := queries(10), queries(200)
	if few == 0 {
		t.Fatal("query counter saw nothing, the budget check cannot fail")
	}
	// Half a query per added app is far above jitter and below any per-app query.
	if extra := many - few; extra >= (200-10)/2 {
		t.Fatalf("queries grew from %d at 10 apps to %d at 200 apps", few, many)
	}
}

// BenchmarkAttentionFeed compares one source at a time (workers=1) with the default limit at 300 apps.
func BenchmarkAttentionFeed(b *testing.B) {
	for _, workers := range []int{1, 4} {
		b.Run(fmt.Sprintf("workers=%d", workers), func(b *testing.B) {
			rt, db := newTestRouter(b)
			rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
			if _, err := rt.runtimeSettings.Set(context.Background(), runtimesettings.KeyDashboardCloudConcurrency,
				json.RawMessage(strconv.Itoa(workers)), "bench"); err != nil {
				b.Fatal(err)
			}
			disableAttentionCache(b, rt)
			cookie, err := loginTestSessionSlow(rt, db)
			if err != nil {
				b.Fatal(err)
			}
			benchSeedApps(b, db, 300)
			handler := rt.Handler()
			b.ResetTimer()
			for b.Loop() {
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, benchAuthedRequest(cookie, http.MethodGet, "/api/v1/attention/feed", ""))
				if rec.Code != http.StatusOK {
					b.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
				}
			}
		})
	}
}
