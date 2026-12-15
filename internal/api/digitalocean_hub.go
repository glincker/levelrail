package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dohub"
	"github.com/glincker/levelrail/internal/hubs"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	digitalOceanHubID       = "digitalocean"
	digitalOceanCacheKind   = "digitalocean_inventory"
	digitalOceanPageDefault = 50
	digitalOceanPageCeiling = 500
	digitalOceanDefaultTTL  = 60
)

// DigitalOceanHubService is what the DigitalOcean hub routes need.
type DigitalOceanHubService interface {
	Status(ctx context.Context) (dohub.Status, error)
	ConnectWith(ctx context.Context, token string, allowNarrower bool) (dohub.Status, error)
	Recheck(ctx context.Context) (dohub.Status, error)
	Disconnect(ctx context.Context) error
	Inventory(ctx context.Context, kind, domain string) ([]dohub.Item, error)
	DropletAction(ctx context.Context, id, verb string) (dohub.Action, error)
	SnapshotDroplet(ctx context.Context, id, name string) (dohub.Action, error)
	GetAction(ctx context.Context, id string) (dohub.Action, error)
	GetDroplet(ctx context.Context, id string) (dohub.Item, error)
	ApplyDropletTags(ctx context.Context, id string, add, remove []string) error
	GetFirewall(ctx context.Context, id string) (dohub.Firewall, error)
	SetFirewallRules(ctx context.Context, cur dohub.Firewall, inbound, outbound []dohub.FirewallRule) (dohub.Firewall, error)
	GetRecord(ctx context.Context, domain, id string) (dohub.Record, error)
	CreateRecord(ctx context.Context, domain string, r dohub.Record) (dohub.Record, error)
	UpdateRecord(ctx context.Context, domain, id string, r dohub.Record) (dohub.Record, error)
	DeleteRecord(ctx context.Context, domain, id string) error
}

type digitalOceanConnectRequest struct {
	Token         string `json:"token"`
	AllowNarrower bool   `json:"allow_narrower"`
}

type digitalOceanInventoryPage struct {
	Kind   string       `json:"kind"`
	Domain string       `json:"domain,omitempty"`
	Items  []dohub.Item `json:"items"`
	Total  int          `json:"total"`
	Limit  int          `json:"limit"`
	Offset int          `json:"offset"`
}

func (rt *Router) digitalOceanHubOr501(w http.ResponseWriter) (DigitalOceanHubService, bool) {
	// ref: 8bd11513bfe8
	if rt.digitalOceanHub == nil {
		writeError(w, http.StatusNotImplemented, "digitalocean is not configured on this control plane (no master key set)")
		return nil, false
	}
	return rt.digitalOceanHub, true
}

func (rt *Router) digitalOceanHubError(w http.ResponseWriter, msg string, err error) {
	switch {
	case errors.Is(err, hubs.ErrRestoreFailed):
		rt.logger.Error(msg, slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, hubs.ErrRestoreFailed.Error())
	case errors.Is(err, hubs.ErrTokenNarrower):
		writeTokenNarrower(w, err)
	case errors.Is(err, dohub.ErrEmptyToken), errors.Is(err, dohub.ErrMalformedToken), errors.Is(err, dohub.ErrInvalidToken), errors.Is(err, dohub.ErrDomainRequired), errors.Is(err, dohub.ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, dohub.ErrNotConnected):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, dohub.ErrForbidden):
		writeError(w, http.StatusBadGateway, "the stored digitalocean token cannot read this, check its scopes")
	case errors.Is(err, dohub.ErrRateLimited):
		writeError(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, dohub.ErrUnreachable):
		writeError(w, http.StatusBadGateway, "digitalocean could not be reached, try again later")
	default:
		rt.internalError(w, msg, err)
	}
}

