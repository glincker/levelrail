package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/sharemount"
	"github.com/glincker/levelrail/internal/store"
)

// networkShareTestTimeout bounds the reachability dial.
const networkShareTestTimeout = 10 * time.Second

type networkShareTestResult struct {
	// Mounted means the path and sign in were proven, not only the port.
	Mounted bool `json:"mounted"`
}

// handleTestNetworkShare handles POST /api/v1/network-shares/{id}/test: it
// dials the NAS, then mounts the share on this node and removes it. The mount
// signs in with the stored password, so it needs write:sensitive: repeated
// failures can get the control plane blocked by the NAS.
func (rt *Router) handleTestNetworkShare(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	share, err := rt.networkShares.GetNetworkShare(r.Context(), id)
	if errors.Is(err, store.ErrNetworkShareNotFound) {
		writeError(w, http.StatusNotFound, "network share not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: test network share: load failed", err, slog.String("id", id))
		return
	}

	addr := sharemount.Address(share)
	ctx, cancel := context.WithTimeout(r.Context(), networkShareTestTimeout)
	defer cancel()
	conn, err := rt.doctorDialContextOrDefault()(ctx, "tcp", addr)
	if err != nil {
		cause := fmt.Sprintf("could not reach %s: %s", addr, err)
		writeError(w, http.StatusBadGateway, sharemount.Explain(share.Protocol, share.Host, cause))
		return
	}
	_ = conn.Close()

	switch err := rt.verifyShareMount(r, share); {
	case errors.Is(err, sharemount.ErrCannotVerify):
		w.WriteHeader(http.StatusNoContent)
	case err != nil:
		writeError(w, http.StatusBadGateway, err.Error())
	default:
		writeJSON(w, http.StatusOK, networkShareTestResult{Mounted: true})
	}
}

func (rt *Router) verifyShareMount(r *http.Request, share store.NetworkShare) error {
	if rt.execRuntime == nil || !rt.callerHasAbility(r, AbilityWriteSensitive) {
		return sharemount.ErrCannotVerify
	}
	runtime, err := rt.execRuntime("")
	if err != nil {
		return sharemount.ErrCannotVerify
	}
	resolver, _ := rt.networkShareSecrets.(sharemount.Secrets)
	return sharemount.New(rt.networkShares, resolver).Verify(r.Context(), runtime, share)
}
