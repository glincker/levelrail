package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// BenchmarkAppPageBundle times the app overview bundle and each of its sections,
// so a slow section can be named.
func BenchmarkAppPageBundle(b *testing.B) {
	rt, db := newTestRouter(b)
	cookie, err := loginTestSessionSlow(rt, db)
	if err != nil {
		b.Fatal(err)
	}
	seedRemoteApps(b, db, 40)
	h := rt.Handler()
	name := "app-00001"
	run := func(label, target string) {
		b.Run(label, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, benchAuthedRequest(cookie, http.MethodGet, target, ""))
				if rec.Code >= http.StatusInternalServerError && rec.Code != http.StatusNotImplemented && rec.Code != http.StatusServiceUnavailable {
					b.Fatalf("%s: %d %s", target, rec.Code, rec.Body)
				}
			}
		})
	}
	run("bundle", "/api/v1/apps/"+name+"/bundle")
	for _, t := range appBundleTemplates {
		run(strings.ReplaceAll(t, "/", "|"), strings.ReplaceAll(t, "{name}", name))
	}
}
