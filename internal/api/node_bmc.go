package api

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/redfish"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tlspin"
)

const (
	// The slash keeps the namespace out of reach of app names.
	bmcSecretsPrefix = "_cp/bmc/" //nolint:gosec // a namespace, not a credential
	bmcBodyLimit     = 1 << 14
	bmcStepUpID      = "redfish"
	bmcStepUpReason  = "changes the power of a physical server"
	bmcDefaultEvents = 20
)

type nodeBMCResource struct {
	Connected bool            `json:"connected"`
	URL       string          `json:"url,omitempty"`
	Status    *redfish.Status `json:"status,omitempty"`
}

func (rt *Router) registerNodeBMCRoutes(mux *http.ServeMux) {
	// ref: 08c2f05991d9
	// Reports the management controller of a node with power state, sensors and events. Never the password.
	mux.HandleFunc("GET /api/v1/nodes/{id}/bmc", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleGetNodeBMC))
	// Reads the controller with the login, then stores it encrypted.
	mux.HandleFunc("PUT /api/v1/nodes/{id}/bmc", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handlePutNodeBMC))
	// Forgets the controller and its login.
	mux.HandleFunc("DELETE /api/v1/nodes/{id}/bmc/connection", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleDeleteNodeBMC))
	// Powers on or power cycles the machine; confirm must equal the node name, step-up required.
	mux.HandleFunc("POST /api/v1/nodes/{id}/bmc/power", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleNodeBMCPower))
}

func (rt *Router) bmcNode(w http.ResponseWriter, r *http.Request) (*store.Node, bool) {
	id := r.PathValue("id")
	n, err := rt.nodes.GetNode(r.Context(), id)
	if errors.Is(err, store.ErrNodeNotFound) {
		n, err = rt.nodeByName(r.Context(), id)
	}
	if errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return nil, false
	}
	if err != nil {
		rt.internalError(w, "api: bmc: get node failed", err, slog.String("node_id", id))
		return nil, false
	}
	// The route checked the path value; a node addressed by name must be checked by its id too.
	if n.ID != id && !rt.authorizeRefs(w, r, AbilityRoot, notFoundAs(http.StatusForbidden, "forbidden"), nodeRef(n.ID)) {
		return nil, false
	}
	return n, true
}

func (rt *Router) bmcClient(r *http.Request, cfg redfish.Config) *redfish.Client {
	return redfish.New(cfg, rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeyRedfishTimeout))
}

func (rt *Router) bmcError(w http.ResponseWriter, msg string, err error) {
	var cert *tlspin.UntrustedError
	var apiErr *redfish.APIError
	switch {
	case errors.Is(err, errNotConnected), errors.Is(err, redfish.ErrUnsupported):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, redfish.ErrInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.As(err, &cert):
		writeJSON(w, http.StatusConflict, map[string]string{"error": cert.Error(), "fingerprint": cert.Fingerprint})
	case errors.Is(err, redfish.ErrUnauthorized), errors.As(err, &apiErr):
		writeError(w, http.StatusBadGateway, err.Error())
	default:
		rt.logger.Warn(msg, slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, "could not reach the management controller, see the control plane log")
	}
}

func (rt *Router) handleGetNodeBMC(w http.ResponseWriter, r *http.Request) {
	n, ok := rt.bmcNode(w, r)
	if !ok {
		return
	}
	cfg, err := loadConnection[redfish.Config](r.Context(), rt, bmcSecretsPrefix+n.ID)
	if errors.Is(err, errNotConnected) {
		writeJSON(w, http.StatusOK, nodeBMCResource{})
		return
	}
	if err != nil {
		rt.internalError(w, "api: get node bmc failed", err)
		return
	}
	limit := rt.settingInt(r.Context(), runtimesettings.KeyRedfishEvents, bmcDefaultEvents)
	status, err := rt.bmcClient(r, cfg).Read(r.Context(), limit)
	if err != nil {
		rt.bmcError(w, "api: read node bmc failed", err)
		return
	}
	writeJSON(w, http.StatusOK, nodeBMCResource{Connected: true, URL: cfg.URL, Status: &status})
}

func (rt *Router) handlePutNodeBMC(w http.ResponseWriter, r *http.Request) {
	if rt.secrets == nil || rt.runtimeSettings == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return
	}
	n, ok := rt.bmcNode(w, r)
	if !ok {
		return
	}
	cfg, ok := decodeJSON[redfish.Config](w, r, bmcBodyLimit)
	if !ok {
		return
	}
	err := cfg.Validate()
	if err == nil {
		_, err = rt.bmcClient(r, cfg).Read(r.Context(), 1)
	}
	if err != nil {
		rt.bmcError(w, "api: connect node bmc failed", err)
		return
	}
	if err := rt.saveConnection(r.Context(), bmcSecretsPrefix+n.ID, cfg); err != nil {
		rt.internalError(w, "api: save node bmc failed", err)
		return
	}
	writeJSON(w, http.StatusOK, nodeBMCResource{Connected: true, URL: cfg.URL})
}

func (rt *Router) handleDeleteNodeBMC(w http.ResponseWriter, r *http.Request) {
	if n, ok := rt.bmcNode(w, r); ok {
		rt.forgetConnection(w, r, bmcSecretsPrefix+n.ID)
	}
}

func (rt *Router) handleNodeBMCPower(w http.ResponseWriter, r *http.Request) {
	n, ok := rt.bmcNode(w, r)
	if !ok {
		return
	}
	req, ok := decodeJSON[struct {
		Action  string `json:"action"`
		Confirm string `json:"confirm"`
	}](w, r, bmcBodyLimit)
	if !ok {
		return
	}
	if req.Action != redfish.ActionOn && req.Action != redfish.ActionCycle {
		writeError(w, http.StatusBadRequest, "action must be on or cycle")
		return
	}
	if req.Confirm != n.Name {
		writeError(w, http.StatusBadRequest, "confirm must equal the node name")
		return
	}
	cfg, err := loadConnection[redfish.Config](r.Context(), rt, bmcSecretsPrefix+n.ID)
	if err != nil {
		rt.bmcError(w, "api: node bmc power failed", err)
		return
	}
	if !rt.requireHubStepUp(w, r, bmcStepUpID, true, bmcStepUpReason) {
		return
	}
	if err := rt.bmcClient(r, cfg).Power(r.Context(), req.Action); err != nil {
		rt.bmcError(w, "api: node bmc power failed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
