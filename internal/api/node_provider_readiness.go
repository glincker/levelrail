package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/store"
)

const (
	auditNodeProviderReadinessPrepared = "node_provider.readiness_prepared"
	readinessBodyLimit                 = 4 << 10
	readinessMaxChecks                 = 12
)

// readinessProvisioner is the optional readiness half of a plugin adapter.
type readinessProvisioner interface {
	DescribeReadiness(ctx context.Context, region string) ([]plugin.ReadinessCheck, error)
	PrepareAccount(ctx context.Context, region string, checkIDs []string) ([]plugin.PrepareResult, error)
}

// readinessSummaryCache keeps the counts of the last readiness read per provider, so the hub
// can show them without a live plugin call.
type readinessSummaryCache struct {
	mu      sync.Mutex
	entries map[string]hubReadinessBlock
}

func (c *readinessSummaryCache) put(provider string, checks []plugin.ReadinessCheck, now time.Time) {
	// ref: ad4d80aa3e16
	b := hubReadinessBlock{Supported: true}
	for _, ck := range checks {
		switch ck.State {
		case plugin.ReadinessOK:
			b.OK++
		case plugin.ReadinessMissing:
			b.Missing++
		case plugin.ReadinessBlocked:
			b.Blocked++
		}
	}
	at := now.UTC()
	b.CheckedAt = &at
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]hubReadinessBlock{}
	}
	c.entries[provider] = b
}

func (c *readinessSummaryCache) get(provider string) (hubReadinessBlock, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, ok := c.entries[provider]
	return b, ok
}

// hubReadinessBlock is the compact readiness summary in the hub payload. Counts appear once
// the account has been checked, prepare_available only says the plugin declared it.
type hubReadinessBlock struct {
	Supported        bool       `json:"supported"`
	PrepareAvailable bool       `json:"prepare_available"`
	OK               int        `json:"ok"`
	Missing          int        `json:"missing"`
	Blocked          int        `json:"blocked"`
	CheckedAt        *time.Time `json:"checked_at,omitempty"`
}

type nodeProviderReadinessResponse struct {
	Region           string                  `json:"region"`
	Checks           []plugin.ReadinessCheck `json:"checks"`
	PrepareAvailable bool                    `json:"prepare_available"`
	// Capabilities says what the account's permissions enable, always the six ids in fixed order.
	Capabilities []plugin.Capability `json:"capabilities"`
}

type nodeProviderReadinessPrepareRequest struct {
	Region   string   `json:"region"`
	CheckIDs []string `json:"check_ids"`
}

type nodeProviderReadinessPrepareResponse struct {
	Region  string                 `json:"region"`
	Results []plugin.PrepareResult `json:"results"`
}

// readinessTarget resolves the plugin adapter for a readiness route. Built in providers have none.
func (rt *Router) readinessTarget(w http.ResponseWriter, r *http.Request) (readinessProvisioner, plugin.Manifest, string, bool) {
	ctx, id := r.Context(), r.PathValue("provider")
	if !rt.callerHasAbility(r, AbilityRoot) {
		writeError(w, http.StatusForbidden, "account readiness is limited to the owner")
		return nil, plugin.Manifest{}, "", false
	}
	if !rt.isKnownProviderID(ctx, id) {
		writeError(w, http.StatusNotFound, "unknown provider")
		return nil, plugin.Manifest{}, "", false
	}
	if !rt.isPluginProvider(ctx, id) {
		writeError(w, http.StatusConflict, "account readiness is not supported by this provider")
		return nil, plugin.Manifest{}, "", false
	}
	p, perr := rt.resolvePluginProvisioner(ctx, id, nil)
	if perr != nil {
		writeError(w, perr.Status, perr.Msg)
		return nil, plugin.Manifest{}, "", false
	}
	rp, ok := p.cloudPluginProvisioner.(readinessProvisioner)
	if !ok {
		writeError(w, http.StatusConflict, "account readiness is not supported by this provider")
		return nil, plugin.Manifest{}, "", false
	}
	var man plugin.Manifest
	if rec, err := rt.pluginRecord(ctx, id); err == nil {
		man, _ = plugin.ParseManifest([]byte(rec.Manifest))
	}
	region := strings.TrimSpace(r.URL.Query().Get("region"))
	return rp, man, region, true
}

// readinessRegion falls back to the provider's first region when the caller names none.
func (rt *Router) readinessRegion(ctx context.Context, provider, region string) (string, bool) {
	if region != "" {
		return region, true
	}
	p, ok, _, _ := rt.resolveNodeProvisioner(ctx, provider)
	if !ok {
		return "", false
	}
	regions, err := p.ListRegions(ctx)
	if err != nil || len(regions) == 0 {
		return "", false
	}
	return regions[0].ID, true
}

func (rt *Router) writeReadinessError(w http.ResponseWriter, provider, op string, err error) {
	var ce *plugin.CloudCallError
	switch {
	case errors.Is(err, plugin.ErrReadinessUnsupported):
		writeError(w, http.StatusConflict, "account readiness is not supported by this provider")
	case errors.Is(err, plugin.ErrPrepareNotDeclared):
		writeError(w, http.StatusConflict, "this provider plugin does not declare account preparation")
	case (errors.As(err, &ce) && ce.Code == codes.InvalidArgument) || status.Code(err) == codes.InvalidArgument:
		writeError(w, http.StatusBadRequest, "unknown or unusable check id")
	default:
		rt.logger.Error("api: provider account readiness failed", slog.String("provider", provider), slog.String("op", op), slog.String("reason", providerErrorText(err)))
		writeError(w, http.StatusBadGateway, "could not reach the provider's API")
	}
}