func (rt *Router) handleGetDigitalOceanHub(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.digitalOceanHubOr501(w)
	if !ok {
		return
	}
	st, err := hub.Status(r.Context())
	if err != nil {
		rt.digitalOceanHubError(w, "api: get digitalocean hub", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (rt *Router) handlePutDigitalOceanHub(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.digitalOceanHubOr501(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[digitalOceanConnectRequest](w, r, 1<<14)
	if !ok {
		return
	}
	st, err := hub.ConnectWith(r.Context(), req.Token, req.AllowNarrower)
	// A rotation that stored the token is audited even when the reply below is an error.
	if st.Rotated {
		rt.auditHubRotate(r, "digitalocean", req.AllowNarrower, err)
	}
	if err != nil {
		rt.digitalOceanHubError(w, "api: connect digitalocean hub", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (rt *Router) handleRecheckDigitalOceanHub(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.digitalOceanHubOr501(w)
	if !ok {
		return
	}
	st, err := hub.Recheck(r.Context())
	if err != nil {
		rt.digitalOceanHubError(w, "api: recheck digitalocean hub", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (rt *Router) handleDeleteDigitalOceanHub(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.digitalOceanHubOr501(w)
	if !ok {
		return
	}
	if err := hub.Disconnect(r.Context()); err != nil {
		rt.internalError(w, "api: disconnect digitalocean hub", err)
		return
	}
	st, err := hub.Status(r.Context())
	if err != nil {
		rt.internalError(w, "api: disconnect digitalocean hub: status", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// handleDigitalOceanInventory pages one kind of the cached inventory; an empty page is [] not null.
func (rt *Router) handleDigitalOceanInventory(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.digitalOceanHubOr501(w)
	if !ok {
		return
	}
	q := r.URL.Query()
	kind := q.Get("kind")
	if !dohub.ValidKind(kind) {
		writeError(w, http.StatusBadRequest, "kind must be one of "+strings.Join(digitalOceanReadKinds(), ", "))
		return
	}
	domain := strings.TrimSpace(q.Get("domain"))
	if kind == dohub.KindDomainRecords && domain == "" {
		writeError(w, http.StatusBadRequest, dohub.ErrDomainRequired.Error())
		return
	}
	ceiling := rt.listMaxLimit(r.Context(), digitalOceanPageCeiling)
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > ceiling {
		limit = min(digitalOceanPageDefault, ceiling)
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	offset = max(offset, 0)
	items, err := hub.Inventory(r.Context(), kind, domain)
	if err != nil {
		rt.digitalOceanHubError(w, "api: digitalocean inventory", err)
		return
	}
	page := digitalOceanInventoryPage{Kind: kind, Domain: domain, Items: []dohub.Item{}, Total: len(items), Limit: limit, Offset: offset}
	if offset < len(items) {
		page.Items = items[offset:min(offset+limit, len(items))]
	}
	writeJSON(w, http.StatusOK, page)
}

func digitalOceanReadKinds() []string {
	out := []string{}
	for _, k := range dohub.Kinds() {
		if dohub.ValidKind(k) {
			out = append(out, k)
		}
	}
	return out
}

func (rt *Router) digitalOceanTTL(ctx context.Context, _ string) time.Duration {
	secs := digitalOceanDefaultTTL
	if rt.runtimeSettings != nil {
		secs = rt.runtimeSettings.Int(ctx, runtimesettings.KeyDigitalOceanCacheTTLSecs)
	}
	return time.Duration(max(secs, 0)) * time.Second
}

// digitalOceanHubSource reads the router field at call time, so a service wired after startup is seen.
type digitalOceanHubSource struct{ rt *Router }

func (digitalOceanHubSource) ID() string { return digitalOceanHubID }

func (digitalOceanHubSource) InventoryKinds() []string { return dohub.Kinds() }

// Sync and drift stay unsupported: the hub reads inventory and runs operator writes only.
func (digitalOceanHubSource) Sync(context.Context) error { return hubs.ErrUnsupported }

func (digitalOceanHubSource) Drift(context.Context) (int, error) { return 0, hubs.ErrUnsupported }

// Status reads the stored check only and never calls DigitalOcean.
func (s digitalOceanHubSource) Status(ctx context.Context, full bool) hubStatus {
	out := hubStatus{ID: digitalOceanHubID, Status: hubStatusDisconnected}
	if s.rt.digitalOceanHub == nil {
		return out
	}
	st, err := s.rt.digitalOceanHub.Status(ctx)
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
			out.Summary = map[string]int{}
			for _, k := range []string{dohub.KindDroplets, dohub.KindDomains, dohub.KindVolumes, dohub.KindFirewalls, dohub.KindLoadBalancers, dohub.KindKubernetesCluster} {
				out.Summary[k] = st.Check.Counts[k]
			}
		}
		if !st.Check.Valid || st.Check.Status != dohub.StatusActive {
			out.Status = hubStatusDegraded
			out.Error = "token check is " + digitalOceanCheckLabel(st.Check.Status)
		}
	}
	return out
}

func digitalOceanCheckLabel(status string) string {
	if status == dohub.StatusLimited {
		return status
	}
	return dohub.StatusInvalid
}
