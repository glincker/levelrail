package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/bindaddr"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

// databasePublicAccessResource is PUT/DELETE
// /api/v1/databases/{name}/public-access's response body: just the three
// fields that endpoint actually changes, the same "deliberately its own
// small type, not a reuse of databaseResource" reasoning
// backupScheduleResource's own doc comment gives (backups.go).
type databasePublicAccessResource struct {
	DatabaseName       string `json:"database_name"`
	PubliclyAccessible bool   `json:"publicly_accessible"`
	PublicPort         int    `json:"public_port,omitempty"`
	// BindAddress: see setDatabasePublicAccessRequest's own field doc
	// comment for what this holds and its default.
	BindAddress string `json:"bind_address,omitempty"`
}

// setDatabasePublicAccessRequest is handleSetDatabasePublicAccess's
// request body. Port is optional: 0 (the zero value, indistinguishable
// from "omitted" in this handler, the same convention
// setBackupScheduleRequest's own Retain field already uses) means "auto-
// assign the next free port", store.SetDatabasePublicAccess's own
// default when requestedPort is 0. BindAddress is optional too: empty
// resolves to internal/bindaddr.Default ("private", loopback only); an
// explicit "public" opts into every interface, the same "private" and
// "public" vocabulary internal/spec's own bind_address field uses for
// app services.
type setDatabasePublicAccessRequest struct {
	Port        int    `json:"port,omitempty"`
	BindAddress string `json:"bind_address,omitempty"`
}

// reservedControlPlanePorts are ports this control plane's own listeners
// already use (cmd/levelrail's defaultHTTPAddr ":8080", defaultAgentAddr
// ":9443") plus the two Caddy ingress binds every embedded install
// reserves. An explicit public-access port request landing on one of
// these would silently fail to bind or, worse, collide with a listener
// already using it, so this handler rejects the request outright rather
// than letting Docker's own bind error surface later as an opaque
// reconcile failure.
var reservedControlPlanePorts = map[int]bool{
	80:   true,
	443:  true,
	8080: true,
	9443: true,
}

// handleSetDatabasePublicAccess handles
// PUT /api/v1/databases/{name}/public-access: the missing link that lets
// an operator connect a database GUI tool (pgAdmin, TablePlus,
// RedisInsight) to a managed database from their own machine, not just
// from inside the Docker network. store.SetDatabasePublicAccess does the
// real work (port allocation or validation, persisted atomically); this
// handler is request validation plus the not-found/conflict mapping.
//
// A requested port outside the ephemeral-safe range this control plane
// itself never binds (1024-65535, reservedControlPlanePorts excluded) is
// rejected as a 400 rather than passed through to Docker, the same
// "validate everything this handler can before ever writing state"
// discipline handleSetBackupSchedule's own doc comment describes for its
// cron expression.
func (rt *Router) handleSetDatabasePublicAccess(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	desired, err := rt.databases.GetDesiredDatabase(r.Context(), name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	} else if err != nil {
		rt.logger.Error("api: set database public access: load database failed", slog.String("error", err.Error()), slog.String("name", name))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	var req setDatabasePublicAccessRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Port != 0 {
		if req.Port < 1024 || req.Port > 65535 {
			writeError(w, http.StatusBadRequest, "port must be between 1024 and 65535")
			return
		}
		if reservedControlPlanePorts[req.Port] {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("port %d is reserved by the control plane itself", req.Port))
			return
		}
	}
	if req.BindAddress != "" {
		if err := bindaddr.Validate(req.BindAddress); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	bindAddress := req.BindAddress
	if bindAddress == "" {
		bindAddress = bindaddr.Default
	}
	if (desired.Engine == store.EngineMemcached || desired.Engine == store.EngineDynamoDB) && bindAddress != bindaddr.Default {
		writeError(w, http.StatusBadRequest, desired.Engine+" has no authentication: it can only be exposed on the host's loopback address")
		return
	}

	hasPassword := false
	if database.SupportsRedisPassword(desired.Engine) && rt.secrets != nil {
		hasPassword, err = rt.secrets.Exists(r.Context(), name, database.RedisPasswordEnvKey)
		if err != nil {
			rt.internalError(w, "api: set database public access: check password failed", err, slog.String("name", name))
			return
		}
	}
	if database.RefusesPublicBind(desired.Engine, hasPassword, bindAddress) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("%s has no password, so it can only be exposed on the host's loopback address: use bind_address private and reach it through an SSH tunnel or the private network", desired.Engine))
		return
	}

	port, err := rt.claimDatabasePublicPort(r.Context(), name, req.Port, bindAddress)
	var held *exposureError
	switch {
	case errors.As(err, &held):
		rt.writeExposureError(w, r, held)
		return
	case errors.Is(err, store.ErrDatabaseNotFound):
		writeError(w, http.StatusNotFound, "database not found")
		return
	case errors.Is(err, store.ErrPublicPortInUse):
		const msg = "that port is already assigned to another database"
		if !rt.writePortSuggestion(w, r, http.StatusConflict, errorCodeForStatus(http.StatusConflict), msg, req.Port) {
			writeError(w, http.StatusConflict, msg)
		}
		return
	case errors.Is(err, store.ErrPublicPortRangeExhausted):
		writeError(w, http.StatusConflict, "no free port available for auto-assignment; request a specific port instead")
		return
	case err != nil:
		rt.logger.Error("api: set database public access failed", slog.String("error", err.Error()), slog.String("name", name))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	writeJSON(w, http.StatusOK, databasePublicAccessResource{
		DatabaseName:       name,
		PubliclyAccessible: true,
		PublicPort:         port,
		BindAddress:        bindAddress,
	})
}

