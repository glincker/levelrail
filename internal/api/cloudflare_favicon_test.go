package api

import (
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/platformimport"
)

var testPNG = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89")

func faviconAsk(rt *Router, name, inm string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if inm != "" {
		req.Header.Set("If-None-Match", inm)
	}
	rec := httptest.NewRecorder()
	rt.answerFavicon(rec, req, name)
	return rec
}

func faviconWait(t *testing.T, rt *Router, name string) {
	t.Helper()
	for range 100 {
		rec := faviconAsk(rt, name, "")
		if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "favicon_unavailable") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("fetch did not finish")
}

func withFaviconFetcher(t *testing.T, fx *faviconFetcher) {
	old := cloudflareFaviconFx
	cloudflareFaviconFx = fx
	t.Cleanup(func() { cloudflareFaviconFx = old })
}

func TestCloudflareZoneFaviconFetchAndServe(t *testing.T) {
	var hits atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if strings.HasPrefix(r.Host, "linked.") {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(testPNG)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<html><head><link rel="shortcut icon" href="/assets/i.png"></head></html>`))
	})
	mux.HandleFunc("/assets/i.png", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(testPNG) })
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	withFaviconFetcher(t, &faviconFetcher{
		policy:  platformimport.NetworkPolicy{AllowLoopback: true},
		tlsConf: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}, //nolint:gosec // test origin with a self-signed cert
		remap:   map[string]string{"direct.test:443": u.Host, "linked.test:443": u.Host},
	})
	rt := &Router{}

	rec := faviconAsk(rt, "direct.test", "")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "favicon_pending") {
		t.Fatalf("first call = %d %s", rec.Code, rec.Body.String())
	}
	faviconWait(t, rt, "direct.test")
	rec = faviconAsk(rt, "direct.test", "")
	etag := rec.Header().Get("ETag")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" || etag == "" {
		t.Fatalf("served = %d %v", rec.Code, rec.Header())
	}
	if faviconAsk(rt, "direct.test", etag).Code != http.StatusNotModified {
		t.Fatal("matching ETag must answer 304")
	}

	faviconAsk(rt, "linked.test", "")
	faviconWait(t, rt, "linked.test")
	if rec = faviconAsk(rt, "linked.test", ""); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("link fallback = %d %s", rec.Code, rec.Body.String())
	}
}

func TestCloudflareZoneFaviconBlockedAddress(t *testing.T) {
	var conns atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(testPNG) }))
	srv.Config.ConnState = func(_ net.Conn, st http.ConnState) {
		if st == http.StateNew {
			conns.Add(1)
		}
	}
	srv.StartTLS()
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	withFaviconFetcher(t, &faviconFetcher{
		tlsConf: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}, //nolint:gosec // test origin with a self-signed cert
		remap:   map[string]string{"blocked.test:443": u.Host},
	})
	rt := &Router{}
	faviconAsk(rt, "blocked.test", "")
	faviconWait(t, rt, "blocked.test")
	rec := faviconAsk(rt, "blocked.test", "")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "favicon_unavailable") {
		t.Fatalf("blocked = %d %s", rec.Code, rec.Body.String())
	}
	if conns.Load() != 0 {
		t.Fatalf("the blocked origin saw %d connections", conns.Load())
	}
	if faviconCached("blocked.test") {
		t.Fatal("a blocked zone must not report an icon")
	}
}
