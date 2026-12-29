package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCloudflareZoneForColdCacheAsksCloudflare(t *testing.T) {
	hubLayerWithoutSettings = true
	cloudflareHubLayer.reset()
	t.Cleanup(func() { hubLayerWithoutSettings = false; cloudflareHubLayer.reset() })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n := r.URL.Query().Get("name"); r.URL.Path == "/zones" && (n == "" || n == "example.com") {
			_, _ = fmt.Fprint(w, `{"success":true,"result":[{"id":"z1","name":"example.com","status":"active"}],"result_info":{"page":1,"total_pages":1}}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"success":true,"result":[],"result_info":{"page":1,"total_pages":1}}`)
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })
	rt, db := newTestRouter(t)
	rt.cloudflareHub = consoleHubFake{}
	cookie := loginTestSession(t, rt, db)

	z, ok, err := rt.cloudflareZoneFor(authedRequest(t, cookie, http.MethodPost, "/api/v1/domains/publish", ""), "app.example.com")
	if err != nil || !ok || z.ID != "z1" {
		t.Fatalf("zone = %+v ok=%v err=%v", z, ok, err)
	}
}
