package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/dnszones"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// cloudflareSyncTimeout bounds one background or manual sync run.
const cloudflareSyncTimeout = 15 * time.Minute

func cloudflareInventoryStoreOf(s Store) cloudflarehub.InventoryStore {
	// ref: e89df1cc1f7a
	p, _ := s.(cloudflarehub.InventoryStore)
	return p
}

// cloudflareScope is the inventory scope: the hub token is per instance, so one org owns it.
func cloudflareScope() store.HubScope {
	return store.HubScope{Org: store.DefaultTeamID, Provider: cloudflarehub.Provider}
}

func (rt *Router) cloudflareInventoryOr501(w http.ResponseWriter) (cloudflarehub.InventoryStore, bool) {
	if rt.cloudflareInventory == nil {
		writeError(w, http.StatusNotImplemented, "the Cloudflare inventory is not available on this control plane")
		return nil, false
	}
	return rt.cloudflareInventory, true
}

func (rt *Router) cloudflareSyncInterval(ctx context.Context) time.Duration {
	if rt.runtimeSettings == nil {
		return 0
	}
	return rt.runtimeSettings.Duration(ctx, runtimesettings.KeyCloudflareSyncInterval)
}

func (rt *Router) cloudflareAccountID(ctx context.Context) string {
	if rt.cloudflareHub == nil {
		return ""
	}
	st, err := rt.cloudflareHub.Status(ctx)
	if err != nil || st.Check == nil {
		return ""
	}
	return st.Check.AccountID
}

func (rt *Router) cloudflareSyncer(ctx context.Context, c *cloudflarehub.Console) *cloudflarehub.Syncer {
	return &cloudflarehub.Syncer{Store: rt.cloudflareInventory, Console: c, Scope: cloudflareScope(), AccountID: rt.cloudflareAccountID(ctx)}
}

// StartCloudflareSync runs the periodic inventory sync. It wakes every minute and reads
// cloudflare.sync_interval each time, so a changed value applies live and 0 switches it off.
func (rt *Router) StartCloudflareSync(ctx context.Context) {
	footprint.Schedule(ctx, "cloudflare inventory sync", time.Minute, rt.logger, func(ctx context.Context) error {
		interval := rt.cloudflareSyncInterval(ctx)
		if interval <= 0 || rt.cloudflareHub == nil || rt.cloudflareInventory == nil {
			return nil
		}
		runs, _, err := rt.cloudflareInventory.LatestHubSyncRuns(ctx, cloudflareScope())
		if err != nil {
			return err
		}
		for _, run := range runs {
			if time.Since(run.StartedAt) < interval {
				return nil
			}
		}
		tok, err := rt.cloudflareHub.TokenFor(ctx, cloudflarehub.FeatureZones)
		if err != nil || tok == "" {
			return nil
		}
		release, ok := cloudflarehub.AcquireSync(store.DefaultTeamID)
		if !ok {
			return nil
		}
		defer release()
		c := cloudflarehub.NewConsole(tok)
		if cloudflareConsoleBase != "" {
			c = c.WithBase(cloudflareConsoleBase)
		}
		rt.cloudflareSyncer(ctx, c).Run(ctx, store.NewHubID(), nil)
		rt.emitCloudflareDriftAlert(ctx)
		return nil
	})
}

type cloudflareSyncRequest struct {
	Kinds []string `json:"kinds"`
}

type cloudflareSyncStarted struct {
	RunID string   `json:"run_id"`
	Kinds []string `json:"kinds"`
}

func (rt *Router) handleStartCloudflareSync(w http.ResponseWriter, r *http.Request) {
	if _, ok := rt.cloudflareInventoryOr501(w); !ok {
		return
	}
	var req cloudflareSyncRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	known := cloudflarehub.InventoryKinds()
	for _, k := range req.Kinds {
		if !slices.Contains(known, k) {
			writeError(w, http.StatusBadRequest, "unknown kind "+strconv.Quote(k))
			return
		}
	}
	c, ok := rt.cloudflareConsole(w, r, cloudflarehub.FeatureZones)
	if !ok {
		return
	}
	release, ok := cloudflarehub.AcquireSync(store.DefaultTeamID)
	if !ok {
		writeError(w, http.StatusConflict, cloudflarehub.ErrSyncRunning.Error())
		return
	}
	kinds := req.Kinds
	if len(kinds) == 0 {
		kinds = known
	}
	if rt.syncTooSoon(w, r) {
		release()
		return
	}
	batch := store.NewHubID()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), cloudflareSyncTimeout)
	syncer := rt.cloudflareSyncer(ctx, c)
	go func() {
		defer cancel()
		defer release()
		syncer.Run(ctx, batch, req.Kinds)
		rt.emitCloudflareDriftAlert(ctx)
	}()
	writeJSON(w, http.StatusAccepted, cloudflareSyncStarted{RunID: batch, Kinds: kinds})
}

