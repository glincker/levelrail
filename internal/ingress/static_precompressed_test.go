package ingress

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/staticroutes"
)

func TestStaticPrecompressedOrder(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  []string
	}{
		{"", []string{"br", "zstd", "gzip"}},
		{"nonsense", []string{"br", "zstd", "gzip"}},
		{"gzip, BR,gzip,deflate", []string{"gzip", "br"}},
		{"off", nil},
	} {
		t.Setenv(EnvStaticPrecompressed, tc.value)
		if got := staticPrecompressedOrder(); !slices.Equal(got, tc.want) {
			t.Errorf("order(%q) = %v, want %v", tc.value, got, tc.want)
		}
	}
}

func TestStaticSiteServesPrecompressedSidecar(t *testing.T) {
	m := newStaticSiteForTest(t, staticroutes.Input{})
	for name, body := range map[string]string{"app.js.br": "BROTLI", "app.js.zst": "ZSTD"} {
		if err := os.WriteFile(filepath.Join(m.Root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	get := func(target string, headers map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, target, nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		if err := m.ServeHTTP(rec, req, nil); err != nil {
			t.Fatal(err)
		}
		return rec
	}
	for _, tc := range []struct {
		name, target, accept, rng, encoding, body string
		vary                                      bool
	}{
		{"br preferred", "/app.js", "gzip, zstd, br", "", "br", "BROTLI", true},
		{"zstd only", "/app.js", "zstd", "", "zstd", "ZSTD", true},
		{"client weight wins", "/app.js", "br;q=0.1, zstd", "", "zstd", "ZSTD", true},
		{"br refused", "/app.js", "br;q=0", "", "", "console.log(1)", true},
		{"no header", "/app.js", "", "", "", "console.log(1)", true},
		{"no gzip sidecar", "/app.js", "gzip", "", "", "console.log(1)", true},
		{"range uses original", "/app.js", "br", "bytes=0-6", "", "console", true},
		{"no sidecar", "/about.html", "br", "", "", "ABOUT", false},
	} {
		headers := map[string]string{"Accept-Encoding": tc.accept}
		if tc.rng != "" {
			headers["Range"] = tc.rng
		}
		rec := get(tc.target, headers)
		if got := rec.Header().Get("Content-Encoding"); got != tc.encoding || rec.Body.String() != tc.body {
			t.Errorf("%s: encoding %q body %q, want %q %q", tc.name, got, rec.Body.String(), tc.encoding, tc.body)
		}
		if got := rec.Header().Get("Vary") == "Accept-Encoding"; got != tc.vary {
			t.Errorf("%s: Vary %q", tc.name, rec.Header().Get("Vary"))
		}
	}

	rec := get("/app.js", map[string]string{"Accept-Encoding": "br"})
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Errorf("Content-Type = %q, want the original file's type", ct)
	}
	if got := rec.Header().Get("Content-Length"); got != "6" {
		t.Errorf("Content-Length = %q, want 6", got)
	}
	etag := rec.Header().Get("Etag")
	if !strings.HasSuffix(etag, `.br"`) {
		t.Fatalf("Etag = %q, want a per encoding value", etag)
	}
	cached := get("/app.js", map[string]string{"Accept-Encoding": "br", "If-None-Match": etag})
	if cached.Code != http.StatusNotModified || cached.Body.Len() != 0 {
		t.Errorf("revalidation status = %d body %q, want 304", cached.Code, cached.Body.String())
	}
}

func TestFileServerHandlerPrecompressed(t *testing.T) {
	h := NewFileServerHandler("/srv/site")
	if !slices.Equal(h.PrecompressedOrder, []string{"br", "zstd", "gzip"}) || len(h.Precompressed) != 3 {
		t.Errorf("handler = %+v, want br, zstd and gzip sidecars", h)
	}
	t.Setenv(EnvStaticPrecompressed, "off")
	if h = NewFileServerHandler("/srv/site"); h.Precompressed != nil || h.PrecompressedOrder != nil {
		t.Errorf("handler = %+v, want no sidecars when off", h)
	}
}
