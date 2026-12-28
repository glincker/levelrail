package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tokenhash"
)

const (
	auditActionTLSCalendarTokenCreate = "tls_calendar.token_create"
	auditActionTLSCalendarTokenRevoke = "tls_calendar.token_revoke"

	tlsCalendarFeedPrefix  = "/api/v1/hooks/tls-calendar/"
	tlsCalendarTokenPrefix = "lrcal_"
	maxTLSCalendarBody     = 4 << 10
	maxTLSCalendarName     = 80
	// A feed token is 32 random bytes in base64 plus the prefix; anything longer is junk.
	maxTLSCalendarTokenLen = 128
	tlsCalendarTouchEvery  = time.Hour
)

// tlsCalendarStore is reached by type assertion so the Store interface does not grow.
type tlsCalendarStore interface {
	CreateTLSCalendarToken(ctx context.Context, t store.TLSCalendarToken) error
	ListTLSCalendarTokens(ctx context.Context) ([]store.TLSCalendarToken, error)
	RevokeTLSCalendarToken(ctx context.Context, id string, now time.Time) (bool, error)
	TouchTLSCalendarToken(ctx context.Context, id string, now time.Time) error
}

type tlsCalendarTokenResource struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Scope      string     `json:"scope"`
	CreatedAt  time.Time  `json:"created_at"`
	CreatedBy  string     `json:"created_by,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// tlsCalendarTokenCreated carries the plaintext once; it is never readable again.
type tlsCalendarTokenCreated struct {
	tlsCalendarTokenResource
	Token string `json:"token"`
	Path  string `json:"path"`
}

type tlsCalendarCreateRequest struct {
	Name  string `json:"name"`
	Scope string `json:"scope"`
}

// tlsCalendarLimiters holds each router's feed limiter.
var tlsCalendarLimiters sync.Map

func (rt *Router) tlsCalendarLimiter() *apiRateLimiter {
	// ref: 46844e7a009a
	if l, ok := tlsCalendarLimiters.Load(rt); ok {
		return l.(*apiRateLimiter)
	}
	l := newAPIRateLimiter(1)
	l.source = func() int {
		return rt.runtimeSettings.Int(context.Background(), runtimesettings.KeyTLSCalendarRatePerMin)
	}
	actual, _ := tlsCalendarLimiters.LoadOrStore(rt, l)
	return actual.(*apiRateLimiter)
}

func (rt *Router) registerTLSCalendarRoutes(mux *http.ServeMux) {
	// ref: 3b7d1e04a9c2
	mux.HandleFunc("GET /api/v1/hooks/tls-calendar/{token}", rt.handleTLSCalendarFeed)
	// Lists certificate expiry calendar links.
	mux.HandleFunc("GET /api/v1/tls/calendar/tokens", rt.requireAbility(AbilityRoot, rt.handleListTLSCalendarTokens))
	// Creates a certificate expiry calendar link.
	mux.HandleFunc("POST /api/v1/tls/calendar/tokens", rt.requireAbility(AbilityRoot, rt.writeBudget(rt.handleCreateTLSCalendarToken)))
	// Revokes a certificate expiry calendar link.
	mux.HandleFunc("DELETE /api/v1/tls/calendar/tokens/{id}", rt.requireAbility(AbilityRoot, rt.writeBudget(rt.handleRevokeTLSCalendarToken)))
	mux.HandleFunc("POST /api/v1/tls/digest/test", rt.requireAbility(AbilityRoot, rt.writeBudget(rt.handleTestTLSDigest)))
}

func (rt *Router) tlsCalendarTokens(w http.ResponseWriter) (tlsCalendarStore, bool) {
	s, ok := rt.domainTLSCert.(tlsCalendarStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "this store does not support the certificate calendar")
	}
	return s, ok
}

func tlsCalendarResource(t store.TLSCalendarToken) tlsCalendarTokenResource {
	r := tlsCalendarTokenResource{ID: t.ID, Name: t.Name, Scope: t.Scope, CreatedAt: t.CreatedAt, CreatedBy: t.CreatedBy}
	if !t.LastUsedAt.IsZero() {
		used := t.LastUsedAt
		r.LastUsedAt = &used
	}
	return r
}

func (rt *Router) handleListTLSCalendarTokens(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.tlsCalendarTokens(w)
	if !ok {
		return
	}
	tokens, err := s.ListTLSCalendarTokens(r.Context())
	if err != nil {
		rt.internalError(w, "api: list calendar tokens failed", err)
		return
	}
	out := make([]tlsCalendarTokenResource, 0, len(tokens))
	for _, t := range tokens {
		out = append(out, tlsCalendarResource(t))
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": out})
}

func (rt *Router) handleCreateTLSCalendarToken(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.tlsCalendarTokens(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[tlsCalendarCreateRequest](w, r, maxTLSCalendarBody)
	if !ok {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Scope == "" {
		req.Scope = tlsCalendarScopeCounts
	}
	if req.Name == "" || len(req.Name) > maxTLSCalendarName || (req.Scope != tlsCalendarScopeNames && req.Scope != tlsCalendarScopeCounts) {
		writeError(w, http.StatusBadRequest, "give the feed a name of up to 80 characters and a scope of names or counts")
		return
	}
	plain, err := randomToken()
	if err != nil {
		rt.internalError(w, "api: calendar token: generate failed", err)
		return
	}
	plain = tlsCalendarTokenPrefix + plain
	id, err := randomOpaqueID("cal_")
	if err != nil {
		rt.internalError(w, "api: calendar token: generate id failed", err)
		return
	}
	_, actorID, _, _ := rt.currentActor(r)
	t := store.TLSCalendarToken{ID: id, Name: req.Name, TokenHash: hashToken(plain), Scope: req.Scope, CreatedAt: time.Now().UTC(), CreatedBy: actorID}
	if err := s.CreateTLSCalendarToken(r.Context(), t); err != nil {
		rt.internalError(w, "api: calendar token: save failed", err)
		return
	}
	rt.auditTLSCalendar(r, auditActionTLSCalendarTokenCreate, t, http.StatusCreated)
	writeJSON(w, http.StatusCreated, tlsCalendarTokenCreated{
		tlsCalendarTokenResource: tlsCalendarResource(t), Token: plain, Path: tlsCalendarFeedPrefix + plain,
	})
}

func (rt *Router) handleRevokeTLSCalendarToken(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.tlsCalendarTokens(w)
	if !ok {
		return
	}
	id := r.PathValue("id")
	tokens, err := s.ListTLSCalendarTokens(r.Context())
	if err != nil {
		rt.internalError(w, "api: calendar token: read failed", err)
		return
	}
	// Read the row first so the audit entry carries its name and scope.
	var row store.TLSCalendarToken
	for _, t := range tokens {
		if t.ID == id {
			row = t
		}
	}
	found := false
	if row.ID != "" {
		if found, err = s.RevokeTLSCalendarToken(r.Context(), id, time.Now().UTC()); err != nil {
			rt.internalError(w, "api: calendar token: revoke failed", err)
			return
		}
	}
	if !found {
		writeError(w, http.StatusNotFound, "feed token not found")
		return
	}
	rt.auditTLSCalendar(r, auditActionTLSCalendarTokenRevoke, row, http.StatusNoContent)
	w.WriteHeader(http.StatusNoContent)
}

// auditTLSCalendar records the token id, name and scope, never the token or its hash.
func (rt *Router) auditTLSCalendar(r *http.Request, action string, t store.TLSCalendarToken, status int) {
	rt.auditTLSCalendarDetail(r, action, map[string]string{"token_id": t.ID, "name": t.Name, "scope": t.Scope}, status)
}

func (rt *Router) auditTLSCalendarDetail(r *http.Request, action string, fields map[string]string, status int) {
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: calendar audit id failed", slog.String("error", err.Error()))
		return
	}
	actorType, actorID, actorName, _ := rt.currentActor(r)
	detail, _ := json.Marshal(fields)
	entry := store.AuditEntry{
		ID: id, ActorType: actorType, ActorID: actorID, ActorName: actorName, Ability: AbilityRoot,
		Method: r.Method, Path: r.URL.Path, StatusCode: status, RemoteAddr: clientIP(r),
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action: action, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: save calendar audit entry failed", slog.String("error", err.Error()))
	}
}

// matchTLSCalendarToken compares against every stored hash in constant time, so the
// answer for a wrong token never depends on which stored token it resembles.
func matchTLSCalendarToken(tokens []store.TLSCalendarToken, presented string) (store.TLSCalendarToken, bool) {
	sum := []byte(tokenhash.Sum(presented))
	var hit store.TLSCalendarToken
	found := 0
	for _, t := range tokens {
		if subtle.ConstantTimeCompare(sum, []byte(t.TokenHash)) == 1 {
			hit, found = t, 1
		}
	}
	return hit, found == 1
}

// handleTLSCalendarFeed serves the ICS feed. The token is the only credential, so every
// failure is the same 404 and each client address is rate limited.
func (rt *Router) handleTLSCalendarFeed(w http.ResponseWriter, r *http.Request) {
	if ok, retry := rt.tlsCalendarLimiter().allow(clientIP(r)); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		writeError(w, http.StatusTooManyRequests, "too many requests")
		return
	}
	s, ok := rt.domainTLSCert.(tlsCalendarStore)
	if !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	presented := r.PathValue("token")
	tokens, err := s.ListTLSCalendarTokens(r.Context())
	if err != nil {
		rt.internalError(w, "api: calendar feed: list tokens failed", err)
		return
	}
	if len(presented) > maxTLSCalendarTokenLen {
		presented = ""
	}
	tok, ok := matchTLSCalendarToken(tokens, presented)
	if !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if !rt.tlsCalendarCreatorValid(r.Context(), tok) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	now := time.Now().UTC()
	// Polling calendars would otherwise write on every fetch.
	if now.Sub(tok.LastUsedAt) >= tlsCalendarTouchEvery {
		if err := s.TouchTLSCalendarToken(context.WithoutCancel(r.Context()), tok.ID, now); err != nil {
			rt.logger.Warn("api: calendar feed: touch token failed", slog.String("error", err.Error()))
		}
	}
	events, err := rt.tlsExpiryEvents(r.Context(), now)
	if err != nil {
		rt.internalError(w, "api: calendar feed: list expiries failed", err)
		return
	}
	key, err := rt.tlsCalendarUIDKey(r.Context())
	if err != nil {
		rt.internalError(w, "api: calendar feed: read key failed", err)
		return
	}
	body := renderTLSCalendar(events, tok.Scope, rt.tlsCalendarAlarmDays(r.Context()), now, key)
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	_, _ = w.Write([]byte(body))
}

// tlsCalendarAlarmDays reads the reminder days, largest first, ignoring bad entries.
func (rt *Router) tlsCalendarAlarmDays(ctx context.Context) []int {
	var out []int
	for _, s := range rt.runtimeSettings.List(ctx, runtimesettings.KeyTLSCalendarAlarmDays) {
		if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && n >= 0 && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(out)))
	return out
}

// tlsExpiryEvents lists every certificate expiry the server knows: library, uploaded,
// automatic and the internal CA root. A source that is missing is skipped.
func (rt *Router) tlsExpiryEvents(ctx context.Context, now time.Time) ([]tlsExpiryEvent, error) {
	var out []tlsExpiryEvent
	if lib, ok := rt.domainTLSCert.(tlsLibraryStore); ok {
		certs, err := lib.ListTLSLibraryCerts(ctx)
		if err != nil {
			return nil, err
		}
		for _, c := range certs {
			out = append(out, tlsExpiryEvent{
				Kind: "library", Key: c.ID, Name: c.Name, Hosts: c.Active.SANs, NotAfter: c.Active.NotAfter,
				Renew: "Renew: upload a new version of this certificate in Domains, Certificates, own certificates.",
			})
		}
	}
	if rt.domainTLSCert != nil {
		uploads, err := rt.domainTLSCert.ListDomainTLSCerts(ctx)
		if err != nil {
			return nil, err
		}
		for _, u := range uploads {
			out = append(out, tlsExpiryEvent{
				Kind: "custom", Key: u.Domain, Name: u.Domain, Hosts: []string{u.Domain}, NotAfter: u.ExpiresAt,
				Renew: "Renew: upload a replacement certificate for this domain.",
			})
		}
	}
	if rt.certs != nil {
		infos, err := alerting.ListCertificates(ctx, rt.certs, alerting.DefaultCertExpiryWarningWindow, now, rt.logger)
		if err != nil {
			return nil, err
		}
		for _, c := range infos {
			if c.Custom || c.Internal {
				continue
			}
			hosts := c.SANs
			if len(hosts) == 0 {
				hosts = []string{c.Domain}
			}
			out = append(out, tlsExpiryEvent{
				Kind: "acme", Key: c.Domain, Name: c.Domain, Hosts: hosts, NotAfter: c.NotAfter,
				Renew: "Renews automatically; if it does not, renew it from Domains, Certificates.",
			})
		}
	}
	if reader, ok := rt.certs.(certStorageReader); ok {
		if v, err := reader.GetCertStorageValue(ctx, internalCARootKey); err == nil {
			if ca, perr := parseInternalCA(v.Value); perr == nil {
				out = append(out, tlsExpiryEvent{
					Kind: "internal_ca", Key: "root", Name: "Internal CA root", NotAfter: ca.NotAfter,
					Renew: "Replace the internal CA root, then trust the new root on every device.",
				})
			}
		}
	}
	out = slices.DeleteFunc(out, func(e tlsExpiryEvent) bool { return e.NotAfter.IsZero() })
	sort.SliceStable(out, func(i, j int) bool { return out[i].NotAfter.Before(out[j].NotAfter) })
	return out, nil
}

// tlsCalendarUIDKey is a stored random key, so event ids survive restarts and replicas agree.
func (rt *Router) tlsCalendarUIDKey(ctx context.Context) ([]byte, error) {
	s, ok := rt.domainTLSCert.(interface {
		TLSCalendarUIDKey(ctx context.Context) ([]byte, error)
	})
	if !ok {
		return nil, errors.New("this store does not keep a calendar key")
	}
	return s.TLSCalendarUIDKey(ctx)
}

// tlsCalendarCreatorValid ends a feed when its creator is gone or no longer holds root.
func (rt *Router) tlsCalendarCreatorValid(ctx context.Context, t store.TLSCalendarToken) bool {
	if t.CreatedBy == "" {
		return true
	}
	if u, err := rt.auth.GetUserByID(ctx, t.CreatedBy); err == nil {
		return hasAbility(u.Abilities, AbilityRoot)
	}
	if rec, err := rt.tokens.GetAPITokenByID(ctx, t.CreatedBy); err == nil {
		now := time.Now()
		if rec.RevokedAt != nil || (rec.ExpiresAt != nil && !rec.ExpiresAt.After(now)) {
			return false
		}
		return hasAbility(rt.clampToOwnerAbilities(ctx, rec.OwnerUserID, rec.Abilities), AbilityRoot)
	}
	return false
}
