package api

import (
	"cmp"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/network"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	egressProposalDays    = 7
	egressProposalMaxDays = 30
	egressProposalPort    = 443

	egressProposalOff      = "off"
	egressProposalNoData   = "no_data"
	egressProposalWatching = "watching"
	egressProposalReady    = "ready"
)

type egressProposalHost struct {
	Host           string    `json:"host"`
	Port           int       `json:"port"`
	Count          int       `json:"count"`
	FirstSeen      time.Time `json:"first_seen"`
	LastSeen       time.Time `json:"last_seen"`
	AlreadyAllowed bool      `json:"already_allowed"`
}

type egressProposalSkipped struct {
	Name       string `json:"name"`
	ReasonCode string `json:"reason_code"`
}

// egressProposalResponse is the body of GET /api/v1/apps/{name}/egress-proposal. Reading it enforces nothing.
type egressProposalResponse struct {
	App            string                  `json:"app"`
	State          string                  `json:"state"`
	OffReason      string                  `json:"off_reason,omitempty"`
	Days           int                     `json:"days"`
	RetentionHours int                     `json:"retention_hours"`
	CoveredHours   int                     `json:"covered_hours"`
	ObservedSince  *time.Time              `json:"observed_since"`
	ReadyAt        *time.Time              `json:"ready_at"`
	Warnings       []string                `json:"warnings"`
	Hosts          []egressProposalHost    `json:"hosts"`
	Skipped        []egressProposalSkipped `json:"skipped"`
	Truncated      int                     `json:"truncated"`
	// CannotSee names the traffic a DNS based proposal can never include.
	CannotSee []string `json:"cannot_see"`
}

// buildEgressProposal folds saved lookups into one row per host, most asked first.
func buildEgressProposal(out *egressProposalResponse, hits []store.EgressDryRunName, allow []string, maxHosts int, now time.Time) {
	// ref: b00a298d97f3
	hosts, skipped := map[string]*egressProposalHost{}, map[string]string{}
	for _, hit := range hits {
		if egressMeshReason(hit.Reason) {
			continue
		}
		name := strings.ToLower(strings.TrimSuffix(hit.QName, "."))
		if out.ObservedSince == nil || hit.FirstSeen.Before(*out.ObservedSince) {
			first := hit.FirstSeen
			out.ObservedSince = &first
		}
		switch {
		case !egressHostRe.MatchString(name):
			skipped[name] = "invalid_host"
			continue
		case hit.Reason != network.ReasonForwarded && hit.Reason != network.ReasonCached:
			skipped[name] = "lookup_failed"
			continue
		}
		row := hosts[name]
		if row == nil {
			row = &egressProposalHost{
				Host: name, Port: egressProposalPort, FirstSeen: hit.FirstSeen,
				AlreadyAllowed: slices.ContainsFunc(allow, func(a string) bool { return egressHostMatches(a, name) }),
			}
			hosts[name] = row
		}
		row.Count += hit.Count
		if hit.FirstSeen.Before(row.FirstSeen) {
			row.FirstSeen = hit.FirstSeen
		}
		if hit.LastSeen.After(row.LastSeen) {
			row.LastSeen = hit.LastSeen
		}
	}
	for _, row := range hosts {
		out.Hosts = append(out.Hosts, *row)
	}
	slices.SortFunc(out.Hosts, func(a, b egressProposalHost) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Host, b.Host))
	})
	if maxHosts > 0 && len(out.Hosts) > maxHosts {
		out.Truncated = len(out.Hosts) - maxHosts
		out.Hosts = out.Hosts[:maxHosts]
	}
	for name, code := range skipped {
		if hosts[name] == nil {
			out.Skipped = append(out.Skipped, egressProposalSkipped{Name: name, ReasonCode: code})
		}
	}
	slices.SortFunc(out.Skipped, func(a, b egressProposalSkipped) int { return cmp.Compare(a.Name, b.Name) })
	if out.ObservedSince == nil {
		out.State = egressProposalNoData
		return
	}
	need := time.Duration(min(out.Days*24, out.RetentionHours)) * time.Hour
	seen := now.Sub(*out.ObservedSince)
	out.CoveredHours = int(seen / time.Hour)
	ready := out.ObservedSince.Add(need)
	out.ReadyAt, out.State = &ready, egressProposalWatching
	// Saved counters are hourly, so the last hour of the window may already be swept.
	if seen >= need-time.Hour {
		out.State = egressProposalReady
	}
}

func (rt *Router) handleAppEgressProposal(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	days := egressProposalDays
	if raw := r.URL.Query().Get("days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > egressProposalMaxDays {
			writeError(w, http.StatusBadRequest, "days must be between 1 and 30")
			return
		}
		days = n
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: egress proposal: load app failed", err, slog.String("name", name))
		return
	}
	out := egressProposalResponse{
		App: name, State: egressProposalOff, Days: days, Warnings: []string{}, Hosts: []egressProposalHost{}, Skipped: []egressProposalSkipped{},
		CannotSee: []string{"bare_ip", "ports", "outside_mesh_dns", "other_servers"},
	}
	if rt.runtimeSettings != nil {
		out.RetentionHours = rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyDNSQueryLogRetention)
	}
	switch {
	case rt.egressLog == nil:
		out.OffReason = "unavailable"
	case !rt.dnsQueryLog.Enabled():
		out.OffReason = "query_log_off"
	case rt.dnsQueryLog.Privacy() == network.QueryPrivacyCountersOnly:
		out.OffReason = "privacy_counters_only"
	case out.RetentionHours <= 0:
		out.OffReason = "persistence_off"
	}
	if out.OffReason != "" {
		writeJSON(w, http.StatusOK, out)
		return
	}
	if out.RetentionHours < days*24 {
		out.Warnings = append(out.Warnings, "retention_short")
	}
	hits, _, err := rt.egressReportHits(r.Context(), name, min(days*24, out.RetentionHours))
	if err != nil {
		rt.internalError(w, "api: egress proposal: read saved names failed", err, slog.String("name", name))
		return
	}
	var allow []string
	if svc.Egress != nil {
		for _, a := range svc.Egress.Allow {
			allow = append(allow, a.Host)
		}
	}
	buildEgressProposal(&out, hits, allow, rt.egressMaxEntries(r.Context()), time.Now().UTC())
	writeJSON(w, http.StatusOK, out)
}
