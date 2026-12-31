package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/store"
)

type attachFake struct {
	posts, deletes atomic.Int32
	records        atomic.Value
}

func attachFakeCloudflare(t *testing.T, existing string) *attachFake {
	t.Helper()
	f := &attachFake{}
	f.records.Store(existing)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok := func(result string) {
			_, _ = fmt.Fprintf(w, `{"success":true,"result":%s,"result_info":{"page":1,"total_pages":1}}`, result)
		}
		switch {
		case r.URL.Path == "/zones":
			ok(`[{"id":"` + testZone + `","name":"example.com","status":"active"}]`)
		case r.URL.Path == "/zones/"+testZone+"/dns_records" && r.Method == http.MethodGet:
			ok(f.records.Load().(string))
		case r.URL.Path == "/zones/"+testZone+"/dns_records" && r.Method == http.MethodPost:
			f.posts.Add(1)
			ok(`{"id":"new1","type":"A","name":"api.example.com","content":"203.0.113.9","ttl":1}`)
		case r.Method == http.MethodDelete:
			f.deletes.Add(1)
			ok(`{"id":"r1"}`)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })
	return f
}

func hubDBFixture(t *testing.T) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	hubLayerWithoutSettings = true
	cloudflareHubLayer.reset()
	t.Cleanup(func() { hubLayerWithoutSettings = false; cloudflareHubLayer.reset() })
	rt, db := newTestRouter(t)
	rt.cloudflareHub = consoleHubFake{}
	return rt, db, loginTestSession(t, rt, db)
}

func primeHubZones(t *testing.T, rt *Router, cookie *http.Cookie) {
	t.Helper()
	for i := 0; i < 100; i++ {
		rec := hubGet(t, rt, cookie, "/api/v1/dns/zones?source=cloudflare", nil)
		if strings.Contains(rec.Body.String(), "example.com") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("hub zones never cached")
}

func TestUnifiedReadsRejectInvalidSource(t *testing.T) {
	rt, cookie := hubLayerFixture(t)
	for _, p := range []string{"/api/v1/domains", "/api/v1/dns/zones", "/api/v1/dns/zones/example.com/records", "/api/v1/cloudflare/certificates"} {
		rec := hubGet(t, rt, cookie, p+"?source=nope", nil)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_source") {
			t.Fatalf("%s = %d %s", p, rec.Code, rec.Body)
		}
	}
}

func TestUnifiedDomainsPendingThenCloudflareRows(t *testing.T) {
	attachFakeCloudflare(t, `[]`)
	rt, cookie := hubLayerFixture(t)
	rec := hubGet(t, rt, cookie, "/api/v1/domains?source=cloudflare", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get(domainsMetaHeader), `"pending":true`) {
		t.Fatalf("first read = %d hdr %q", rec.Code, rec.Header().Get(domainsMetaHeader))
	}
	for i := 0; i < 100 && !strings.Contains(rec.Body.String(), `"managed_by":"cloudflare"`); i++ {
		time.Sleep(20 * time.Millisecond)
		rec = hubGet(t, rt, cookie, "/api/v1/domains?source=cloudflare", nil)
	}
	if !strings.Contains(rec.Body.String(), `"source":"cloudflare"`) || !strings.Contains(rec.Body.String(), testZone) {
		t.Fatalf("no cloudflare row: %s", rec.Body)
	}
}

func TestAttachNotInCloudflareIsManual(t *testing.T) {
	rt, db, cookie := hubDBFixture(t)
	seedApp(t, db, "web")
	rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/domains/attach", `{"app_id":"web","hostname":"app.nowhere.test","target":"custom","custom_target":"203.0.113.9"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"manual":true`) || !strings.Contains(rec.Body.String(), "203.0.113.9") {
		t.Fatalf("manual = %d %s", rec.Code, rec.Body)
	}
}

func TestAttachValidationCodes(t *testing.T) {
	rt, cookie := hubLayerFixture(t)
	for body, want := range map[string]string{
		`{"app_id":"web","hostname":"*.example.com"}`:                                                   "invalid_hostname",
		`{"app_id":"web","hostname":"a.example.com","target":"bogus"}`:                                  "invalid_target",
		`{"app_id":"ghost","hostname":"a.example.com","target":"custom","custom_target":"203.0.113.9"}`: "app_not_found",
	} {
		rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/domains/attach", body)
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("%s = %d %s, want %s", body, rec.Code, rec.Body, want)
		}
	}
}

func TestAttachHappyPathWritesTaggedRecord(t *testing.T) {
	f := attachFakeCloudflare(t, `[]`)
	rt, db, cookie := hubDBFixture(t)
	seedApp(t, db, "web")
	primeHubZones(t, rt, cookie)
	body := `{"app_id":"web","hostname":"api.example.com","target":"custom","custom_target":"203.0.113.9"}`
	dry := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/domains/attach", strings.Replace(body, "}", `,"dry_run":true}`, 1))
	if dry.Code != http.StatusOK || f.posts.Load() != 0 || !strings.Contains(dry.Body.String(), `"status":"planned"`) {
		t.Fatalf("dry = %d %s posts=%d", dry.Code, dry.Body, f.posts.Load())
	}
	rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/domains/attach", body)
	if rec.Code != http.StatusCreated || f.posts.Load() != 1 || !strings.Contains(rec.Body.String(), "cert_pending") {
		t.Fatalf("attach = %d %s posts=%d", rec.Code, rec.Body, f.posts.Load())
	}
}

func TestDetachRemovesOnlyManagedRecords(t *testing.T) {
	f := attachFakeCloudflare(t, `[{"id":"r1","type":"A","name":"api.example.com","content":"203.0.113.9","ttl":1}]`)
	rt, db, cookie := hubDBFixture(t)
	seedApp(t, db, "web")
	primeHubZones(t, rt, cookie)
	rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/domains/detach", `{"app_id":"web","hostname":"api.example.com","remove_dns":true}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "dns_not_managed") || f.deletes.Load() != 0 {
		t.Fatalf("unmanaged = %d %s deletes=%d", rec.Code, rec.Body, f.deletes.Load())
	}
}

func TestDetachRemovesManagedRecord(t *testing.T) {
	marked := cloudflarehub.WithMarker("")
	f := attachFakeCloudflare(t, `[{"id":"r1","type":"A","name":"api.example.com","content":"203.0.113.9","ttl":1,"comment":"`+marked+`"}]`)
	rt, db, cookie := hubDBFixture(t)
	seedApp(t, db, "web")
	primeHubZones(t, rt, cookie)
	rec := doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/domains/detach", `{"app_id":"web","hostname":"api.example.com","remove_dns":true}`)
	if rec.Code != http.StatusOK || f.deletes.Load() != 1 || !strings.Contains(rec.Body.String(), `"detached"`) {
		t.Fatalf("managed = %d %s deletes=%d", rec.Code, rec.Body, f.deletes.Load())
	}
}

func TestAttachServerIPSkipsNonPublicAndPrefersIPv4(t *testing.T) {
	rt, _, _ := hubDBFixture(t)
	rt.detectPublicIPs = func(context.Context) []string { return []string{"::1", "2600:1f18::1", "192.168.1.4", "24.160.19.9"} }
	if got := rt.attachServerIP(context.Background()); got != "24.160.19.9" {
		t.Fatalf("attachServerIP = %q", got)
	}
}
