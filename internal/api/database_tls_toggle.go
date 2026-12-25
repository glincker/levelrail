package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"

	"github.com/glincker/levelrail/internal/dbaccess"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

type databaseTLSModeStore interface {
	GetDatabaseTLSMode(ctx context.Context, database string) (string, error)
	SetDatabaseTLSMode(ctx context.Context, database, mode string) error
}

type databaseTLSValueDeleter interface {
	DeleteValue(ctx context.Context, serviceName, envKey string) error
}

type databaseTLSToggleRequest struct {
	Enabled bool `json:"enabled"`
	// Mode "optional" serves TLS next to the plain port (Redis, Valkey, KeyDB) and implies enabled.
	Mode string `json:"mode,omitempty"`
}

type databaseTLSToggleResponse struct {
	Database string `json:"database"`
	Mode     string `json:"mode"`
	Enabled  bool   `json:"enabled"`
}

func (rt *Router) databaseTLSModeStore() (databaseTLSModeStore, bool) {
	m, ok := rt.dbAccess.(databaseTLSModeStore)
	return m, ok
}

// databaseTLSMode returns the stored mode, or default when unreadable so a read never blocks a page.
func (rt *Router) databaseTLSMode(ctx context.Context, name string) string {
	m, ok := rt.databaseTLSModeStore()
	if !ok {
		return store.DatabaseTLSModeDefault
	}
	mode, err := m.GetDatabaseTLSMode(ctx, name)
	if err != nil {
		rt.logger.Warn("api: database tls mode unreadable", slog.String("name", name), slog.String("error", err.Error()))
		return store.DatabaseTLSModeDefault
	}
	return mode
}

// handleSetDatabaseTLSEnabled handles PUT /api/v1/databases/{name}/tls: switches server TLS for the engines store.DatabaseTLSToggleable reports.
func (rt *Router) handleSetDatabaseTLSEnabled(w http.ResponseWriter, r *http.Request) {
	var req databaseTLSToggleRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, errBadBody)
		return
	}
	modes, ok := rt.databaseTLSModeStore()
	if !ok || rt.dbAccess == nil {
		writeError(w, http.StatusNotImplemented, errDatabaseAccessOff)
		return
	}
	d, ok := rt.dbAccessDatabase(w, r)
	if !ok {
		return
	}
	if !store.DatabaseTLSToggleable(d.Engine) {
		writeError(w, http.StatusBadRequest, "TLS can be switched for MySQL, MariaDB, MongoDB, Redis, Valkey, KeyDB, Dragonfly, ClickHouse, Meilisearch, Qdrant, Typesense and NATS databases only")
		return
	}
	if req.Mode != "" && req.Mode != store.DatabaseTLSModeOptional {
		writeError(w, http.StatusBadRequest, "mode must be optional, or omit it and use enabled")
		return
	}
	if req.Mode == store.DatabaseTLSModeOptional {
		if !database.SupportsRedisPassword(d.Engine) || d.Engine == store.EngineDragonfly {
			writeError(w, http.StatusBadRequest, "optional TLS is available for Redis, Valkey and KeyDB databases only")
			return
		}
		req.Enabled = true
	}
	mode := store.DatabaseTLSModeOff
	if req.Enabled {
		mode = store.DatabaseTLSModeOn
		if req.Mode == store.DatabaseTLSModeOptional {
			mode = store.DatabaseTLSModeOptional
		}
	}
	newPassword := false
	if req.Enabled && d.Engine == store.EngineDragonfly {
		var ok bool
		if newPassword, ok = rt.ensureDragonflyPassword(w, r, d.Name); !ok {
			return
		}
	}
	if !req.Enabled {
		del, canDelete := rt.secrets.(databaseTLSValueDeleter)
		if !canDelete {
			writeError(w, http.StatusNotImplemented, "this control plane has no master key configured, so TLS cannot be switched")
			return
		}
		for _, key := range []string{database.TLSCertEnvKey, database.TLSKeyEnvKey} {
			if err := del.DeleteValue(r.Context(), d.Name, key); err != nil {
				rt.internalError(w, "api: database tls: remove material failed", err, slog.String("name", d.Name))
				return
			}
		}
	}
	if err := modes.SetDatabaseTLSMode(r.Context(), d.Name, mode); err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		if newPassword {
			// The password was only created for this switch, so a failed save must not leave it behind.
			if del, ok := rt.secrets.(databaseTLSValueDeleter); ok {
				_ = del.DeleteValue(r.Context(), d.Name, database.RedisPasswordEnvKey)
			}
		}
		rt.internalError(w, "api: database tls: save mode failed", err, slog.String("name", d.Name))
		return
	}
	rt.auditDatabaseAccess(r, dbaccess.ActionTLSToggle, d.Name, mode, http.StatusOK)
	rt.logger.Info("api: database tls switched", slog.String("database", d.Name), slog.String("mode", mode))
	// The url scheme and password resolve when an app's container is created, so linked apps need a restart.
	rt.flagPoolerLinkedApps(r.Context(), d.Name)
	rt.nudgeController(database.ControllerName(d.Name))
	writeJSON(w, http.StatusOK, databaseTLSToggleResponse{Database: d.Name, Mode: mode, Enabled: req.Enabled})
}

// enableTLSAtCreate stores TLS mode on for engines that start with TLS. A failure is
// logged and leaves the database on the engine default rather than failing the create.
func (rt *Router) enableTLSAtCreate(ctx context.Context, name, engine string) {
	if !store.DatabaseTLSOnAtCreate(engine) {
		return
	}
	var modes databaseTLSModeStore
	if m, ok := rt.databases.(databaseTLSModeStore); ok {
		modes = m
	} else if m, ok := rt.databaseTLSModeStore(); ok {
		modes = m
	}
	if modes == nil {
		return
	}
	if err := modes.SetDatabaseTLSMode(ctx, name, store.DatabaseTLSModeOn); err != nil {
		rt.logger.Warn("api: create database: enable tls failed", slog.String("name", name), slog.String("error", err.Error()))
	}
}

// dragonflyPasswordMu makes check-then-store atomic within the control plane, so two
// switches racing cannot store two passwords and leave the server on the loser's.
var dragonflyPasswordMu sync.Mutex

// ensureDragonflyPassword stores a generated password before TLS turns on, because
// Dragonfly refuses TLS without one. An existing password is kept; created reports a new one.
func (rt *Router) ensureDragonflyPassword(w http.ResponseWriter, r *http.Request, name string) (created, ok bool) {
	if rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "this control plane has no master key configured, so the password TLS needs cannot be stored")
		return false, false
	}
	created, err := rt.storeDragonflyPassword(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: database tls: password failed", err, slog.String("name", name))
		return false, false
	}
	return created, true
}

// storeDragonflyPassword keeps an existing password and otherwise stores a new one.
func (rt *Router) storeDragonflyPassword(ctx context.Context, name string) (bool, error) {
	dragonflyPasswordMu.Lock()
	defer dragonflyPasswordMu.Unlock()
	exists, err := rt.secrets.Exists(ctx, name, database.RedisPasswordEnvKey)
	if err != nil || exists {
		return false, err
	}
	password, err := newCachePassword()
	if err != nil {
		return false, err
	}
	if err := rt.secrets.SetValueGuarded(ctx, name, database.RedisPasswordEnvKey, password, false); err != nil {
		return false, err
	}
	return true, nil
}
