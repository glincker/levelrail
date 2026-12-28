package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/cloudconn"
	"github.com/glincker/levelrail/internal/platformimport"
	"github.com/glincker/levelrail/internal/store"
)

// resolveImportCloudAccount fills req.Token from a connected cloud account. The stored
// credential only ever goes to the provider's own API, never to a caller-given URL.
func (rt *Router) resolveImportCloudAccount(w http.ResponseWriter, r *http.Request, req *platformImportRequest) bool {
	// ref: 01908cc43007
	if req.CloudAccountID == "" {
		return true
	}
	switch {
	case platformimport.Platform(req.Platform) != platformimport.DigitalOcean:
		writeError(w, http.StatusBadRequest, "cloud_account_id is only supported for the digitalocean platform")
		return false
	case req.Token != "" || req.URL != "":
		writeError(w, http.StatusBadRequest, "send cloud_account_id without token or url")
		return false
	case !rt.callerHasAbility(r, AbilityRoot):
		writeError(w, http.StatusForbidden, "using a stored cloud credential needs the root ability")
		return false
	}
	st, ok := rt.cloudAcctStore()
	if !ok {
		writeError(w, http.StatusNotImplemented, "cloud accounts are not available on this store")
		return false
	}
	a, err := st.GetCloudAccount(r.Context(), req.CloudAccountID)
	if err != nil {
		writeError(w, http.StatusNotFound, "cloud account not found")
		return false
	}
	if a.Provider != cloudconn.ProviderDigitalOcean {
		writeError(w, http.StatusBadRequest, "cloud account is not a DigitalOcean account")
		return false
	}
	if a.Status == store.CloudAccountStatusDisabled {
		writeError(w, http.StatusConflict, "cloud account is disabled")
		return false
	}
	token, err := rt.accountCredential(r.Context(), a)
	if err != nil {
		writeError(w, http.StatusBadRequest, "no credential is stored for this account")
		return false
	}
	req.Token = token
	rt.auditCloud(r, "cloud.account.import_read", map[string]any{"provider": a.Provider, "account": a.ID})
	return true
}
