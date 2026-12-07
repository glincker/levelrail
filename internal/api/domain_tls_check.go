package api

import (
	"context"
	"net/http"

	"github.com/glincker/levelrail/internal/cutoververify"
)

// domainTLSCheckResource is GET /api/v1/domains/{domain}/tls-check's body.
type domainTLSCheckResource struct {
	Domain   string                           `json:"domain"`
	Versions []cutoververify.TLSVersionResult `json:"versions"`
	Chain    []cutoververify.TLSChainCert     `json:"chain,omitempty"`
	Note     string                           `json:"note,omitempty"`
}

// handleDomainTLSCheck handshakes the served domain at each TLS version.
// AbilityRead like the doctor: it only probes, through the pinned public-address dialer.
func (rt *Router) handleDomainTLSCheck(w http.ResponseWriter, r *http.Request) {
	// ref: 94ed73cf5d38
	app, domain := rt.diagnoseOwner(w, r)
	if app == "" {
		return
	}
	lctx, cancel := context.WithTimeout(r.Context(), domainCheckLookupTimeout)
	addrs, err := rt.lookupHost(lctx, domain)
	cancel()
	out := domainTLSCheckResource{Domain: domain, Versions: []cutoververify.TLSVersionResult{}}
	if err != nil || len(addrs) == 0 {
		out.Note = "the domain does not resolve, so there is nothing to probe"
		writeJSON(w, http.StatusOK, out)
		return
	}
	timeout := envDuration(envDomainDoctorProbeTimeout, defaultDomainDoctorProbe)
	rep := cutoververify.NetProber{Timeout: timeout}.TLSVersions(r.Context(), domain, addrs)
	out.Versions, out.Chain = rep.Versions, rep.Chain
	writeJSON(w, http.StatusOK, out)
}