type cloudflareSyncStatus struct {
	LastSyncedAt time.Time          `json:"last_synced_at,omitzero"`
	Runs         []store.HubSyncRun `json:"runs"`
}

func (rt *Router) handleGetCloudflareSync(w http.ResponseWriter, r *http.Request) {
	inv, ok := rt.cloudflareInventoryOr501(w)
	if !ok {
		return
	}
	runs, last, err := inv.LatestHubSyncRuns(r.Context(), cloudflareScope())
	if err != nil {
		rt.internalError(w, "api: cloudflare sync status", err)
		return
	}
	writeJSON(w, http.StatusOK, cloudflareSyncStatus{LastSyncedAt: last, Runs: runs})
}

type cloudflareInventoryItem struct {
	Kind         string          `json:"kind"`
	CFID         string          `json:"cf_id"`
	ZoneID       string          `json:"zone_id"`
	Name         string          `json:"name"`
	ManagedBy    string          `json:"managed_by"`
	LastSyncedAt time.Time       `json:"last_synced_at"`
	DriftState   string          `json:"drift_state"`
	Data         json.RawMessage `json:"data"`
}

func toCloudflareItem(it store.HubInventoryItem) cloudflareInventoryItem {
	return cloudflareInventoryItem{Kind: it.Kind, CFID: it.ExternalID, ZoneID: it.ZoneID, Name: it.Name, ManagedBy: it.ManagedBy,
		LastSyncedAt: it.LastSyncedAt, DriftState: it.DriftState, Data: it.Data}
}

type cloudflareInventoryPage struct {
	Items  []cloudflareInventoryItem `json:"items"`
	Total  int                       `json:"total"`
	Limit  int                       `json:"limit"`
	Offset int                       `json:"offset"`
}

