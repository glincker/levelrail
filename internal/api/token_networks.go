package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/accesspolicy"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// errCodeTokenIPNotAllowed is the 403 code for a token used from outside its networks.
	errCodeTokenIPNotAllowed = "token_ip_not_allowed" //nolint:gosec // error code, not a credential
	errCodeInvalidNetworks   = "invalid_networks"
	// errCodeTokenNetworksUnavailable fails closed when the allow-list cannot be read.
	errCodeTokenNetworksUnavailable = "token_networks_unavailable" //nolint:gosec // error code, not a credential
	auditActionTokenNetworks        = "token.networks_set"         //nolint:gosec // audit action name
)

// tokenNetworkStore keeps per-token network allow-lists. *store.DB satisfies it.
type tokenNetworkStore interface {
	SetAPITokenNetworks(ctx context.Context, tokenID string, networks []string) error
	GetAPITokenNetworks(ctx context.Context, tokenID string) ([]string, error)
	ListAPITokenNetworks(ctx context.Context) (map[string][]string, error)
}

func (rt *Router) tokenNetworkDB() tokenNetworkStore {
	s, _ := rt.tokens.(tokenNetworkStore)
	return s
}

// normalizeTokenNetworks validates CIDRs or addresses and returns them in canonical masked form.
func normalizeTokenNetworks(in []string) ([]string, error) {
	prefixes, err := accesspolicy.ParseAllowlist(in)
	if err != nil {
		return nil, fmt.Errorf("allowed_networks: %w", err)
	}
	if len(prefixes) == 0 {
		return nil, nil
	}
	if len(prefixes) > maxAllowlistLength {
		return nil, fmt.Errorf("allowed_networks holds at most %d entries", maxAllowlistLength)
	}
	out := make([]string, 0, len(prefixes))
	for _, p := range prefixes {
		out = append(out, p.String())
	}
	return out, nil
}

func (rt *Router) listTokenNetworks(ctx context.Context) (map[string][]string, error) {
	s := rt.tokenNetworkDB()
	if s == nil {
		return nil, nil
	}
	m, err := s.ListAPITokenNetworks(ctx)
	if err != nil {
		return nil, fmt.Errorf("api: list tokens: networks: %w", err)
	}
	return m, nil
}

func (rt *Router) copyTokenNetworks(ctx context.Context, fromID, toID string) error {
	s := rt.tokenNetworkDB()
	if s == nil {
		return nil
	}
	list, err := s.GetAPITokenNetworks(ctx, fromID)
	if err != nil {
		return fmt.Errorf("read token networks: %w", err)
	}
	if len(list) == 0 {
		return nil
	}
	if err := s.SetAPITokenNetworks(ctx, toID, list); err != nil {
		return fmt.Errorf("copy token networks: %w", err)
	}
	return nil
}

// saveTokenNetworks stores a new token's allow-list, revoking the token when that fails so none is left unrestricted.
func (rt *Router) saveTokenNetworks(w http.ResponseWriter, r *http.Request, tokenID, engineID string, networks []string) bool {
	if len(networks) == 0 {
		return true
	}
	s := rt.tokenNetworkDB()
	var err error
	if s == nil {
		err = errors.New("store lacks token networks")
	} else {
		err = s.SetAPITokenNetworks(r.Context(), tokenID, networks)
	}
	if err == nil {
		return true
	}
	if rerr := rt.authLib.tokens.RevokeToken(r.Context(), engineID); rerr != nil {
		rt.logger.Error("api: create token: revoke after failed networks", slog.String("token_id", tokenID), slog.String("error", rerr.Error()))
	}
	if rerr := rt.tokens.RevokeAPIToken(r.Context(), tokenID); rerr != nil {
		rt.logger.Error("api: create token: revoke mirror after failed networks", slog.String("token_id", tokenID), slog.String("error", rerr.Error()))
	}
	rt.internalError(w, "api: create token: save networks", err, slog.String("token_id", tokenID))
	return false
}

// requestTokenSecret is the bearer token, or the Basic password a Loki or git client sends it in.
func requestTokenSecret(r *http.Request) (string, bool) {
	if raw, ok := bearerToken(r); ok {
		return raw, true
	}
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Authorization")), "basic ") {
		if _, pass, ok := r.BasicAuth(); ok && pass != "" {
			return pass, true
		}
	}
	return "", false
}

