package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"strconv"
	"sync"

	"golang.org/x/crypto/bcrypt"

	"github.com/glincker/levelrail/internal/statuspage"
)

const (
	statusPasswordMin = 8
	// statusPasswordMax is the longest input bcrypt accepts.
	statusPasswordMax = 72
	// statusPasswordPerMinute bounds password guesses from one address.
	statusPasswordPerMinute = 10
)

// statusPasswordGate rate limits guesses and remembers the last accepted
// password so feed readers do not cost a bcrypt round per request.
type statusPasswordGate struct {
	mu       sync.Mutex
	accepted map[string][sha256.Size]byte // by page ID, "" for the default page
	attempts *apiRateLimiter
}

func (g *statusPasswordGate) limiter() *apiRateLimiter {
	// ref: b9553595ddeb
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.attempts == nil {
		g.attempts = newAPIRateLimiter(statusPasswordPerMinute)
	}
	return g.attempts
}

// statusAccess applies the public page password with HTTP Basic auth, which
// browsers and feed readers both speak. The user name is ignored. protected
// reports that a password is set; ok is false when a response was written.
func (rt *Router) statusAccess(w http.ResponseWriter, r *http.Request) (protected, ok bool) {
	s, err := rt.statusPage.GetStatusPageSettings(r.Context())
	if err != nil {
		rt.logger.Error("api: public status: read password setting failed", "error", err.Error())
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return false, false
	}
	return rt.statusPasswordAccess(w, r, statuspage.DefaultPageID, s.PasswordHash, "Status page")
}

// statusPasswordAccess is statusAccess for one page's password hash.
func (rt *Router) statusPasswordAccess(w http.ResponseWriter, r *http.Request, pageID, hash, realm string) (protected, ok bool) {
	if hash == "" {
		return false, true
	}
	_, password, sent := r.BasicAuth()
	if sent {
		key := sha256.Sum256([]byte(hash + "\x00" + password))
		g := &rt.statusHost.gate
		g.mu.Lock()
		last, seen := g.accepted[pageID]
		known := seen && subtle.ConstantTimeCompare(last[:], key[:]) == 1
		g.mu.Unlock()
		if known {
			return true, true
		}
		if allowed, retry := g.limiter().allow("status-password|" + clientIP(r)); !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
			http.Error(w, "too many attempts", http.StatusTooManyRequests)
			return true, false
		}
		if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil {
			g.mu.Lock()
			if g.accepted == nil {
				g.accepted = map[string][sha256.Size]byte{}
			}
			g.accepted[pageID] = key
			g.mu.Unlock()
			return true, true
		}
	}
	w.Header().Set("WWW-Authenticate", `Basic realm="`+realm+`", charset="UTF-8"`)
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, "password required", http.StatusUnauthorized)
	return true, false
}
