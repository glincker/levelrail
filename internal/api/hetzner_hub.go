package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/hetznerhub"
	"github.com/glincker/levelrail/internal/hubs"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	hetznerHubID       = "hetzner"
	hetznerCacheKind   = "hetzner_inventory"
	hetznerPageDefault = 50
	hetznerPageCeiling = 500
	hetznerDefaultTTL  = 60
)

// HetznerHubService is what the Hetzner hub routes need.
type HetznerHubService interface {
	Status(ctx context.Context) (hetznerhub.Status, error)
	ConnectWith(ctx context.Context, token string, allowNarrower bool) (hetznerhub.Status, error)
	Recheck(ctx context.Context) (hetznerhub.Status, error)
	Disconnect(ctx context.Context) error
	Inventory(ctx context.Context, kind string) ([]hetznerhub.Item, error)
	ServerAction(ctx context.Context, id, verb string) (hetznerhub.Action, error)
	DeleteServer(ctx context.Context, id string) (hetznerhub.Action, error)
	GetAction(ctx context.Context, id string) (hetznerhub.Action, error)
	SetServerLabels(ctx context.Context, id string, labels map[string]string) (map[string]string, error)
	GetServer(ctx context.Context, id string) (hetznerhub.Item, error)
	GetFirewall(ctx context.Context, id string) (hetznerhub.Firewall, error)
	SetFirewallRules(ctx context.Context, id string, rules []hetznerhub.FirewallRule) ([]hetznerhub.Action, error)
}

type hetznerConnectRequest struct {
	Token         string `json:"token"`
	AllowNarrower bool   `json:"allow_narrower"`
}

type hetznerInventoryPage struct {
	Kind   string            `json:"kind"`
	Items  []hetznerhub.Item `json:"items"`
	Total  int               `json:"total"`
	Limit  int               `json:"limit"`
	Offset int               `json:"offset"`
}

func (rt *Router) hetznerHubOr501(w http.ResponseWriter) (HetznerHubService, bool) {
	// ref: 23242b92aefb
	if rt.hetznerHub == nil {
		writeError(w, http.StatusNotImplemented, "hetzner is not configured on this control plane (no master key set)")
		return nil, false
	}
	return rt.hetznerHub, true
}

func (rt *Router) hetznerHubError(w http.ResponseWriter, msg string, err error) {
	switch {
	case errors.Is(err, hubs.ErrRestoreFailed):
		rt.logger.Error(msg, slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, hubs.ErrRestoreFailed.Error())
	case errors.Is(err, hubs.ErrTokenNarrower):
		writeTokenNarrower(w, err)
	case errors.Is(err, hetznerhub.ErrEmptyToken), errors.Is(err, hetznerhub.ErrMalformedToken), errors.Is(err, hetznerhub.ErrInvalidToken):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, hetznerhub.ErrNotConnected):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, hetznerhub.ErrForbidden):
		writeError(w, http.StatusBadGateway, "the stored hetzner token cannot read this, check its permissions")
	case errors.Is(err, hetznerhub.ErrRateLimited):
		writeError(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, hetznerhub.ErrUnreachable):
		writeError(w, http.StatusBadGateway, "hetzner could not be reached, try again later")
	default:
		rt.internalError(w, msg, err)
	}
}