// tokenNetworkMiddleware refuses a token used from outside its allowed networks, on every route.
// The address comes from policyClientAddr, so X-Forwarded-For counts only from a trusted proxy.
// An unknown token is the handler's 401 to give; any other lookup failure fails closed.
func (rt *Router) tokenNetworkMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := rt.tokenNetworkDB()
		raw, ok := requestTokenSecret(r)
		if s == nil || !ok {
			next.ServeHTTP(w, r)
			return
		}
		rec, err := rt.lookupBearerToken(r.Context(), raw)
		if errors.Is(err, store.ErrAPITokenNotFound) {
			next.ServeHTTP(w, r)
			return
		}
		if err != nil {
			rt.logger.Error("api: token lookup failed for network check, refusing", slog.String("error", err.Error()))
			writeCodedError(w, http.StatusServiceUnavailable, errCodeTokenNetworksUnavailable, "the token's allowed networks could not be checked")
			return
		}
		list, err := s.GetAPITokenNetworks(r.Context(), rec.ID)
		if err != nil {
			rt.logger.Error("api: token networks unavailable, refusing", slog.String("token_id", rec.ID), slog.String("error", err.Error()))
			writeCodedError(w, http.StatusServiceUnavailable, errCodeTokenNetworksUnavailable, "the token's allowed networks could not be checked")
			return
		}
		if len(list) > 0 && !tokenAddrAllowed(list, policyClientAddr(r)) {
			rt.logger.Warn("api: token used outside its allowed networks", slog.String("token_id", rec.ID))
			writeCodedError(w, http.StatusForbidden, errCodeTokenIPNotAllowed, "this token is not allowed from your network address")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// tokenAddrAllowed fails closed on a stored entry that no longer parses.
func tokenAddrAllowed(list []string, addr netip.Addr) bool {
	prefixes, err := accesspolicy.ParseAllowlist(list)
	if err != nil || len(prefixes) == 0 {
		return false
	}
	return accesspolicy.AddrInNetworks(prefixes, addr)
}

type setTokenNetworksRequest struct {
	AllowedNetworks []string `json:"allowed_networks"`
}

// handleSetTokenNetworks handles PUT /api/v1/auth/tokens/{id}/networks. Session only like every
// token change; an empty list lifts the limit. The caller must own the token unless they hold root.
func (rt *Router) handleSetTokenNetworks(w http.ResponseWriter, r *http.Request) {
	var req setTokenNetworksRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	networks, err := normalizeTokenNetworks(req.AllowedNetworks)
	if err != nil {
		writeCodedError(w, http.StatusBadRequest, errCodeInvalidNetworks, err.Error())
		return
	}
	id := r.PathValue("id")
	callerID, _ := rt.currentSessionUserID(r)
	rec, err := rt.tokens.GetAPITokenByID(r.Context(), id)
	if err == nil && rec.RevokedAt != nil {
		err = store.ErrAPITokenNotFound
	}
	if err == nil && !rt.callerIsAdmin(r) && rec.OwnerUserID != callerID {
		err = store.ErrAPITokenNotFound
	}
	if errors.Is(err, store.ErrAPITokenNotFound) {
		writeError(w, http.StatusNotFound, "token not found")
		return
	}
	s := rt.tokenNetworkDB()
	if err == nil && s == nil {
		err = errors.New("store lacks token networks")
	}
	if err != nil {
		rt.internalError(w, "api: set token networks: load failed", err, slog.String("token_id", id))
		return
	}
	if err := s.SetAPITokenNetworks(r.Context(), id, networks); err != nil {
		rt.internalError(w, "api: set token networks failed", err, slog.String("token_id", id))
		return
	}
	rt.saveActionAudit(r.Context(), r, auditActionTokenNetworks, auditActorSession, callerID, http.StatusOK,
		map[string]any{"token_id": id, "networks": networks})
	writeJSON(w, http.StatusOK, setTokenNetworksRequest{AllowedNetworks: networks})
}

// saveActionAudit writes one audit row with a named action and a detail object; never put a secret in detail.
func (rt *Router) saveActionAudit(ctx context.Context, r *http.Request, action, actorType, actorID string, status int, detail map[string]any) {
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: audit id failed", slog.String("action", action), slog.String("error", err.Error()))
		return
	}
	raw, _ := json.Marshal(detail)
	entry := store.AuditEntry{
		ID: id, ActorType: actorType, ActorID: actorID, ActorName: rt.auditActorName(ctx, actorType, actorID, ""),
		Ability: AbilityWrite, Method: r.Method, Path: r.URL.Path, StatusCode: status, RemoteAddr: clientIP(r),
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action: action, Detail: strings.TrimSpace(string(raw)),
	}
	if err := rt.auditLog.SaveAuditEntry(ctx, entry); err != nil {
		rt.logger.Warn("api: save audit failed", slog.String("action", action), slog.String("error", err.Error()))
	}
}
