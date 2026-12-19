// Package probemark tags the platform's own HTTP probes with a single-use
// secret, so the ingress does not count them as traffic or wake an app.
package probemark

import (
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"strings"
	"sync"
)

// Header carries the nonce; it is stripped by the ingress before any upstream.
const Header = "X-Platform-Probe"

var (
	mu      sync.Mutex
	pending = map[string]string{}
)

// Transport marks every request sent through base for the life of that round trip.
func Transport(base http.RoundTripper) http.RoundTripper { return transport{base} }

type transport struct{ base http.RoundTripper }

func (t transport) RoundTrip(req *http.Request) (*http.Response, error) {
	// ref: d9512f5ce211
	marked, release := Mark(req)
	defer release()
	return t.base.RoundTrip(marked)
}

// Mark returns a marked copy of req and a func that revokes the mark.
func Mark(req *http.Request) (*http.Request, func()) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return req, func() {}
	}
	nonce := hex.EncodeToString(b[:])
	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	out := req.Clone(req.Context())
	out.Header.Set(Header, nonce)
	mu.Lock()
	pending[nonce] = hostname(host)
	mu.Unlock()
	return out, func() {
		mu.Lock()
		delete(pending, nonce)
		mu.Unlock()
	}
}

// Peek reports whether r carries a live mark for its own host without spending
// it, so a handler in front can step aside and leave the probe to its answerer.
func Peek(r *http.Request) bool {
	nonce := r.Header.Get(Header)
	if nonce == "" {
		return false
	}
	mu.Lock()
	defer mu.Unlock()
	host, ok := pending[nonce]
	return ok && host == hostname(r.Host)
}

// Consume reports whether r is a live probe for its own host, spending the
// mark and removing the header either way.
func Consume(r *http.Request) bool {
	nonce := r.Header.Get(Header)
	if nonce == "" {
		return false
	}
	r.Header.Del(Header)
	mu.Lock()
	defer mu.Unlock()
	host, ok := pending[nonce]
	if !ok || host != hostname(r.Host) {
		return false
	}
	delete(pending, nonce)
	return true
}

func hostname(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		hostport = h
	}
	return strings.ToLower(strings.TrimSuffix(hostport, "."))
}
