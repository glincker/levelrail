package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/dnsleftover"
	"github.com/glincker/levelrail/internal/dnszones"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// Per record outcomes of a leftover delete.
const leftoverDeleteCeiling = 20

// Outcomes.
const (
	leftoverDeleted      = "deleted"
	leftoverChanged      = "changed"
	leftoverNowInUse     = "not_leftover"
	leftoverGone         = "not_found"
	leftoverFailed       = "failed"
	leftoverNotAttempted = "not_attempted"
)

type dnsLeftoverRef struct {
	Name   string   `json:"name"`
	Type   string   `json:"type"`
	Values []string `json:"values"`
}

type dnsLeftoverDeleteRequest struct {
	Records []dnsLeftoverRef `json:"records"`
}

type dnsLeftoverDeleteResult struct {
	Name   string   `json:"name"`
	Type   string   `json:"type"`
	Values []string `json:"values"`
	Result string   `json:"result"`
	Error  string   `json:"error,omitempty"`
}

type dnsLeftoverDeleteResponse struct {
	Zone    string                    `json:"zone"`
	Deleted int                       `json:"deleted"`
	Results []dnsLeftoverDeleteResult `json:"results"`
}

// handleDeleteDNSLeftovers deletes the chosen DNS records that nothing uses any more.
// Before every delete it reads the zone and then every local source again, and
// removes only a record that still is a leftover with the values the caller saw.
func (rt *Router) handleDeleteDNSLeftovers(w http.ResponseWriter, r *http.Request) {
	// ref: bcdf63ee2560
	if rt.callerIsAgent(r) || agentNameFrom(r.Context()) != "" {
		writeError(w, http.StatusForbidden, "agent tokens cannot delete DNS records")
		return
	}
	var req dnsLeftoverDeleteRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	limit := leftoverDeleteCeiling
	if rt.runtimeSettings != nil {
		limit = min(rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyDNSLeftoversDeleteMax), leftoverDeleteCeiling)
	}
	if len(req.Records) == 0 || len(req.Records) > limit {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("send between 1 and %d records", limit))
		return
	}
	p, z, ok := rt.requireZone(w, r)
	if !ok {
		return
	}
	accounts, checked, err := rt.leftoverAccounts(r.Context())
	if err != nil {
		rt.writeLeftoverError(w, &leftoverError{"a Cloudflare account could not be read", err})
		return
	}
	if !checked {
		writeError(w, http.StatusConflict, "not every DNS account can be checked, so nothing is deleted")
		return
	}
	others, err := rt.leftoverScan(r.Context(), accounts, leftoverZoneKey(p.Name(), z.ID))
	if err != nil {
		rt.writeLeftoverError(w, err)
		return
	}
	// The audit row must be written even when the caller goes away mid request.
	audit := r.WithContext(context.WithoutCancel(r.Context()))
	resp := dnsLeftoverDeleteResponse{Zone: z.Name, Results: make([]dnsLeftoverDeleteResult, 0, len(req.Records))}
	stopped := false
	for _, ref := range req.Records {
		name, typ := dnszones.RelativeName(ref.Name, z.Name), strings.ToUpper(ref.Type)
		res := dnsLeftoverDeleteResult{Name: name, Type: typ, Values: ref.Values}
		if stopped {
			res.Result = leftoverNotAttempted
			resp.Results = append(resp.Results, res)
			continue
		}
		found, err := rt.leftoverCheck(r.Context(), p, z, others)
		if err != nil {
			rt.logger.Warn("api: delete dns leftovers: check failed", slog.String("error", err.Error()))
			res.Result, res.Error = leftoverFailed, "the check failed, nothing further is deleted"
			var le *leftoverError
			if errors.As(err, &le) {
				res.Error = le.public + ", nothing further is deleted"
			}
			stopped = true
			resp.Results = append(resp.Results, res)
			continue
		}
		items := found.items
		match := func(it dnsleftover.Item) bool { return it.Name == name && it.Type == typ }
		i := slices.IndexFunc(items, match)
		switch {
		case i < 0:
			res.Result = leftoverGone
		case slices.ContainsFunc(items, func(it dnsleftover.Item) bool { return match(it) && !it.Deletable() }):
			res.Result = leftoverNowInUse
		case !sameValues(ref.Values, items[i].Values):
			res.Result = leftoverChanged
		default:
			subject := name + "/" + typ + " " + strings.Join(items[i].Values, ",")
			if err := p.DeleteRecordSet(r.Context(), z, dnszones.Key{Name: name, Type: typ}); err != nil {
				res.Result, res.Error = leftoverFailed, err.Error()
				rt.auditDNS(audit, auditDNSRecordDelete, z, subject, http.StatusBadGateway)
				// A refused delete usually means a missing permission or a rate limit.
				stopped = true
				break
			}
			res.Result = leftoverDeleted
			resp.Deleted++
			rt.auditDNS(audit, auditDNSRecordDelete, z, subject, http.StatusOK)
		}
		resp.Results = append(resp.Results, res)
	}
	writeJSON(w, http.StatusOK, resp)
}
