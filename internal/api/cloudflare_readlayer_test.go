package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type hubFakeUpstream struct {
	zoneCalls atomic.Int32
	mode      atomic.Int32 // 0 ok, 1 broken
	delay     atomic.Int64
}

func newHubFakeUpstream(t *testing.T) *hubFakeUpstream {
	t.Helper()
	f := &hubFakeUpstream{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/zones":
			f.zoneCalls.Add(1)
			time.Sleep(time.Duration(f.delay.Load()))
			if f.mode.Load() == 1 {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = fmt.Fprint(w, `{"success":false,"errors":[{"code":1,"message":"boom"}]}`)
				return
			}
			_, _ = fmt.Fprint(w, `{"success":true,"result":[{"id":"z1","name":"example.com","status":"active","plan":{"name":"Free"}}],"result_info":{"page":1,"total_pages":1}}`)
		case strings.HasSuffix(r.URL.Path, "/settings"):
			_, _ = fmt.Fprint(w, `{"success":true,"result":[{"id":"ssl","value":"full"}]}`)
		default:
			_, _ = fmt.Fprint(w, `{"success":true,"result":[],"result_info":{"page":1,"total_pages":1}}`)
		}
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })
	return f
}

func hubLayerFixture(t *testing.T) (*Router, *http.Cookie) {
	t.Helper()
	hubLayerWithoutSettings = true
	cloudflareHubLayer.reset()
	t.Cleanup(func() { hubLayerWithoutSettings = false; cloudflareHubLayer.reset() })
	rt, db := newTestRouter(t)
	rt.cloudflareHub = consoleHubFake{}
	return rt, loginTestSession(t, rt, db)
}

func hubGet(t *testing.T, rt *Router, cookie *http.Cookie, path string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := authedRequest(t, cookie, http.MethodGet, path, "")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec
}

func ageEntries(d time.Duration) {
	cloudflareHubLayer.mu.Lock()
	for _, e := range cloudflareHubLayer.m {
		e.fetched = e.fetched.Add(-d)
	}
	cloudflareHubLayer.mu.Unlock()
}

func TestHubReadLayerHitMetaAndETag(t *testing.T) {
	up := newHubFakeUpstream(t)
	rt, cookie := hubLayerFixture(t)

	first := hubGet(t, rt, cookie, "/api/v1/cloudflare/zones", nil)
	second := hubGet(t, rt, cookie, "/api/v1/cloudflare/zones", nil)
	if first.Code != 200 || first.Header().Get("X-Levelrail-Cache") != "miss" || second.Header().Get("X-Levelrail-Cache") != "hit" || up.zoneCalls.Load() != 1 {
		t.Fatalf("miss then hit with one upstream call: %q %q calls=%d", first.Header().Get("X-Levelrail-Cache"), second.Header().Get("X-Levelrail-Cache"), up.zoneCalls.Load())
	}
	var body struct {
		Meta struct {
			Cached    bool   `json:"cached"`
			Stale     bool   `json:"stale"`
			CheckedAt string `json:"checked_at"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(second.Body.Bytes(), &body); err != nil || !body.Meta.Cached || body.Meta.Stale || body.Meta.CheckedAt == "" || second.Header().Get("X-Levelrail-Age") == "" {
		t.Fatalf("meta and age header: %v %s", err, second.Body)
	}
	etag := second.Header().Get("ETag")
	if nm := hubGet(t, rt, cookie, "/api/v1/cloudflare/zones", map[string]string{"If-None-Match": etag}); nm.Code != http.StatusNotModified || nm.Body.Len() != 0 {
		t.Fatalf("matching ETag must answer 304, got %d", nm.Code)
	}
}

func TestHubDegradedOnSectionErrors(t *testing.T) {
	mk := func(body string) *overviewBufferedResponse {
		rec := &overviewBufferedResponse{header: http.Header{}, status: http.StatusOK}
		rec.body.WriteString(body)
		return rec
	}
	if !hubDegraded(mk(`{"section_errors":{"certs":"timeout"}}`)) || hubDegraded(mk(`{"section_errors":{}}`)) || hubDegraded(mk(`{"zones":[]}`)) {
		t.Fatal("a failed overview section must mark the answer degraded, an empty map must not")
	}
}

func TestHubReadLayerSingleflightCollapsesConcurrentReads(t *testing.T) {
	up := newHubFakeUpstream(t)
	up.delay.Store(int64(150 * time.Millisecond))
	rt, cookie := hubLayerFixture(t)
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if rec := hubGet(t, rt, cookie, "/api/v1/cloudflare/zones", nil); rec.Code != 200 {
				t.Errorf("status %d", rec.Code)
			}
		}()
	}
	wg.Wait()
	if n := up.zoneCalls.Load(); n != 1 {
		t.Fatalf("concurrent reads must share one upstream call, got %d", n)
	}
}

func TestHubReadLayerServesStaleWhileRefreshingAndOnFailure(t *testing.T) {
	up := newHubFakeUpstream(t)
	rt, cookie := hubLayerFixture(t)
	hubGet(t, rt, cookie, "/api/v1/cloudflare/zones", nil)

	// Past the TTL but inside the stale window: answered at once from the old copy.
	ageEntries(10 * time.Minute)
	up.delay.Store(int64(300 * time.Millisecond))
	start := time.Now()
	stale := hubGet(t, rt, cookie, "/api/v1/cloudflare/zones", nil)
	if stale.Header().Get("X-Levelrail-Cache") != "stale" || time.Since(start) > 200*time.Millisecond || !strings.Contains(stale.Body.String(), `"stale":true`) {
		t.Fatalf("slow upstream must not block a stale read: %q after %v", stale.Header().Get("X-Levelrail-Cache"), time.Since(start))
	}
	time.Sleep(500 * time.Millisecond)

	// A failing upstream keeps serving the last good copy as stale.
	up.delay.Store(0)
	up.mode.Store(1)
	ageEntries(10 * time.Minute)
	for range 2 {
		rec := hubGet(t, rt, cookie, "/api/v1/cloudflare/zones", nil)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"stale":true`) {
			t.Fatalf("failed refresh must serve stale data: %d %s", rec.Code, rec.Body)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestHubWriteInvalidatesOnlyAffectedKeys(t *testing.T) {
	newHubFakeUpstream(t)
	rt, cookie := hubLayerFixture(t)
	for _, p := range []string{"/api/v1/cloudflare/zones", "/api/v1/cloudflare/zones/z1/dns", "/api/v1/cloudflare/zones/z2/dns"} {
		hubGet(t, rt, cookie, p, nil)
	}
	req := authedRequest(t, cookie, http.MethodGet, "/api/v1/cloudflare/zones/z1/dns", "")
	req.SetPathValue("zone_id", "z1")
	hubInvDNS(req, cloudflareHubLayer)
	got := strings.Join(cloudflareHubLayer.paths(), ",")
	if strings.Contains(got, "/zones/z1/dns") || !strings.Contains(got, "/zones/z2/dns") || !strings.Contains(got, "cloudflare/zones,") {
		t.Fatalf("a DNS write must drop only that zone's DNS: %s", got)
	}
}
