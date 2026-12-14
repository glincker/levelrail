package api

import (
	"context"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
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
	CheckedAt *time.Time `json:"checked_at"`
	Features  []string   `json:"features"`
	Status    string     `json:"status"`
	Error     string     `json:"error,omitempty"`
}

// hubStatusSource lets a provider hub report from stored state only, never a live provider call.
type hubStatusSource interface {
	ID() string
	Status(ctx context.Context) hubStatus
}

type hubListResponse struct {
	Hubs []hubStatus `json:"hubs"`
}

// hubSources is the registry; add new provider hubs here.
func (rt *Router) hubSources() []hubStatusSource {
	// ref: a5835e59ace6
	return []hubStatusSource{cloudflareHubSource{svc: rt.cloudflareHub}}
}

type cloudflareHubSource struct{ svc CloudflareHubService }

func (cloudflareHubSource) ID() string { return "cloudflare" }

func (s cloudflareHubSource) Status(ctx context.Context) hubStatus {
	out := hubStatus{ID: s.ID(), Features: []string{}, Status: hubStatusDisconnected}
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
	if !st.CheckedAt.IsZero() {
		t := st.CheckedAt.UTC()
		out.CheckedAt = &t
	}
	if st.Check != nil {
		for _, f := range st.Check.Features {
			if f.Enabled {
				out.Features = append(out.Features, f.Feature)
			}
		}
		if !st.Check.Valid || st.Check.Status != cloudflarehub.StatusActive {
			out.Status = hubStatusDegraded
			out.Error = "token check is " + st.Check.Status
		}
	}
	return out
}

func (rt *Router) handleListHubs(w http.ResponseWriter, r *http.Request) {
	srcs := rt.hubSources()
	out := hubListResponse{Hubs: make([]hubStatus, 0, len(srcs))}
	for _, s := range srcs {
		out.Hubs = append(out.Hubs, s.Status(r.Context()))
	}
	writeJSON(w, http.StatusOK, out)
}
