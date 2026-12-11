package api

import (
	"net"
	"net/http"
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
	} else {
		c.Expires = expires
	}
	http.SetCookie(w, c) // NOSONAR: Secure is set whenever the client connection is HTTPS, see requestIsHTTPS
}
