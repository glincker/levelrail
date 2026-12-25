package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cleanstop"
	"github.com/glincker/levelrail/internal/store"
)

func TestAttentionFeed_CleanStopsReadInOneStatement(t *testing.T) {
	measure := func(apps int) int64 {
		rt, db, _ := newTestRouterWithAlerting(t)
		cookie := loginTestSession(t, rt, db)
		ctx := context.Background()
		for i := range apps {
			name := fmt.Sprintf("app-%d", i)
			if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "img:v1", Port: 3000}); err != nil {
				t.Fatalf("seed app: %v", err)
			}
			for n := range 4 {
				stop := cleanstop.Stop{App: name, Container: fmt.Sprintf("c%d", n), At: time.Now().Add(time.Duration(n-4) * time.Minute), Forced: true, Seconds: 10, Wait: 10}
				if err := db.AddAppEvent(ctx, stop.Event()); err != nil {
					t.Fatalf("seed stop: %v", err)
				}
			}
		}
		get := func() *httptest.ResponseRecorder {
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/attention/feed", ""))
			return rec
		}
		get()
		waitAdvisorRefresh()
		before := db.Metrics().Queries
		rec := get()
		n := db.Metrics().Queries - before
		for i := range apps {
			if want := fmt.Sprintf("/apps/app-%d/services", i); !strings.Contains(rec.Body.String(), want) {
				t.Fatalf("feed is missing %s: %s", want, rec.Body.String())
			}
		}
		return n
	}
	if small, large := measure(2), measure(6); large > small {
		t.Fatalf("queries grow with app count: %d for 2 apps, %d for 6", small, large)
	}
}
