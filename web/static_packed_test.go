package web

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/andybalholm/brotli"
)

func brBytes(t *testing.T, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	bw := brotli.NewWriter(&buf)
	if _, err := bw.Write(raw); err != nil || bw.Close() != nil {
		t.Fatal("brotli fixture failed")
	}
	return buf.Bytes()
}

// Repeated so that on-demand gzip is smaller than the raw bytes.
var packedJS = strings.Repeat("console.log('packed dashboard bundle');", 20)

const packedIndex = "<!doctype html><html><head></head><body>shell</body></html>"

func packedFS(t *testing.T) fstest.MapFS {
	return fstest.MapFS{
		"dist/index.html.br":             &fstest.MapFile{Data: brBytes(t, []byte(packedIndex))},
		"dist/assets/app-AbCd1234.js.br": &fstest.MapFile{Data: brBytes(t, []byte(packedJS))},
		"dist/assets/logo-AbCd1234.png":  &fstest.MapFile{Data: []byte("png")},
	}
}

func doReq(h http.Handler, method, target, enc string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	if enc != "" {
		req.Header.Set("Accept-Encoding", enc)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestPacked_AssetEncodings(t *testing.T) {
	h := handlerFromFS(packedFS(t), nil)
	brJS := string(brBytes(t, []byte(packedJS)))
	tests := []struct {
		name, enc, wantBody, wantEnc string
	}{
		{"br", "br", brJS, "br"},
		{"gzip", "gzip", "", "gzip"},
		{"br and gzip", "gzip, br", brJS, "br"},
		{"br refused", "br;q=0, gzip", "", "gzip"},
		{"identity", "identity", packedJS, ""},
		{"none", "", packedJS, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := doReq(h, http.MethodGet, "/assets/app-AbCd1234.js", tc.enc)
			if rec.Code != 200 {
				t.Fatalf("status = %d", rec.Code)
			}
			if got := rec.Header().Get("Content-Encoding"); got != tc.wantEnc {
				t.Errorf("Content-Encoding = %q, want %q", got, tc.wantEnc)
			}
			if rec.Header().Get("Vary") != "Accept-Encoding" {
				t.Errorf("Vary = %q", rec.Header().Get("Vary"))
			}
			if rec.Header().Get("Cache-Control") != cacheImmutable || rec.Header().Get("ETag") == "" {
				t.Errorf("cache headers wrong: %v", rec.Header())
			}
			if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
				t.Errorf("Content-Type = %q", ct)
			}
			switch tc.wantEnc {
			case "gzip":
				zr, err := gzip.NewReader(rec.Body)
				if err != nil {
					t.Fatal(err)
				}
				var out bytes.Buffer
				_, _ = out.ReadFrom(zr)
				if out.String() != packedJS {
					t.Errorf("gzip body = %q", out.String())
				}
			default:
				if rec.Body.String() != tc.wantBody {
					t.Errorf("body = %q, want %q", rec.Body.String(), tc.wantBody)
				}
			}
		})
	}
}

func TestPacked_IdentityETagDiffersFromVariants(t *testing.T) {
	h := handlerFromFS(packedFS(t), nil)
	plain := doReq(h, http.MethodGet, "/assets/app-AbCd1234.js", "")
	gz := doReq(h, http.MethodGet, "/assets/app-AbCd1234.js", "gzip")
	if plain.Header().Get("ETag") == gz.Header().Get("ETag") {
		t.Error("identity and gzip variants share an ETag")
	}
	req := httptest.NewRequest(http.MethodGet, "/assets/app-AbCd1234.js", nil)
	req.Header.Set("If-None-Match", plain.Header().Get("ETag"))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotModified {
		t.Errorf("conditional status = %d", rec.Code)
	}
}

func TestPacked_IndexAndSPAFallback(t *testing.T) {
	h := handlerFromFS(packedFS(t), nil)
	for _, p := range []string{"/", "/index.html", "/apps/unknown/route"} {
		rec := doReq(h, http.MethodGet, p, "br, gzip")
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "shell") {
			t.Errorf("%s: status %d body %q", p, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Content-Encoding") != "" {
			t.Errorf("%s: index must be served unencoded", p)
		}
	}
}

func TestPacked_HeadAndMissing(t *testing.T) {
	h := handlerFromFS(packedFS(t), nil)
	rec := doReq(h, http.MethodHead, "/assets/app-AbCd1234.js", "")
	if rec.Code != 200 || rec.Body.Len() != 0 {
		t.Errorf("HEAD: status %d body %d bytes", rec.Code, rec.Body.Len())
	}
	if rec.Header().Get("Content-Length") != strconv.Itoa(len(packedJS)) {
		t.Errorf("HEAD Content-Length = %q", rec.Header().Get("Content-Length"))
	}
	if rec := doReq(h, http.MethodGet, "/assets/gone-ZzZz9999.js", ""); rec.Code != 404 {
		t.Errorf("missing asset status = %d", rec.Code)
	}
	for _, p := range []string{"/assets/app-AbCd1234.js.gz", "/assets/app-AbCd1234.js.br", "/index.html.br"} {
		if rec := doReq(h, http.MethodGet, p, "gzip"); rec.Code == 200 && rec.Header().Get("Content-Encoding") == "" && !strings.Contains(rec.Body.String(), "shell") {
			t.Errorf("%s routable as a file", p)
		}
	}
}

func TestPacked_RangeOnIdentity(t *testing.T) {
	h := handlerFromFS(packedFS(t), nil)
	req := httptest.NewRequest(http.MethodGet, "/assets/app-AbCd1234.js", nil)
	req.Header.Set("Range", "bytes=0-6")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusPartialContent || rec.Body.String() != packedJS[:7] {
		t.Errorf("range: status %d body %q", rec.Code, rec.Body.String())
	}
}

func TestPacked_NoTraversalOrListing(t *testing.T) {
	h := handlerFromFS(packedFS(t), nil)
	for _, p := range []string{"/assets/", "/assets", "/../go.mod", "/assets/../../etc/passwd", "/%2e%2e/%2e%2e/etc/passwd"} {
		rec := doReq(h, http.MethodGet, p, "")
		body := rec.Body.String()
		if strings.Contains(body, "app-AbCd1234") || strings.Contains(body, "root:") {
			t.Errorf("%s leaked: %q", p, body)
		}
	}
}

func TestPacked_RawPresentUnchanged(t *testing.T) {
	fsys := staticTestFS()
	h := handlerFromFS(fsys, nil)
	rec := doReq(h, http.MethodGet, "/assets/app-AbCd1234.js", "")
	if rec.Body.String() != plainJS || rec.Header().Get("Content-Encoding") != "" {
		t.Errorf("raw identity changed: %q", rec.Body.String())
	}
}
