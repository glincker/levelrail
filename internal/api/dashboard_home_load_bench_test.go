package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// BenchmarkDashboardHomeLoad times the calls the dashboard home fires on load,
// with the status bucket cache off (ttl 0) and on (ttl 5), over APP_PERF_APPS-like fleets.
func BenchmarkDashboardHomeLoad(b *testing.B) {
	for _, ttl := range []string{"0", "5"} {
		for _, n := range []int{200, 1000} {
			b.Run(fmt.Sprintf("ttl%s/apps%d", ttl, n), func(b *testing.B) {
				rt, db := newTestRouter(b)
				cookie, err := loginTestSessionSlow(rt, db)
				if err != nil {
					b.Fatal(err)
				}
				seedRemoteApps(b, db, n)
				rt.SetMeshPaths(&countingMeshPaths{})
				rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
				if _, err := rt.runtimeSettings.Set(context.Background(), runtimesettings.KeyStatusBucketCacheSeconds, json.RawMessage(ttl), "bench"); err != nil {
					b.Fatal(err)
				}
				h := rt.Handler()
				for _, target := range []string{
					"/api/v1/apps-summary",
					"/api/v1/apps?limit=8",
					"/api/v1/apps?status=failing&limit=8",
					"/api/v1/apps?limit=1",
				} {
					b.Run(target, func(b *testing.B) {
						b.ReportAllocs()
						for i := 0; i < b.N; i++ {
							rec := httptest.NewRecorder()
							h.ServeHTTP(rec, benchAuthedRequest(cookie, http.MethodGet, target, ""))
							if rec.Code != http.StatusOK {
								b.Fatalf("%s: %d", target, rec.Code)
							}
						}
					})
				}
			})
		}
	}
}