// handleGetNodeProviderReadiness handles GET /api/v1/node-providers/{provider}/readiness?region=R.
func (rt *Router) handleGetNodeProviderReadiness(w http.ResponseWriter, r *http.Request) {
	rp, man, region, ok := rt.readinessTarget(w, r)
	if !ok {
		return
	}
	provider := r.PathValue("provider")
	region, ok = rt.readinessRegion(r.Context(), provider, region)
	if !ok {
		writeError(w, http.StatusBadRequest, "region is required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), nodeProviderTestTimeout)
	defer cancel()
	all, err := rp.DescribeReadiness(ctx, region)
	if err != nil {
		rt.writeReadinessError(w, provider, "describe", err)
		return
	}
	checks := plugin.VisibleChecks(all)
	rt.readinessSummary.put(provider, checks, time.Now())
	writeJSON(w, http.StatusOK, nodeProviderReadinessResponse{Region: region, Checks: checks, PrepareAvailable: man.Readiness.PrepareAccount, Capabilities: plugin.BuildCapabilityMatrix(man, all)})
}

// handlePrepareNodeProviderReadiness handles POST /api/v1/node-providers/{provider}/readiness/prepare.
func (rt *Router) handlePrepareNodeProviderReadiness(w http.ResponseWriter, r *http.Request) {
	rp, _, _, ok := rt.readinessTarget(w, r)
	if !ok {
		return
	}
	req, ok := decodeJSON[nodeProviderReadinessPrepareRequest](w, r, readinessBodyLimit, decodeStrict())
	if !ok {
		return
	}
	if len(req.CheckIDs) == 0 || len(req.CheckIDs) > readinessMaxChecks {
		writeError(w, http.StatusBadRequest, "check_ids needs 1 to 12 ids")
		return
	}
	provider := r.PathValue("provider")
	region, ok := rt.readinessRegion(r.Context(), provider, strings.TrimSpace(req.Region))
	if !ok {
		writeError(w, http.StatusBadRequest, "region is required")
		return
	}
	results, err := rp.PrepareAccount(r.Context(), region, req.CheckIDs)
	if err != nil {
		rt.writeReadinessError(w, provider, "prepare", err)
		return
	}
	rt.auditReadinessPrepare(r, provider, region, req.CheckIDs, results)
	if results == nil {
		results = []plugin.PrepareResult{}
	}
	writeJSON(w, http.StatusOK, nodeProviderReadinessPrepareResponse{Region: region, Results: results})
}

// auditReadinessPrepare records provider, region, check ids and created ids, never a credential.
func (rt *Router) auditReadinessPrepare(r *http.Request, provider, region string, ids []string, results []plugin.PrepareResult) {
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: generate readiness audit id failed", slog.String("error", err.Error()))
		return
	}
	created := []string{}
	for _, res := range results {
		created = append(created, res.CreatedIDs...)
	}
	actorType, actorID, actorName, _ := rt.currentActor(r)
	detail, _ := json.Marshal(map[string]any{"provider": provider, "region": region, "check_ids": ids, "created_ids": created})
	entry := store.AuditEntry{
		ID: id, ActorType: actorType, ActorID: actorID, ActorName: actorName, Ability: AbilityWriteSensitive,
		Method: r.Method, Path: r.URL.Path, StatusCode: http.StatusOK, RemoteAddr: clientIP(r),
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action: auditNodeProviderReadinessPrepared, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: save readiness audit entry failed", slog.String("error", err.Error()))
		return
	}
	rt.emitAuditEvent(entry)
}

// hubReadiness fills the compact summary for a plugin provider. It never calls the plugin.
func (rt *Router) hubReadiness(id string, rec plugin.Record) *hubReadinessBlock {
	man, err := plugin.ParseManifest([]byte(rec.Manifest))
	if err != nil {
		return nil
	}
	b, _ := rt.readinessSummary.get(id)
	b.PrepareAvailable = man.Readiness.PrepareAccount
	b.Supported = b.Supported || man.ContractVersion >= plugin.ReadinessContractVersion
	return &b
}

// pluginCapabilityMatrix answers what a plugin account's permissions enable for the connect test.
// A plugin without readiness, or a failed read, gives the all unknown matrix, never an error.
func (rt *Router) pluginCapabilityMatrix(ctx context.Context, provider string, src plugin.CredentialSource) []plugin.Capability {
	var man plugin.Manifest
	if rec, err := rt.pluginRecord(ctx, provider); err == nil {
		man, _ = plugin.ParseManifest([]byte(rec.Manifest))
	}
	p, perr := rt.resolvePluginProvisioner(ctx, provider, src)
	if perr != nil {
		return plugin.BuildCapabilityMatrix(man, nil)
	}
	rp, ok := p.cloudPluginProvisioner.(readinessProvisioner)
	if !ok {
		return plugin.BuildCapabilityMatrix(man, nil)
	}
	cctx, cancel := context.WithTimeout(ctx, nodeProviderTestTimeout)
	defer cancel()
	regions, rerr := p.ListRegions(cctx)
	if rerr != nil || len(regions) == 0 {
		return plugin.BuildCapabilityMatrix(man, nil)
	}
	region := regions[0].ID
	checks, err := rp.DescribeReadiness(cctx, region)
	if err != nil {
		rt.logger.Warn("api: capability matrix read failed", slog.String("provider", provider), slog.String("reason", providerErrorText(err)))
		return plugin.BuildCapabilityMatrix(man, nil)
	}
	return plugin.BuildCapabilityMatrix(man, checks)
}
