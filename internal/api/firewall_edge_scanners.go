package api

import (
	"net/http"
	"net/netip"
	"time"

	"github.com/glincker/levelrail/internal/edgefw"
)

// handledAddress reports whether an enabled IP rule or a ban already decides ip everywhere.
func handledAddress(rules []edgefw.Rule, bans []edgefw.Ban, ip netip.Addr) bool {
	for _, b := range bans {
		if b.IP == ip {
			return true
		}
	}
	for _, r := range rules {
		if _, ok := r.IPList(); !ok || !r.Enabled || r.DryRun || r.Scope != "" {
			continue
		}
		if edgefw.CoversIP(r, ip) {
			return true
		}
	}
	return false
}

// handleListFirewallEdgeScanners handles GET /api/v1/firewall/edge/scanners.
func (rt *Router) handleListFirewallEdgeScanners(w http.ResponseWriter, r *http.Request) {
	if rt.limitedCallerRefused(w, r) {
		return
	}
	rules, err := rt.edgeFW.loadRules(r.Context())
	if err != nil {
		rt.internalError(w, "api: list firewall scanners failed", err)
		return
	}
	now := time.Now()
	bans := rt.edgeFW.engine.Bans.List(now)
	out := []edgefw.Suspect{}
	for _, s := range rt.edgeFW.engine.Scanners.List(now) {
		if !handledAddress(rules, bans, s.IP) {
			out = append(out, s)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// handleDismissFirewallEdgeScanner handles DELETE /api/v1/firewall/edge/scanners/{ip}.
func (rt *Router) handleDismissFirewallEdgeScanner(w http.ResponseWriter, r *http.Request) {
	if rt.limitedCallerRefused(w, r) {
		return
	}
	ip, err := netip.ParseAddr(r.PathValue("ip"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "ip must be an IP address")
		return
	}
	if !rt.edgeFW.engine.Scanners.Dismiss(ip.Unmap(), time.Now()) {
		writeError(w, http.StatusNotFound, "no suggestion for this address")
		return
	}
	rt.auditFirewall(r, auditFirewallScannerDismissed, map[string]string{"ip": ip.String()})
	w.WriteHeader(http.StatusNoContent)
}
