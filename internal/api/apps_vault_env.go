package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/envrules"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretsource"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/vault"
)

// setAppVaultEnvRequest is handleSetAppVaultEnv's request body.
type setAppVaultEnvRequest struct {
	Path string `json:"path"`
	Key  string `json:"key"`
	// Conn (with Path, Key, Version) or Ref (secret://conn/path#key) names a secret connection reference.
	Conn    string `json:"conn,omitempty"`
	Version int    `json:"version,omitempty"`
	Ref     string `json:"ref,omitempty"`
}

// handleSetAppVaultEnv handles PUT /api/v1/apps/{name}/vault-env/{key}:
// declares (or replaces) one env var as resolving live from the
// platform's configured external Vault instance, the UI/CLI-facing
// equivalent of app.yaml's own { vault: { path, key } } env var syntax
// for an app that already exists, mirroring handleSetAppDatabase's own
// "dedicated single-field endpoint, not the general PUT" shape: an
// ordinary PUT /api/v1/apps/{name} would silently drop this field (and
// every other one it doesn't itself carry forward), see
// store.DB.SetServiceVaultEnvVar's own doc comment.
//
// No value is stored here, only the reference: unlike
// PUT /api/v1/apps/{name}/secrets/{key}, there is nothing to encrypt.
func (rt *Router) handleSetAppVaultEnv(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	key := r.PathValue("key")

	var req setAppVaultEnvRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Ref != "" {
		parsed, err := secretsource.ParseRef(req.Ref)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid secret reference: "+err.Error())
			return
		}
		req = setAppVaultEnvRequest{Conn: parsed.Conn, Path: parsed.Path, Key: parsed.Key, Version: parsed.Version}
	}
	var connRef secretsource.Ref
	if req.Conn != "" {
		parsed, err := envRefOf(appVaultEnvRef{Conn: req.Conn, Path: req.Path, Key: req.Key, Version: req.Version})
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid secret reference: "+err.Error())
			return
		}
		connRef = parsed
	}
	if req.Path == "" || req.Key == "" {
		writeError(w, http.StatusBadRequest, "path and key are both required")
		return
	}

	defer lockAppName(name)()
	existing, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: set app vault env: load app failed", err, slog.String("name", name))
		return
	}
	if rt.refuseModelOwned(w, r, name, key) || rt.refuseBindMountRun(w, r, existing.BindMounts, envrules.RunsCode(key)) {
		return
	}
	if req.Conn != "" && !rt.allowSecretRefs(w, r, existing.EnvironmentID, connRef) {
		return
	}
	if req.Conn == "" && !rt.allowLegacyVaultPath(w, r, existing.VaultEnv[key], req.Path) {
		return
	}
	for _, ref := range existing.SecretEnv {
		if ref.Name == key {
			writeError(w, http.StatusBadRequest, "env var \""+key+"\" is already secret-backed, remove it from secret_env first")
			return
		}
	}

	if err := rt.apps.SetServiceVaultEnvVar(r.Context(), name, key, &store.VaultEnvRef{Path: req.Path, Key: req.Key, Conn: req.Conn, Version: req.Version}); err != nil {
		rt.internalError(w, "api: set app vault env failed", err, slog.String("name", name), slog.String("key", key))
		return
	}

	if req.Conn != "" {
		rt.auditSecretRef(r, name, key, connRef.String())
	}
	rt.nudgeReconciler()
	writeJSON(w, http.StatusOK, appVaultEnvRef{Path: req.Path, Key: req.Key, Conn: req.Conn, Version: req.Version})
}

// handleClearAppVaultEnv handles DELETE /api/v1/apps/{name}/vault-env/{key}:
// the reverse of handleSetAppVaultEnv, removing one Vault-sourced env var
// declaration. Idempotent: clearing a key that was never set is not an
// error, the same "disconnect an already-disconnected thing" shape
// handleDisconnectCloudflareTunnel already establishes.
func (rt *Router) handleClearAppVaultEnv(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	key := r.PathValue("key")

	defer lockAppName(name)()
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: clear app vault env: load app failed", err, slog.String("name", name))
		return
	}
	target := envContractTarget(svc)
	delete(target.VaultEnv, key)
	contractDone, ok := rt.envContractWriteGuardService(w, r, svc, target)
	if !ok {
		return
	}
	if err := rt.apps.SetServiceVaultEnvVar(r.Context(), name, key, nil); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: clear app vault env failed", err, slog.String("name", name), slog.String("key", key))
		return
	}

	contractDone()
	rt.nudgeReconciler()
	w.WriteHeader(http.StatusNoContent)
}

// legacyVaultPathOK reports whether the caller may point an env var at a legacy Vault path: root,
// a path inside the allowed prefixes, or the unchanged path an app already stored and vetted.
func (rt *Router) legacyVaultPathOK(r *http.Request, prev store.VaultEnvRef, path string) bool {
	if rt.callerHasAbility(r, AbilityRoot) {
		return true
	}
	if prev.Conn == "" && prev.Path == path && !prev.Unvetted {
		return true
	}
	var prefixes []string
	if rt.runtimeSettings != nil {
		prefixes = rt.runtimeSettings.List(r.Context(), runtimesettings.KeyVaultLegacyAllowedPrefixes)
	}
	return vault.LegacyPathAllowed(path, prefixes)
}

// allowLegacyVaultPath writes 403 and returns false when legacyVaultPathOK refuses.
func (rt *Router) allowLegacyVaultPath(w http.ResponseWriter, r *http.Request, prev store.VaultEnvRef, path string) bool {
	if rt.legacyVaultPathOK(r, prev, path) {
		return true
	}
	rt.auditSecretRefDenied(r, secretsource.Ref{Path: path})
	writeError(w, http.StatusForbidden, legacyVaultNeedsRoot)
	return false
}

const legacyVaultNeedsRoot = "a Vault path outside the allowed prefixes can only be set by root, see the vault.legacy_allowed_prefixes setting"
