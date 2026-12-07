package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// errCodeTokenTTLTooLong is the typed refusal for a ttl above tokens.max_ttl.
const errCodeTokenTTLTooLong = "token_ttl_exceeds_max" //nolint:gosec // error code, not a credential

const minTokenTTL = time.Minute

// parseTokenTTL returns the requested short lifetime, 0 when none was asked
// for. On a bad or over-cap value it writes the response and returns false.
func (rt *Router) parseTokenTTL(w http.ResponseWriter, r *http.Request, req createTokenRequest) (time.Duration, bool) {
	// ref: 6e5a55d59c93
	raw := strings.TrimSpace(req.TTL)
	if raw == "" {
		return 0, true
	}
	if req.ExpiresInDays != 0 || req.NoExpiry {
		writeError(w, http.StatusBadRequest, "ttl cannot be combined with expires_in_days or no_expiry")
		return 0, false
	}
	ttl, err := time.ParseDuration(raw)
	if err != nil || ttl < minTokenTTL {
		writeError(w, http.StatusBadRequest, "ttl must be a duration of at least 1m, such as 15m or 2h")
		return 0, false
	}
	limit := rt.tokenMaxTTL(r)
	if ttl > limit {
		writeCodedError(w, http.StatusBadRequest, errCodeTokenTTLTooLong, "ttl exceeds the server limit tokens.max_ttl ("+limit.String()+"): ask for "+limit.String()+" or less")
		return 0, false
	}
	return ttl, true
}

func (rt *Router) tokenMaxTTL(r *http.Request) time.Duration {
	svc := rt.runtimeSettings
	if svc == nil {
		svc = runtimesettings.New(nil, func(string) (string, bool) { return "", false })
	}
	return svc.Duration(r.Context(), runtimesettings.KeyTokensMaxTTL)
}
