package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/dnsnames"
	"github.com/glincker/levelrail/internal/store"
)

// appAliasesBody is the whole alias list of one app; PUT replaces it.
type appAliasesBody struct {
	Aliases []string `json:"aliases"`
}

const maxAppAliasesBody = 1 << 14

// handleGetAppAliases lists the extra DNS names an app answers to on shared networks.
//
// handleGetAppAliases handles GET /api/v1/apps/{name}/aliases.
func (rt *Router) handleGetAppAliases(w http.ResponseWriter, r *http.Request) {
	// ref: 45016b3dafd5
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get app aliases", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, appAliasesBody{Aliases: nonNilStrings(svc.InternalDNSNames)})
}

// handleSetAppAliases replaces the extra DNS names of an app. Names that clash
// with another app's name or alias are refused with 409.
//
// handleSetAppAliases handles PUT /api/v1/apps/{name}/aliases.
func (rt *Router) handleSetAppAliases(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if rt.refuseIfProtected(w, r, name) {
		return
	}
	req, ok := decodeJSON[appAliasesBody](w, r, maxAppAliasesBody)
	if !ok {
		return
	}
	defer lockAppName(name)()
	existing, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: set app aliases: load", err, slog.String("name", name))
		return
	}
	if refuseBuildOnly(w, *existing) {
		return
	}
	names := req.Aliases
	if err := rt.checkAppDNSNames(r.Context(), name, &names); err != nil {
		status := http.StatusBadRequest
		if isDNSConflict(err) {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}
	next := *existing
	next.InternalDNSNames = names
	saved, err := rt.saveOwned(r.Context(), next, func(fresh store.DesiredService) store.DesiredService {
		fresh.InternalDNSNames = names
		return fresh
	})
	if err != nil {
		rt.internalError(w, "api: set app aliases: save", err, slog.String("name", name))
		return
	}
	rt.changes.Publish(changeApps, name)
	writeJSON(w, http.StatusOK, appAliasesBody{Aliases: nonNilStrings(saved.InternalDNSNames)})
}

// isDNSConflict reads the frozen code checkAppDNSNames puts in front of the message.
func isDNSConflict(err error) bool {
	return strings.HasPrefix(err.Error(), dnsnames.CodeConflict+":")
}
