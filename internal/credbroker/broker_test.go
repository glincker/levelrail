package credbroker

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type captureTransport struct{ got *http.Request }

func (c *captureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	c.got = r
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok")), Header: http.Header{}, Request: r}, nil
}

func newTestHandler(t *testing.T, secret string) (*Handler, *captureTransport, *bytesLog) {
	t.Helper()
	dir := t.TempDir()
	if secret != "" {
		if err := os.WriteFile(filepath.Join(dir, "api"), []byte(secret), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tr := &captureTransport{}
	logs := &bytesLog{}
	h, err := New([]Route{{Name: "api", Upstream: "https://api.example.com/v1", Header: "Authorization", ValuePrefix: "Bearer "}}, dir, tr, slog.New(slog.NewTextHandler(logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return h, tr, logs
}

type bytesLog struct{ b strings.Builder }

func (l *bytesLog) Write(p []byte) (int, error) { return l.b.Write(p) }

func TestHandlerAddsHeaderOnlyForAllowedUpstream(t *testing.T) {
	h, tr, _ := newTestHandler(t, "s3cret-value")
	req := httptest.NewRequest(http.MethodGet, "/api/models?x=1", nil)
	req.Header.Set("Authorization", "Bearer dummy")
	req.Header.Set("Proxy-Authorization", "x")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || tr.got == nil {
		t.Fatalf("status %d, got %v", rec.Code, tr.got)
	}
	if tr.got.URL.Host != "api.example.com" || tr.got.URL.Path != "/v1/models" {
		t.Errorf("forwarded to %s%s", tr.got.URL.Host, tr.got.URL.Path)
	}
	if v := tr.got.Header.Get("Authorization"); v != "Bearer s3cret-value" {
		t.Errorf("authorization = %q", v)
	}
	if tr.got.Header.Get("Proxy-Authorization") != "" {
		t.Error("proxy authorization leaked upstream")
	}
}

func TestHandlerRefusesUnknownRouteAndTraversal(t *testing.T) {
	h, tr, _ := newTestHandler(t, "s3cret-value")
	for _, p := range []string{"/other/x", "/"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code < 400 {
			t.Errorf("%s status = %d, want an error", p, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/../../admin", nil))
	switch {
	case tr.got == nil:
		if rec.Code < 400 {
			t.Errorf("nothing forwarded but status = %d", rec.Code)
		}
	case !strings.HasPrefix(tr.got.URL.Path, "/v1") || strings.Contains(tr.got.URL.Path, ".."):
		t.Errorf("escaped the upstream base path: %s", tr.got.URL.Path)
	}
}

func TestHandlerMissingOrUnsafeSecretFailsClosedWithoutLeak(t *testing.T) {
	h, tr, logs := newTestHandler(t, "")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/x", nil))
	if rec.Code != http.StatusServiceUnavailable || tr.got != nil {
		t.Errorf("missing secret: status %d, forwarded %v", rec.Code, tr.got != nil)
	}
	h2, tr2, logs2 := newTestHandler(t, "bad\r\nX-Evil: 1")
	rec = httptest.NewRecorder()
	h2.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/x", nil))
	if rec.Code != http.StatusServiceUnavailable || tr2.got != nil {
		t.Errorf("unsafe secret: status %d", rec.Code)
	}
	if strings.Contains(logs.b.String()+logs2.b.String()+rec.Body.String(), "X-Evil") {
		t.Error("secret content reached logs or response")
	}
}

func TestHandlerRejectsNonHTTPSUpstream(t *testing.T) {
	if _, err := New([]Route{{Name: "a", Upstream: "http://x.example.com", Header: "X"}}, t.TempDir(), nil, slog.Default()); err == nil {
		t.Error("expected an error for an http upstream")
	}
}