func (rt *Router) handleListCloudflareInventory(w http.ResponseWriter, r *http.Request) {
	inv, ok := rt.cloudflareInventoryOr501(w)
	if !ok {
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	f := store.HubInventoryFilter{Kind: q.Get("kind"), Zone: q.Get("zone"), ManagedBy: q.Get("managed_by"), Drift: q.Get("drift"), Q: q.Get("q"), Limit: limit, Offset: max(offset, 0)}
	items, total, err := inv.ListHubInventory(r.Context(), cloudflareScope(), f)
	if err != nil {
		rt.internalError(w, "api: list cloudflare inventory", err)
		return
	}
	out := cloudflareInventoryPage{Items: make([]cloudflareInventoryItem, 0, len(items)), Total: total, Limit: limit, Offset: f.Offset}
	for _, it := range items {
		out.Items = append(out.Items, toCloudflareItem(it))
	}
	writeJSON(w, http.StatusOK, out)
}

type cloudflareTunnelSummary struct {
	Total   int `json:"total"`
	Healthy int `json:"healthy"`
}

type cloudflareInventorySummary struct {
	Zones        int                     `json:"zones"`
	DNSRecords   int                     `json:"dns_records"`
	Tunnels      cloudflareTunnelSummary `json:"tunnels"`
	Drift        int                     `json:"drift"`
	LastSyncedAt time.Time               `json:"last_synced_at,omitzero"`
}

func (rt *Router) handleCloudflareInventorySummary(w http.ResponseWriter, r *http.Request) {
	inv, ok := rt.cloudflareInventoryOr501(w)
	if !ok {
		return
	}
	counts, drift, err := inv.HubInventoryCounts(r.Context(), cloudflareScope())
	if err != nil {
		rt.internalError(w, "api: cloudflare inventory summary", err)
		return
	}
	_, last, err := inv.LatestHubSyncRuns(r.Context(), cloudflareScope())
	if err != nil {
		rt.internalError(w, "api: cloudflare inventory summary", err)
		return
	}
	t := counts[cloudflarehub.KindTunnels]
	writeJSON(w, http.StatusOK, cloudflareInventorySummary{
		Zones: counts[cloudflarehub.KindZones].Total, DNSRecords: counts[cloudflarehub.KindDNSRecords].Total,
		Tunnels: cloudflareTunnelSummary{Total: t.Total, Healthy: t.Healthy}, Drift: drift, LastSyncedAt: last,
	})
}

type cloudflareDriftItem struct {
	cloudflareInventoryItem
	Before json.RawMessage             `json:"before,omitempty"`
	After  json.RawMessage             `json:"after,omitempty"`
	Diff   []cloudflarehub.FieldChange `json:"diff"`
}

func jsonMap(raw json.RawMessage) map[string]any {
	m := map[string]any{}
	_ = json.Unmarshal(raw, &m)
	return m
}

// driftDiff lists the fields that differ, skipping the ones that change on their own.
func driftDiff(before, after map[string]any) []cloudflarehub.FieldChange {
	keys := map[string]bool{}
	for k := range before {
		keys[k] = true
	}
	for k := range after {
		keys[k] = true
	}
	names := make([]string, 0, len(keys))
	for k := range keys {
		if !store.HubVolatileKey(k) {
			names = append(names, k)
		}
	}
	sort.Strings(names)
	out := []cloudflarehub.FieldChange{}
	for _, k := range names {
		if !reflect.DeepEqual(before[k], after[k]) {
			out = append(out, cloudflarehub.FieldChange{Field: k, Before: before[k], After: after[k]})
		}
	}
	return out
}

func (rt *Router) handleListCloudflareDrift(w http.ResponseWriter, r *http.Request) {
	inv, ok := rt.cloudflareInventoryOr501(w)
	if !ok {
		return
	}
	items, _, err := inv.ListHubInventory(r.Context(), cloudflareScope(), store.HubInventoryFilter{Drift: store.HubDriftOpen, Limit: 500})
	if err != nil {
		rt.internalError(w, "api: list cloudflare drift", err)
		return
	}
	out := make([]cloudflareDriftItem, 0, len(items))
	for _, it := range items {
		out = append(out, cloudflareDriftItem{cloudflareInventoryItem: toCloudflareItem(it), Before: it.DriftBefore, After: it.DriftAfter,
			Diff: driftDiff(jsonMap(it.DriftBefore), jsonMap(it.DriftAfter))})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

type cloudflareDriftRequest struct {
	Action string `json:"action"`
	DryRun bool   `json:"dry_run"`
}

type cloudflareDriftResult struct {
	Action  string `json:"action"`
	Kind    string `json:"kind"`
	CFID    string `json:"cf_id"`
	DryRun  bool   `json:"dry_run"`
	Applied bool   `json:"applied"`
}

func (rt *Router) handleResolveCloudflareDrift(w http.ResponseWriter, r *http.Request) {
	inv, ok := rt.cloudflareInventoryOr501(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[cloudflareDriftRequest](w, r, 1<<12)
	if !ok {
		return
	}
	kind, id := r.PathValue("kind"), r.PathValue("cf_id")
	if !slices.Contains(cloudflarehub.InventoryKinds(), kind) {
		writeError(w, http.StatusNotFound, "unknown kind")
		return
	}
	it, err := inv.GetHubInventory(r.Context(), cloudflareScope(), kind, id)
	if errors.Is(err, store.ErrHubInventoryNotFound) {
		writeError(w, http.StatusNotFound, "no such Cloudflare object in the inventory")
		return
	}
	if err != nil {
		rt.internalError(w, "api: cloudflare drift lookup", err)
		return
	}
	if it.DriftState == store.HubDriftNone {
		writeError(w, http.StatusConflict, "this object has no drift to resolve")
		return
	}
	res := cloudflareDriftResult{Action: req.Action, Kind: kind, CFID: id, DryRun: wantsDryRun(r, req.DryRun)}
	switch req.Action {
	case "adopt":
		if !res.DryRun {
			err = inv.AdoptHubDrift(r.Context(), cloudflareScope(), kind, id, time.Now())
		}
	case "ignore":
		if !res.DryRun {
			err = inv.IgnoreHubDrift(r.Context(), cloudflareScope(), kind, id)
		}
	case "revert":
		rt.revertCloudflareDrift(w, r, inv, it, res.DryRun)
		return
	default:
		writeError(w, http.StatusBadRequest, "action must be adopt, ignore or revert")
		return
	}
	if err != nil {
		rt.internalError(w, "api: resolve cloudflare drift", err)
		return
	}
	res.Applied = !res.DryRun
	writeJSON(w, http.StatusOK, res)
}

func (rt *Router) revertCloudflareDrift(w http.ResponseWriter, r *http.Request, inv cloudflarehub.InventoryStore, it store.HubInventoryItem, dryRun bool) {
	if it.Kind != cloudflarehub.KindDNSRecords {
		writeError(w, http.StatusNotImplemented, "reverting "+it.Kind+" is not available yet")
		return
	}
	if len(it.DriftBefore) == 0 {
		writeError(w, http.StatusConflict, "no stored baseline to revert to")
		return
	}
	ctx := r.Context()
	want := jsonMap(it.DriftBefore)
	plan := cloudflarehub.BuildPlan(it.Kind, it.ExternalID, "revert", jsonMap(it.DriftAfter), want)
	zoneName := ""
	if z, err := inv.GetHubInventory(ctx, cloudflareScope(), cloudflarehub.KindZones, it.ZoneID); err == nil {
		zoneName = z.Name
	}
	// A record on the zone apex is critical, so its revert will need a step-up before it applies.
	if zoneName != "" && it.Name == zoneName {
		plan.Critical, plan.Reason = true, "apex record"
	}
	if it.DriftState == store.HubDriftChanged {
		siblings, _, err := inv.ListHubInventory(ctx, cloudflareScope(), store.HubInventoryFilter{Kind: it.Kind, Zone: it.ZoneID, Q: it.Name, Limit: 500})
		if err != nil {
			rt.internalError(w, "api: cloudflare revert siblings", err)
			return
		}
		same := 0
		for _, s := range siblings {
			if s.Name == it.Name && jsonMap(s.Data)["type"] == want["type"] {
				same++
			}
		}
		if same > 1 {
			writeError(w, http.StatusConflict, "this name has several records of the same type; fix it in Cloudflare and adopt the result")
			return
		}
	}
	if !dryRun && !rt.requireHubStepUp(w, r, hubProviderCloudflare, plan.Critical, plan.Reason) {
		return
	}
	apply := func(ctx context.Context) (any, error) {
		return nil, rt.applyCloudflareDNSRevert(ctx, it, zoneName, want)
	}
	out, err := cloudflarehub.Run(ctx, plan, dryRun, apply)
	if err != nil {
		rt.cloudflareConsoleError(w, "api: revert cloudflare dns record", err)
		return
	}
	if out.Applied {
		if it.DriftState == store.HubDriftDeleted {
			err = inv.AdoptHubDrift(ctx, cloudflareScope(), it.Kind, it.ExternalID, time.Now())
		} else {
			err = inv.ClearHubDrift(ctx, cloudflareScope(), it.Kind, it.ExternalID)
		}
		if err != nil {
			rt.internalError(w, "api: cloudflare revert bookkeeping", err)
			return
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// applyCloudflareDNSRevert patches a changed record in place, which keeps its id, and recreates a deleted one.
func (rt *Router) applyCloudflareDNSRevert(ctx context.Context, it store.HubInventoryItem, zoneName string, want map[string]any) error {
	tok, err := rt.cloudflareHub.TokenFor(ctx, cloudflarehub.FeatureDNS)
	if err != nil {
		return err
	}
	if tok == "" {
		return cloudflarehub.ErrNotConnected
	}
	if it.DriftState == store.HubDriftChanged {
		c := cloudflarehub.NewConsole(tok)
		if cloudflareConsoleBase != "" {
			c = c.WithBase(cloudflareConsoleBase)
		}
		return c.Do(ctx, http.MethodPatch, "/zones/"+url.PathEscape(it.ZoneID)+"/dns_records/"+url.PathEscape(it.ExternalID), nil, want, nil)
	}
	cf := dnszones.NewCloudflare(tok)
	if cloudflareConsoleBase != "" {
		cf.BaseURL = cloudflareConsoleBase
	}
	str := func(k string) string { s, _ := want[k].(string); return s }
	ttl, _ := want["ttl"].(float64)
	proxied, _ := want["proxied"].(bool)
	rs := dnszones.RecordSet{Name: str("name"), Type: str("type"), TTL: int(ttl), Values: []string{str("content")}, Proxied: proxied, Comment: cloudflarehub.WithMarker(str("comment"))}
	return cf.UpsertRecordSet(ctx, dnszones.Zone{ID: it.ZoneID, Name: zoneName, Provider: dnszones.ProviderCloudflare}, rs)
}

// cloudflareZoneSource serves zones from the inventory while it is fresher than one sync interval.
func (rt *Router) cloudflareZoneSource(ctx context.Context, c *cloudflarehub.Console) cloudflarehub.ZoneSource {
	live := cloudflarehub.LiveZones{C: c}
	if rt.cloudflareInventory == nil {
		return live
	}
	return cloudflarehub.InventoryZones{Store: rt.cloudflareInventory, Scope: cloudflareScope(), MaxAge: rt.cloudflareSyncInterval(ctx), Fallback: live}
}
