// Package web embeds the built frontend via embed.FS, keeping the
// control plane a single static binary with no Node runtime required on
// the server, and serves it with client-side-routing fallback, so a hard
// refresh or direct link to a TanStack Router path like /apps/foo resolves
// correctly instead of 404ing at the server before React Router ever
// gets a chance to handle it.
package web

import (
	"bytes"
	"context"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/brand"
)

// Handler serves the embedded frontend. If this binary wasn't built
// with -tags embedweb (the default, see embed_stub.go), it serves a 501
// with an actionable message instead of panicking or 404ing silently:
// a missing frontend is a build configuration fact worth surfacing
// clearly, not a routing failure to debug.
func Handler(b *brand.Brand) http.Handler {
	return handlerFromFS(DistFS, b)
}

// HandlerWithHead is Handler plus share-tag overrides for the shell; a zero
// HeadOptions behaves exactly like Handler.
func HandlerWithHead(b *brand.Brand, head HeadOptions) http.Handler {
	return handlerFromFS(DistFS, b, head)
}

// PublicURLFunc returns the configured dashboard URL, or "" when unset.
type PublicURLFunc func(context.Context) string

// HandlerWithPublicURL is Handler with link preview URLs built on the configured address.
func HandlerWithPublicURL(b *brand.Brand, publicURL PublicURLFunc) http.Handler {
	h := handlerFromFS(DistFS, b)
	if spa, ok := h.(spaHandler); ok {
		spa.publicURL = publicURL
		return spa
	}
	return h
}

// HandlerFromFS is HandlerWithHead over a caller-supplied filesystem holding a
// "dist" directory, so a test can serve a fixture shell without embedweb.
func HandlerFromFS(embedded fs.FS, b *brand.Brand, head HeadOptions) http.Handler {
	return handlerFromFS(embedded, b, head)
}

func handlerFromFS(embedded fs.FS, b *brand.Brand, head ...HeadOptions) http.Handler {
	var opts HeadOptions
	if len(head) > 0 {
		opts = head[0]
	}
	// fs.Sub doesn't fail just because "dist" is missing or empty: for
	// the generic (non-SubFS) case it builds a lazy view and only
	// errors on the first actual file access, which would otherwise
	// surface as a bare, unexplained 404 on every request rather than
	// the actionable message below. Probing for index.html once here,
	// at handler construction time, tells the two cases apart up front.
	if dist, err := fs.Sub(embedded, "dist"); err == nil {
		_, errRaw := fs.Stat(dist, "index.html")
		_, errPacked := fs.Stat(dist, "index.html.gz")
		if errRaw == nil || errPacked == nil {
			return spaHandler{dist: dist, static: &staticFiles{dist: dist}, brand: b, head: opts}
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w,
			"frontend not embedded in this binary: build with `cd web && npm run build && go build -tags embedweb ./...`",
			http.StatusNotImplemented)
	})
}

type spaHandler struct {
	dist   fs.FS
	static *staticFiles
	brand  *brand.Brand
	head   HeadOptions

	publicURL PublicURLFunc
}

// ServeHTTP serves a real static asset when the request path matches
// one, and falls back to dist/index.html otherwise: the standard
// single-page-app pattern, needed because every client-side route
// (/apps, /apps/foo, /apps/foo/env, ...) has no matching file on disk,
// only the app shell that renders them.
func (h spaHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	setDashboardSecurityHeaders(w.Header(), h.head.CSP)
	// Emailed links open these; older ones still carry the token in the query.
	if p := strings.TrimSuffix(r.URL.Path, "/"); p == "/accept-invite" || p == "/reset-password" {
		w.Header().Set("Referrer-Policy", "no-referrer")
	}
	if r.URL.Path == manifestPath {
		serveManifest(w, h.brand)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name == "" || name == "index.html" || !h.static.exists(name) {
		// A missing hashed asset must 404, not fall back to HTML: a stale
		// index.html would otherwise cache a text/html body as a script.
		if strings.HasPrefix(name, assetsPrefix) {
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
			return
		}
		h.serveIndex(w, r)
		return
	}
	h.static.serve(w, r, name)
}

func (h spaHandler) serveIndex(w http.ResponseWriter, r *http.Request) {
	page, err := h.static.readFile("index.html")
	if err != nil {
		http.Error(w, "index.html unavailable", http.StatusInternalServerError)
		return
	}
	var authMeta string
	if hook, ok := r.Context().Value(shellHookKey{}).(ShellHook); ok {
		meta, handled := hook(w, r)
		if handled {
			return
		}
		authMeta = meta
	}
	body := injectBrandHead(page, h.brand, r, h.head, h.publicURL)
	if h.head.GTMID != "" {
		// The tag depends on the privacy headers, so shared caches must key on them.
		w.Header().Add("Vary", "DNT, Sec-GPC")
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if authMeta != "" {
		// Per user body: never stored and never revalidated from a cache.
		body = injectAuthMeta(body, authMeta)
		w.Header().Set("Cache-Control", "private, no-store")
	} else {
		w.Header().Set("Cache-Control", cacheRevalidate)
		w.Header().Set("ETag", bodyETag(body))
	}
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(body))
}

// DashboardCSP mirrors internal/api's contentSecurityPolicy; img-src also
// allows https: because bundled docs pages embed remote badge images.
const DashboardCSP = "default-src 'self'; " +
	"script-src 'self'; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: https:; " +
	"font-src 'self' data:; " +
	"connect-src 'self'; " +
	"object-src 'none'; " +
	"base-uri 'self'; " +
	"form-action 'self'; " +
	"frame-ancestors 'none'"

// setDashboardSecurityHeaders guards the HTML document itself: the API's
// header middleware never wraps this handler, so without it the dashboard
// could be framed (clickjacking) and ran with no CSP at all.
func setDashboardSecurityHeaders(h http.Header, csp string) {
	if csp == "" {
		csp = DashboardCSP
	}
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	h.Set("Content-Security-Policy", csp)
	h.Set("Permissions-Policy", dashboardPermissionsPolicy)
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
}

// dashboardPermissionsPolicy mirrors internal/api's permissionsPolicy.
const dashboardPermissionsPolicy = "camera=(), microphone=(), geolocation=(), payment=(), usb=(), clipboard-write=(self)"
