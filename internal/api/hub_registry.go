package api

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/store"
)

// Hub status values shared by every provider hub.
const (
	hubStatusOK           = "ok"
	hubStatusDegraded     = "degraded"
	hubStatusDisconnected = "disconnected"
)

// hubStatus is the provider-neutral summary one hub reports.
type hubStatus struct {
	ID        string     `json:"id"`
	Connected bool       `json:"connected"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	Features  []string   `json:"features,omitempty"`
	Status    string     `json:"status"`
	Error     string     `json:"error,omitempty"`
	// Root only: summary, features and checked_at match what GET /api/v1/cloudflare shows root, readers get state alone.
	Summary map[string]int `json:"summary,omitempty"`
}

// hubStatusSource lets a provider hub report from stored state only, never a live provider call.
type hubStatusSource interface {
	ID() string
	Status(ctx context.Context, full bool) hubStatus
}

type hubListResponse struct {
	Hubs []hubStatus `json:"hubs"`
}

// hubSources is the registry; add new provider hubs here.
func (rt *Router) hubSources() []hubStatusSource {
	// ref: a5835e59ace6
	return []hubStatusSource{cloudflareHubSource{svc: rt.cloudflareHub, inv: rt.cloudflareInventory}}
}

type cloudflareHubSource struct {
	svc CloudflareHubService
	inv cloudflarehub.InventoryStore
}

func (cloudflareHubSource) ID() string { return "cloudflare" }

func (s cloudflareHubSource) Status(ctx context.Context, full bool) hubStatus {
	out := hubStatus{ID: s.ID(), Status: hubStatusDisconnected}
	if s.svc == nil {
		return out
	}
	st, err := s.svc.Status(ctx)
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
	if s.inv == nil {
		return
	}
	sc := cloudflareScope()
	runs, _, err := s.inv.LatestHubSyncRuns(ctx, sc)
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
	counts, drift, err := s.inv.HubInventoryCounts(ctx, sc)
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

// degradeHub keeps the first degraded reason, so a token problem is not hidden by a store error.
func degradeHub(out *hubStatus, msg string) {
	if out.Status == hubStatusOK {
		out.Status, out.Error = hubStatusDegraded, msg
	}
}

func (rt *Router) handleListHubs(w http.ResponseWriter, r *http.Request) {
	srcs := rt.hubSources()
	out := hubListResponse{Hubs: make([]hubStatus, 0, len(srcs))}
	root := rt.callerIsRoot(r)
	for _, s := range srcs {
		out.Hubs = append(out.Hubs, s.Status(r.Context(), root))
	}
	writeJSON(w, http.StatusOK, out)
}