// databaseHostHolders is every host port an app or the platform holds on this node. A port clash only
// shows once the reconciler has removed the running database container, so it is refused up front.
func (rt *Router) databaseHostHolders(ctx context.Context, self string) (map[int]portHolder, error) {
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	taken := rt.takenHostPorts(ctx, self)
	remote := map[string]bool{}
	for _, s := range svcs {
		if !rt.isLocalNode(s.NodeID) {
			remote[s.Name] = true
		}
	}
	for p, h := range taken {
		if (h.Kind == holderKindApp || h.Kind == holderKindStream) && remote[h.Holder] {
			delete(taken, p)
		}
	}
	for _, s := range svcs {
		if !rt.isLocalNode(s.NodeID) {
			continue
		}
		if s.HostPort != nil {
			taken[*s.HostPort] = portHolder{Port: *s.HostPort, Kind: holderKindApp, Holder: s.Name}
		}
		for _, p := range s.PublishedPorts {
			if p.HostPort > 0 && p.EffectiveProtocol() == store.PortProtocolTCP {
				taken[p.HostPort] = portHolder{Port: p.HostPort, Kind: holderKindApp, Holder: s.Name}
			}
		}
		streams, err := rt.apps.ListAppStreamsForService(ctx, s.Name)
		if err != nil {
			return nil, fmt.Errorf("list streams: %w", err)
		}
		for _, st := range streams {
			taken[st.HostPort] = portHolder{Port: st.HostPort, Kind: holderKindStream, Holder: s.Name}
		}
	}
	return taken, nil
}

// claimDatabasePublicPort stores public access, refusing or skipping ports held on this node.
// It holds the lock app deploys save their ports under, so neither side passes its check before the other saves.
func (rt *Router) claimDatabasePublicPort(ctx context.Context, name string, want int, bindAddress string) (int, error) {
	rt.publishedPortsMu.Lock()
	defer rt.publishedPortsMu.Unlock()
	// Read under the lock: the port it holds now decides what needs a check.
	d, err := rt.databases.GetDesiredDatabase(ctx, name)
	if err != nil {
		return 0, fmt.Errorf("load database: %w", err)
	}
	current := 0
	if d.PubliclyAccessible {
		current = d.PublicPort
	}
	// Remote nodes' ports are unknown here, and the database's own port is already its own.
	if !rt.isLocalNode(d.NodeID) || (want != 0 && want == current) {
		return rt.databases.SetDatabasePublicAccess(ctx, d.Name, true, want, bindAddress)
	}
	taken, err := rt.databaseHostHolders(ctx, d.Name)
	if err != nil {
		return 0, err
	}
	all, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return 0, fmt.Errorf("list databases: %w", err)
	}
	claimed := map[int]bool{}
	for _, o := range all {
		if o.Name != d.Name && o.PublicPort != 0 {
			claimed[o.PublicPort] = true
		}
	}
	if want != 0 {
		// Another database's port is left to the store, which says so.
		if h, busy := taken[want]; busy && h.Kind != holderKindDatabase && (h.Kind != holderKindListener || !claimed[want]) {
			return 0, rt.portConflict(want, h)
		}
		return rt.databases.SetDatabasePublicAccess(ctx, d.Name, true, want, bindAddress)
	}
	for p := store.PublicPortRangeStart; p <= store.PublicPortRangeEnd; p++ {
		if _, busy := taken[p]; claimed[p] || (busy && p != current) {
			continue
		}
		port, err := rt.databases.SetDatabasePublicAccess(ctx, d.Name, true, p, bindAddress)
		if !errors.Is(err, store.ErrPublicPortInUse) {
			return port, err
		}
	}
	return 0, store.ErrPublicPortRangeExhausted
}

// handleClearDatabasePublicAccess handles
// DELETE /api/v1/databases/{name}/public-access: the reverse of
// handleSetDatabasePublicAccess, returning name to its default
// internal-network-only state. The next reconcile pass sees
// PubliclyAccessible flip to false and replaces the running container
// without the host port binding, the same "replace, not restart"
// consequence this feature adds a case for in
// internal/reconcile/database's own controller.
func (rt *Router) handleClearDatabasePublicAccess(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	if _, err := rt.databases.GetDesiredDatabase(r.Context(), name); errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	} else if err != nil {
		rt.logger.Error("api: clear database public access: load database failed", slog.String("error", err.Error()), slog.String("name", name))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	if _, err := rt.databases.SetDatabasePublicAccess(r.Context(), name, false, 0, ""); errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	} else if err != nil {
		rt.logger.Error("api: clear database public access failed", slog.String("error", err.Error()), slog.String("name", name))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
