package api

import (
	"context"
	"net/http"
	"slices"
	"sync"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/hubs"
	"github.com/glincker/levelrail/internal/store"
)

// Aliases keep the handler and tests on the shared hubs package values.
const (
	hubStatusOK           = hubs.StatusOK
	hubStatusDegraded     = hubs.StatusDegraded
	hubStatusDisconnected = hubs.StatusDisconnected
)

type hubStatus = hubs.Status

type hubListResponse struct {
	Hubs []hubStatus `json:"hubs"`
}

// hubRegistries holds one registry per router, kept off the Router struct.
var hubRegistries sync.Map

// hubRegistry is built once per router; add new provider hubs here.
func (rt *Router) hubRegistry() *hubs.Registry {
	// ref: a5835e59ace6
	if v, ok := hubRegistries.Load(rt); ok {
		return v.(*hubs.Registry)
	}
	reg := hubs.NewRegistry()
	reg.Register(cloudflareHubSource{rt: rt})
	reg.Register(hetznerHubSource{rt: rt})
	reg.Register(digitalOceanHubSource{rt: rt})
	reg.Register(awsHubSource{rt: rt})
	reg.Register(instaboxHubSource{rt: rt})
	v, _ := hubRegistries.LoadOrStore(rt, reg)
	return v.(*hubs.Registry)
}

// cloudflareHubSource reads the router fields at call time, so a service wired after startup is seen.
type cloudflareHubSource struct{ rt *Router }

func (cloudflareHubSource) ID() string { return "cloudflare" }

func (cloudflareHubSource) InventoryKinds() []string {
	return []string{cloudflarehub.KindZones, cloudflarehub.KindDNSRecords, cloudflarehub.KindTunnels}
}

// Sync is driven by the existing inventory sync routes, not through the registry yet.
func (cloudflareHubSource) Sync(context.Context) error { return hubs.ErrUnsupported }

func (s cloudflareHubSource) Drift(ctx context.Context) (int, error) {
	if s.rt.cloudflareInventory == nil {
		return 0, nil
	}
	_, drift, err := s.rt.cloudflareInventory.HubInventoryCounts(ctx, cloudflareScope())
	return drift, err
}

func (s cloudflareHubSource) Status(ctx context.Context, full bool) hubStatus {
	out := hubStatus{ID: s.ID(), Status: hubStatusDisconnected}
	svc := s.rt.cloudflareHub
	if svc == nil {
		return out
	}
	st, err := svc.Status(ctx)
	if err != nil {
		out.Status = hubStatusDegraded
		out.Error = "stored connection could not be read"
		return out
	}
	if !st.Connected {
		return out
	}
	out.Connected = true
	out.Status = hubStatusOK
	if full && !st.CheckedAt.IsZero() {
		t := st.CheckedAt.UTC()
		out.CheckedAt = &t
	}
	if st.Check != nil {
		for _, f := range st.Check.Features {
			if full && f.Enabled {
				out.Features = append(out.Features, f.Feature)
			}
		}
		if !st.Check.Valid || st.Check.Status != cloudflarehub.StatusActive {
			out.Status = hubStatusDegraded
			out.Error = "token check is " + tokenCheckLabel(st.Check.Status)
		}
	}
	s.addInventory(ctx, &out, full)
	return out
}

// addInventory reads cached inventory only (no provider call): a failed latest sync degrades the hub with a fixed message.
func (s cloudflareHubSource) addInventory(ctx context.Context, out *hubStatus, full bool) {
	inv := s.rt.cloudflareInventory
	if inv == nil {
		return
	}
	sc := cloudflareScope()
	runs, _, err := inv.LatestHubSyncRuns(ctx, sc)
	if err != nil {
		degradeHub(out, "inventory state could not be read")
		return
	}
	if out.Status == hubStatusOK && slices.ContainsFunc(runs, func(r store.HubSyncRun) bool { return r.Status == store.HubSyncError }) {
		out.Status = hubStatusDegraded
		out.Error = "last inventory sync failed"
	}
	if !full {
		return
	}
	counts, drift, err := inv.HubInventoryCounts(ctx, sc)
	if err != nil {
		degradeHub(out, "inventory state could not be read")
		return
	}
	out.Summary = map[string]int{
		"zones":           counts[cloudflarehub.KindZones].Total,
		"dns_records":     counts[cloudflarehub.KindDNSRecords].Total,
		"tunnels":         counts[cloudflarehub.KindTunnels].Total,
		"tunnels_healthy": counts[cloudflarehub.KindTunnels].Healthy,
		"drift_open":      drift,
	}
}

// tokenCheckLabel keeps upstream verify text out of the response: only known states pass through.
func tokenCheckLabel(status string) string {
	switch status {
	case cloudflarehub.StatusActive, "disabled", "expired":
		return status
	}
	return cloudflarehub.StatusInvalid
}

func degradeHub(out *hubStatus, msg string) { out.Degrade(msg) }

func (rt *Router) handleListHubs(w http.ResponseWriter, r *http.Request) {
	provs := rt.hubRegistry().List()
	out := hubListResponse{Hubs: make([]hubStatus, 0, len(provs))}
	root := rt.callerIsRoot(r)
	for _, s := range provs {
		out.Hubs = append(out.Hubs, s.Status(r.Context(), root))
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleGetProviderHub(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.hubRegistry().Get(r.PathValue("id"))
	if !ok {
		writeCodedError(w, http.StatusNotFound, "hub_not_found", "no such provider hub")
		return
	}
	writeJSON(w, http.StatusOK, s.Status(r.Context(), rt.callerIsRoot(r)))
}
