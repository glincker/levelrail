package api

import (
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/authengine"
)

// requestIsHTTPS reports whether the client reached us over TLS, either
// directly or through the embedded Caddy ingress. X-Forwarded-Proto is
// trusted only on a request carrying the in-process ingress marker or from a
// loopback or listed proxy peer, since any remote client can set it.
func requestIsHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	// A verified tunnel connector relays the scheme its edge saw, so the visitor was on TLS.
	if hop := ingressHopOf(r); hop.tunnel && isHTTPSProto(hop.proto) {
		return true
	}
	if !peerIsTrustedProxy(r) {
		return false
	}
	return isHTTPSProto(r.Header.Get("X-Forwarded-Proto"))
}

func isHTTPSProto(header string) bool {
	proto, _, _ := strings.Cut(header, ",")
	return strings.EqualFold(strings.TrimSpace(proto), "https")
}

func peerIsLoopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// proxyHeaders are what a proxy, ingress or connector adds to a request it passes on.
var proxyHeaders = []string{
	"Forwarded", "Via", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Forwarded-Port",
	"X-Forwarded-Server", "X-Real-Ip", "Cf-Connecting-Ip", "Cf-Ray", "True-Client-Ip",
}

// requestIsFromThisHost reports a caller on the server itself, such as an SSH tunnel: a loopback
// peer asking for a loopback name, with no sign that something passed the request on.
func requestIsFromThisHost(r *http.Request) bool {
	hop := ingressHopOf(r)
	if !peerIsLoopback(r) || hop.markerSeen || hop.tunnel || hop.proto != "" || !isLoopbackName(comparableHost(r.Host)) {
		return false
	}
	return !slices.ContainsFunc(proxyHeaders, func(h string) bool { return len(r.Header.Values(h)) > 0 })
}

func isLoopbackName(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// hostSessionCookieName cannot be planted by a sibling subdomain; browsers only
// accept it from this exact host over HTTPS.
const hostSessionCookieName = "__Host-" + sessionCookieName

// hostSessionCookieMiddleware lets every reader keep asking for sessionCookieName:
// the prefixed cookie replaces any unprefixed one, which alone still works.
func hostSessionCookieMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, err := r.Cookie(hostSessionCookieName)
		if err != nil || host.Value == "" {
			next.ServeHTTP(w, r)
			return
		}
		out := r.Clone(r.Context())
		out.Header.Del("Cookie")
		for _, c := range r.Cookies() {
			if c.Name != sessionCookieName && c.Name != hostSessionCookieName {
				out.AddCookie(c)
			}
		}
		out.AddCookie(&http.Cookie{Name: sessionCookieName, Value: host.Value}) //nolint:gosec // request cookie, not a response Set-Cookie
		next.ServeHTTP(w, out)
	})
}

// setSessionCookie writes the session cookie; an empty token clears it.
func setSessionCookie(w http.ResponseWriter, r *http.Request, token string, expires time.Time) {
	c := &http.Cookie{ //nolint:gosec // Secure follows the transport, see requestIsHTTPS
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   authengine.SecureCookieForced() || requestIsHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	}
	if token == "" {
		c.MaxAge = -1
		if c.Secure {
			host := *c //nolint:gosec // copy of c, which sets HttpOnly and SameSite, and Secure is true in this branch
			host.Name = hostSessionCookieName
			http.SetCookie(w, &host) // NOSONAR: Secure is set in this branch
		}
	} else {
		c.Expires = expires
		if c.Secure {
			c.Name = hostSessionCookieName
		}
	}
	http.SetCookie(w, c) // NOSONAR: Secure is set whenever the client connection is HTTPS, see requestIsHTTPS
	if !c.Secure {
		// A leftover prefixed cookie would win over the one just written.
		http.SetCookie(w, &http.Cookie{Name: hostSessionCookieName, Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	}
}
