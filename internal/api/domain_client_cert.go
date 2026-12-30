package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

// DomainClientCertStore keeps the client certificate requirement of a domain.
type DomainClientCertStore interface {
	GetDomainClientCert(ctx context.Context, domain string) (store.DomainClientCert, bool, error)
	SetDomainClientCert(ctx context.Context, domain, caPEM string) error
	DeleteDomainClientCert(ctx context.Context, domain string) error
}

const maxClientCertBody = 128 << 10

type domainClientCertResource struct {
	Domain   string     `json:"domain"`
	Required bool       `json:"required"`
	Subjects []string   `json:"ca_subjects,omitempty"`
	NotAfter *time.Time `json:"ca_not_after,omitempty"`
	// Refused means the saved CA cannot be read, so nobody gets in.
	Refused bool `json:"refused,omitempty"`
	// Pending means the change is saved but the edge has not applied it yet.
	Pending bool `json:"pending,omitempty"`
}

type setDomainClientCertRequest struct {
	CAPEM string `json:"ca_pem"`
	// Confirm accepts the server-wide effect named by clientCertConfirmMessage.
	Confirm bool `json:"confirm,omitempty"`
}

const clientCertConfirmMessage = "requiring a client certificate turns on strict SNI for every domain on this server: " +
	"a request whose TLS server name differs from its Host header, or that sends none (some outside proxies and health checks), " +
	"is refused with 421; send confirm to accept that"

func toDomainClientCertResource(domain string, row store.DomainClientCert, found bool) domainClientCertResource {
	// ref: bf0013b5da88
	res := domainClientCertResource{Domain: domain, Required: found}
	if !found {
		return res
	}
	ca, err := ingress.ParseClientCA(row.CAPEM)
	if err != nil {
		res.Refused = true
		return res
	}
	res.Subjects, res.NotAfter = ca.Subjects, &ca.NotAfter
	return res
}

func (rt *Router) writeDomainClientCert(w http.ResponseWriter, r *http.Request, domain string, pending bool) {
	row, found, err := rt.domainClientCerts.GetDomainClientCert(r.Context(), domain)
	if err != nil {
		rt.internalError(w, "api: get domain client cert failed", err, slog.String("domain", domain))
		return
	}
	res := toDomainClientCertResource(domain, row, found)
	res.Pending = pending
	writeJSON(w, http.StatusOK, res)
}

// handleGetDomainClientCert handles GET .../domains/{domain}/client-certificate.
func (rt *Router) handleGetDomainClientCert(w http.ResponseWriter, r *http.Request) {
	domain, ok := rt.requireOwnedDomain(w, r)
	if !ok {
		return
	}
	rt.writeDomainClientCert(w, r, domain, false)
}

// clientCertStopsRenewal reports that domain's certificate could no longer renew once TLS-ALPN-01 is off:
// inherited sockets have no HTTP-01, so only DNS-01 or an operator certificate is left.
func (rt *Router) clientCertStopsRenewal(ctx context.Context, settings store.IngressSettings, domain string) (bool, error) {
	if rt.doctorEdge == nil || !rt.doctorEdge.SocketActivation || !settings.EffectiveACMEEnabled() || rt.usesDNS01(ctx, domain) {
		return false, nil
	}
	if rt.domainTLSCert == nil {
		return true, nil
	}
	own, err := rt.customTLSCertDomains(ctx)
	if err != nil {
		return false, err
	}
	return !own[strings.ToLower(domain)], nil
}

// handleSetDomainClientCert handles PUT .../domains/{domain}/client-certificate.
func (rt *Router) handleSetDomainClientCert(w http.ResponseWriter, r *http.Request) {
	domain, ok := rt.requireOwnedDomain(w, r)
	if !ok {
		return
	}
	// The effect reaches every domain, so a grant on this app alone is not enough.
	if !rt.callerHasAbility(r, AbilityRoot) {
		writeError(w, http.StatusForbidden, "requiring a client certificate changes every domain on this server, so it needs the server-wide root ability")
		return
	}
	req, ok := decodeJSON[setDomainClientCertRequest](w, r, maxClientCertBody)
	if !ok {
		return
	}
	if strings.HasPrefix(domain, "*.") {
		writeError(w, http.StatusBadRequest, "client certificates can be required on an exact domain, not a wildcard")
		return
	}
	ca, err := ingress.ParseClientCA(req.CAPEM)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !ca.NotAfter.After(time.Now()) {
		writeError(w, http.StatusBadRequest, "a certificate in the bundle has expired")
		return
	}
	settings, err := rt.ingressSettings.GetIngressSettings(r.Context())
	if err != nil {
		rt.internalError(w, "api: get ingress settings failed", err)
		return
	}
	if settings.TLSTerminatedUpstream {
		writeError(w, http.StatusConflict, "TLS ends at a proxy in front of this server, so a client certificate cannot be checked here; require it on that proxy")
		return
	}
	stops, err := rt.clientCertStopsRenewal(r.Context(), settings, domain)
	if err != nil {
		rt.internalError(w, "api: check certificate renewal failed", err, slog.String("domain", domain))
		return
	}
	if stops {
		writeError(w, http.StatusConflict, "this certificate could no longer renew: socket activation turns HTTP-01 off and a client certificate turns TLS-ALPN-01 off; set up DNS-01 or upload one first")
		return
	}
	if !req.Confirm {
		writeCodedError(w, http.StatusConflict, "confirm_required", clientCertConfirmMessage)
		return
	}
	if err := rt.domainClientCerts.SetDomainClientCert(r.Context(), domain, ca.PEM); err != nil {
		rt.internalError(w, "api: set domain client cert failed", err, slog.String("domain", domain))
		return
	}
	applied := rt.applyAccessChange(r.Context(), domain)
	rt.writeDomainClientCert(w, r, domain, applied != "live")
}

// handleClearDomainClientCert handles DELETE .../domains/{domain}/client-certificate.
func (rt *Router) handleClearDomainClientCert(w http.ResponseWriter, r *http.Request) {
	domain, ok := rt.requireOwnedDomain(w, r)
	if !ok {
		return
	}
	if err := rt.domainClientCerts.DeleteDomainClientCert(r.Context(), domain); err != nil {
		rt.internalError(w, "api: clear domain client cert failed", err, slog.String("domain", domain))
		return
	}
	applied := rt.applyAccessChange(r.Context(), domain)
	rt.writeDomainClientCert(w, r, domain, applied != "live")
}
