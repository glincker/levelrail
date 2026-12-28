package api

import (
	"context"
	"crypto/x509"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Certificate states a client sees before it connects.
const (
	connectCertPublic     = "public"
	connectCertInternal   = "internal"
	connectCertPlainHTTP  = "plain_http"
	connectCertUnverified = "unverified"
)

type clientConnectCertificate struct {
	State       string    `json:"state"`
	Fingerprint string    `json:"fingerprint_sha256,omitempty"`
	NotAfter    time.Time `json:"not_after,omitzero"`
}

type clientConnectInfoResponse struct {
	instanceResource
	URL           string                   `json:"url"`
	URLConfigured bool                     `json:"url_configured"`
	Command       string                   `json:"command"`
	Certificate   clientConnectCertificate `json:"certificate"`
}

// handleClientConnectInfo returns what a person needs to connect another computer. It carries no
// credential.
func (rt *Router) handleClientConnectInfo(w http.ResponseWriter, r *http.Request) {
	// ref: df1936229f0d
	info, err := rt.instanceInfo(r.Context())
	if err != nil {
		rt.internalError(w, "api: connect info: instance", err)
		return
	}
	out := clientConnectInfoResponse{instanceResource: rt.instanceResourceFrom(info)}
	out.URL = rt.advertisedURL(r.Context())
	out.URLConfigured = out.URL != ""
	if out.URLConfigured {
		out.Certificate = rt.connectCertificate(r.Context(), out.URL)
	} else {
		// Request derived, so it is shown but never dialed.
		out.URL = deviceVerificationBase(r)
		out.Certificate = clientConnectCertificate{State: connectCertUnverified}
		if strings.HasPrefix(out.URL, "http://") {
			out.Certificate.State = connectCertPlainHTTP
		}
	}
	out.Command = rt.brand.ClientCommand() + " connect " + out.URL
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// connectCertificate reads the certificate served at a configured dashboard URL.
func (rt *Router) connectCertificate(ctx context.Context, raw string) clientConnectCertificate {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return clientConnectCertificate{State: connectCertUnverified}
	}
	if u.Scheme != "https" {
		return clientConnectCertificate{State: connectCertPlainHTTP}
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	ctx, cancel := context.WithTimeout(ctx, probeDialTimeout)
	defer cancel()
	chain, err := rt.tlsServed().dial(ctx, net.JoinHostPort(u.Hostname(), port), u.Hostname())
	if err != nil || len(chain) == 0 {
		return clientConnectCertificate{State: connectCertUnverified}
	}
	leaf := chain[0]
	out := clientConnectCertificate{State: connectCertInternal, Fingerprint: certFingerprint(leaf), NotAfter: leaf.NotAfter.UTC()}
	intermediates := x509.NewCertPool()
	for _, c := range chain[1:] {
		intermediates.AddCert(c)
	}
	// The server may trust its own internal root, so that issuer is never "public".
	if _, err := leaf.Verify(x509.VerifyOptions{DNSName: u.Hostname(), Intermediates: intermediates}); err == nil && !isInternalIssuer(leaf.Issuer.CommonName) {
		out.State = connectCertPublic
	}
	return out
}
