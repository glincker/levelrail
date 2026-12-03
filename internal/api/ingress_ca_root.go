package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
)

// ingressCARootResource is GET /api/v1/settings/ingress/ca-root's wire shape.
type ingressCARootResource struct {
	Certificate       string    `json:"certificate"`
	SHA256Fingerprint string    `json:"sha256_fingerprint"`
	Subject           string    `json:"subject"`
	NotAfter          time.Time `json:"not_after"`
}

// handleGetIngressCARoot returns the public certificate and fingerprint of this
// instance's own certificate authority, never any key.
func (rt *Router) handleGetIngressCARoot(w http.ResponseWriter, r *http.Request) {
	// ref: ba630b3ca6f0
	root, err := ingress.LoadInternalRootCA(r.Context(), rt.certs)
	if errors.Is(err, ingress.ErrNoInternalRoot) {
		writeError(w, http.StatusNotFound, "this server has not created its own certificate authority yet: it does once a route uses it")
		return
	}
	if err != nil {
		rt.internalError(w, "api: load internal root certificate", err)
		return
	}
	writeJSON(w, http.StatusOK, ingressCARootResource{
		Certificate: string(root.PEM), SHA256Fingerprint: root.Fingerprint, Subject: root.Subject, NotAfter: root.NotAfter,
	})
}