func (rt *Router) handleGetHetznerHub(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.hetznerHubOr501(w)
	if !ok {
		return
	}
	st, err := hub.Status(r.Context())
	if err != nil {
		rt.hetznerHubError(w, "api: get hetzner hub", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (rt *Router) handlePutHetznerHub(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.hetznerHubOr501(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[hetznerConnectRequest](w, r, 1<<14)
	if !ok {
		return
	}
	st, err := hub.ConnectWith(r.Context(), req.Token, req.AllowNarrower)
	// A rotation that stored the token is audited even when the reply below is an error.
	if st.Rotated {
		rt.auditHubRotate(r, "hetzner", req.AllowNarrower, err)
	}
	if err != nil {
		rt.hetznerHubError(w, "api: connect hetzner hub", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (rt *Router) handleRecheckHetznerHub(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.hetznerHubOr501(w)
	if !ok {
		return
	}
	st, err := hub.Recheck(r.Context())
	if err != nil {
		rt.hetznerHubError(w, "api: recheck hetzner hub", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (rt *Router) handleDeleteHetznerHub(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.hetznerHubOr501(w)
	if !ok {
		return
	}
	if err := hub.Disconnect(r.Context()); err != nil {
		rt.internalError(w, "api: disconnect hetzner hub", err)
		return
	}
	st, err := hub.Status(r.Context())
	if err != nil {
		rt.internalError(w, "api: disconnect hetzner hub: status", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// handleHetznerInventory pages one kind of the cached project inventory; an empty page is [] not null.
func (rt *Router) handleHetznerInventory(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.hetznerHubOr501(w)
	if !ok {
		return
	}
	q := r.URL.Query()
	kind := q.Get("kind")
	if !hetznerhub.ValidKind(kind) {
		writeError(w, http.StatusBadRequest, "kind must be one of servers, firewalls, volumes, floating_ips, primary_ips")
		return
	}
	ceiling := rt.listMaxLimit(r.Context(), hetznerPageCeiling)
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > ceiling {
		limit = min(hetznerPageDefault, ceiling)
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	offset = max(offset, 0)
	items, err := hub.Inventory(r.Context(), kind)
	if err != nil {
		rt.hetznerHubError(w, "api: hetzner inventory", err)
		return
	}
	page := hetznerInventoryPage{Kind: kind, Items: []hetznerhub.Item{}, Total: len(items), Limit: limit, Offset: offset}
	if offset < len(items) {
		page.Items = items[offset:min(offset+limit, len(items))]
	}
	writeJSON(w, http.StatusOK, page)
}

func (rt *Router) hetznerTTL(ctx context.Context, _ string) time.Duration {
	secs := hetznerDefaultTTL
	if rt.runtimeSettings != nil {
		secs = rt.runtimeSettings.Int(ctx, runtimesettings.KeyHetznerCacheTTLSecs)
	}
	return time.Duration(max(secs, 0)) * time.Second
}

// hetznerHubSource reads the router field at call time, so a service wired after startup is seen.
type hetznerHubSource struct{ rt *Router }

func (hetznerHubSource) ID() string { return hetznerHubID }

func (hetznerHubSource) InventoryKinds() []string { return hetznerhub.Kinds() }

// Sync and drift stay unsupported: the hub writes only what an operator asks for.
func (hetznerHubSource) Sync(context.Context) error { return hubs.ErrUnsupported }

func (hetznerHubSource) Drift(context.Context) (int, error) { return 0, hubs.ErrUnsupported }

// Status reads the stored check only and never calls Hetzner.
func (s hetznerHubSource) Status(ctx context.Context, full bool) hubStatus {
	out := hubStatus{ID: hetznerHubID, Status: hubStatusDisconnected}
	if s.rt.hetznerHub == nil {
		return out
	}
	st, err := s.rt.hetznerHub.Status(ctx)
	if err != nil {
		out.Status = hubStatusDegraded
		out.Error = "stored connection could not be read"
		return out
	}
	if !st.Connected {
		return out
	}
	out.Connected, out.Status = true, hubStatusOK
	if full && !st.CheckedAt.IsZero() {
		t := st.CheckedAt.UTC()
		out.CheckedAt = &t
	}
	if st.Check != nil {
		if full {
			out.Features = st.Check.Readable
		}
		if !st.Check.Valid || st.Check.Status != hetznerhub.StatusActive {
			out.Status = hubStatusDegraded
			out.Error = "token check is " + hetznerCheckLabel(st.Check.Status)
		}
	}
	return out
}

func hetznerCheckLabel(status string) string {
	if status == hetznerhub.StatusLimited {
		return status
	}
	return hetznerhub.StatusInvalid
}
