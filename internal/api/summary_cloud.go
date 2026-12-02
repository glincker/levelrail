package api

import (
	"net/http"
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type cloudSummaryAccount struct {
	ID             string     `json:"id"`
	Provider       string     `json:"provider"`
	Label          string     `json:"label"`
	Status         string     `json:"status"`
	LastVerifiedAt *time.Time `json:"last_verified_at,omitempty"`
}

type cloudSummaryProvider struct {
	Provider string         `json:"provider"`
	Accounts int            `json:"accounts"`
	ByStatus map[string]int `json:"by_status"`
}

type cloudSummaryResponse struct {
	Total     int                    `json:"total"`
	Providers []cloudSummaryProvider `json:"providers"`
	Accounts  []cloudSummaryAccount  `json:"accounts"`
}

// summarizeCloudAccounts groups the accounts the caller may view by provider and status.
func summarizeCloudAccounts(accts []store.CloudAccount) cloudSummaryResponse {
	out := cloudSummaryResponse{Providers: []cloudSummaryProvider{}, Accounts: make([]cloudSummaryAccount, 0, len(accts))}
	by := map[string]*cloudSummaryProvider{}
	for _, a := range accts {
		p := by[a.Provider]
		if p == nil {
			p = &cloudSummaryProvider{Provider: a.Provider, ByStatus: map[string]int{}}
			by[a.Provider] = p
		}
		p.Accounts++
		p.ByStatus[a.Status]++
		out.Accounts = append(out.Accounts, cloudSummaryAccount{ID: a.ID, Provider: a.Provider, Label: a.DisplayName, Status: a.Status, LastVerifiedAt: a.LastVerifiedAt})
	}
	for _, p := range by {
		out.Providers = append(out.Providers, *p)
	}
	sort.Slice(out.Providers, func(i, j int) bool { return out.Providers[i].Provider < out.Providers[j].Provider })
	out.Total = len(accts)
	return out
}

// handleCloudSummary handles GET /api/v1/cloud/summary: connected cloud
// accounts per provider and status. It lists only accounts the caller may view
// (same grant filter as the list route), so nothing is cached across callers.
func (rt *Router) handleCloudSummary(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.cloudStoreOr501(w)
	if !ok {
		return
	}
	accts, err := st.ListCloudAccounts(r.Context(), "")
	if err != nil {
		rt.internalError(w, "api: cloud summary failed", err)
		return
	}
	if accts, err = rt.cloudAccountVisible(r, st, accts); err != nil {
		rt.internalError(w, "api: cloud summary: filter accounts failed", err)
		return
	}
	writeJSON(w, http.StatusOK, summarizeCloudAccounts(accts))
}
