package api

import (
	"context"
	"errors"
	"fmt"
	"github.com/glincker/levelrail/internal/envrules"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

type setSecretRequest struct {
	Value           string `json:"value"`
	OverwriteLocked bool   `json:"overwrite_locked"`
	// BuildTime, when set, enables or disables the secret for build.secrets
	// after the value is saved. Nil leaves the stored flag unchanged.
	BuildTime *bool `json:"build_time,omitempty"`
	// DeclareEnv false stores the value without injecting it, for a key only a credential broker reads.
	DeclareEnv *bool `json:"declare_env,omitempty"`
	// OnlyIfAbsent refuses with 409 secret_exists when the app already has its own value for the key. Shared variables are not checked.
	OnlyIfAbsent bool `json:"only_if_absent,omitempty"`
}

// codeSecretExists marks the 409 of a create-only write whose key already has a value.
const codeSecretExists = "secret_exists"

// appHasEnvValue reports whether key already has a value on app: stored secret (declared or not),
// plain, vault or database. A declared key with no stored value counts as absent.
func (rt *Router) appHasEnvValue(ctx context.Context, app *store.DesiredService, key string) (bool, error) {
	_, plain := app.Env[key]
	_, vault := app.VaultEnv[key]
	_, database := app.DatabaseEnv[key]
	if plain || vault || database || (app.DatabaseAttachment != nil && app.DatabaseAttachment.EnvVar == key) {
		return true, nil
	}
	if err := secrets.AppNamespace(app.Name); err != nil {
		return false, err
	}
	keys, err := rt.secrets.ListKeys(ctx, app.Name)
	if err != nil {
		return false, fmt.Errorf("list secret keys: %w", err)
	}
	return slices.ContainsFunc(keys, func(k store.SecretKeyInfo) bool { return k.Key == key }), nil
}

// handleSetSecret handles PUT /api/v1/apps/{name}/secrets/{key}. It sets
// (or rotates) the encrypted value for one env var of one app. There is
// no response body beyond the status: the value just submitted is
// already known to the caller, and echoing it back or returning any
// derived form of it would be an unnecessary way for a secret to leak
// into logs, browser history, or a proxy's access log further down the
// chain.
//
// If the key already has a value and is locked, this returns 409 unless
// the request body sets overwrite_locked: a reversible guard against an
// accidental paste/save clobbering a production credential, not a
// permanent write-once property.
//
// This is deliberately not part of appResource / handleUpdateApp: a
// secret's value and an app's desired state have different write paths
// on purpose (one is envelope-encrypted before it ever reaches the
// store, the other is written as-is), and collapsing them into one PUT
// body would make it easy to accidentally round-trip a secret's
// plaintext through GET /api/v1/apps/{name}, exactly what
// store.DesiredService.SecretEnv (names only, no values) exists to
// prevent.
func (rt *Router) handleSetSecret(w http.ResponseWriter, r *http.Request) {
	if rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return
	}

	name := r.PathValue("name")
	key := r.PathValue("key")

	if refuseReservedApp(w, name) {
		return
	}
	defer lockAppName(name)()
	app, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: set secret: load app failed", err, slog.String("name", name))
		return
	}

	var req setSecretRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.Value == "" {
		writeError(w, http.StatusBadRequest, "value is required")
		return
	}
	if refuseAppRefSecret(w, req.Value) {
		return
	}
	if rt.refuseBindMountRun(w, r, app.BindMounts, envrules.RunsCode(key)) {
		return
	}
	warnings, ok := rt.checkEnvWrite(r.Context(), w, map[string]string{key: req.Value}, rt.appExistingEnv(r.Context(), app), envrules.Options{Secret: true, Multiline: true})
	if !ok {
		return
	}
	if !rt.enforceSecretPolicy(r.Context(), w, app.EnvironmentID, []string{key}) {
		return
	}
	if !rt.allowProviderRefs(w, r, req.Value) || rt.refuseModelOwned(w, r, name, key) {
		return
	}

	// Undeclared, only a broker reads it; a plain copy would still reach the app, so that is refused.
	declare := req.DeclareEnv == nil || *req.DeclareEnv
	if _, plain := app.Env[key]; plain && !declare {
		writeError(w, http.StatusConflict, "this key exists as a plain variable, unset it before storing it undeclared")
		return
	}
	if req.OnlyIfAbsent {
		exists, err := rt.appHasEnvValue(r.Context(), app, key)
		if err != nil {
			rt.internalError(w, "api: set secret: check existing value failed", err, slog.String("name", name), slog.String("key", key))
			return
		}
		if exists {
			writeCodedError(w, http.StatusConflict, codeSecretExists, "this key already has a value, it was not replaced")
			return
		}
	}
	err = rt.secrets.SetValueGuarded(r.Context(), name, key, req.Value, req.OverwriteLocked)
	if errors.Is(err, secrets.ErrSecretLocked) {
		writeError(w, http.StatusConflict, "this key is locked, set overwrite_locked to confirm replacing it")
		return
	}
	if err != nil {
		rt.internalError(w, "api: set secret failed", err, slog.String("name", name), slog.String("key", key))
		return
	}

	var written []byte
	if req.OnlyIfAbsent {
		written = rt.writtenSecret(r.Context(), name, key, req.Value)
	}
	if req.BuildTime != nil {
		if !rt.applySecretBuildTime(w, r, name, key, *req.BuildTime) {
			if req.OnlyIfAbsent {
				rt.undoCreatedSecret(r.Context(), name, key, written)
			}
			return
		}
	}
	if declare {
		_, err = rt.declareSecretEnv(r.Context(), name, key, true)
	}
	if err != nil {
		rt.logger.Error("api: set secret: declare failed", slog.String("error", err.Error()), slog.String("name", name), slog.String("key", key))
		msg := "the secret value was saved but declaring the key failed, retry the request"
		if req.OnlyIfAbsent {
			msg = "the secret value was saved but declaring the key failed, retry without only_if_absent"
			if rt.undoCreatedSecret(r.Context(), name, key, written) {
				msg = "declaring the key failed, nothing was saved, retry the request"
			}
		}
		writeError(w, http.StatusInternalServerError, msg)
		return
	}
	if declare {
		if err := rt.forgetComposeVariables(r.Context(), *app, key); err != nil {
			rt.internalError(w, "api: set secret: the secret was saved but older plain copies were not removed", err, slog.String("name", name), slog.String("key", key))
			return
		}
	}
	_, hadPlain := app.Env[key]
	if hadPlain {
		// Store and declare come first so a failure here never loses the old plain value.
		remover, ok := rt.apps.(plainEnvKeyRemover)
		if !ok {
			writeError(w, http.StatusNotImplemented, "this key exists as a plain variable and this control plane cannot convert it; run env unset <app> <KEY> first")
			return
		}
		if _, err := remover.RemoveServicePlainEnvKey(r.Context(), name, key); err != nil {
			rt.internalError(w, "api: set secret: the secret was saved but the plain copy was not removed", err, slog.String("name", name), slog.String("key", key))
			return
		}
	}
	title := "Secret set: " + key
	if hadPlain {
		title = "Plain variable replaced by secret: " + key
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventSecretChange, Keys: []string{key}, Title: title})
	rt.nudgeReconciler()
	if hints := envrules.HintWarnings(warnings); hadPlain || len(hints) > 0 {
		writeJSON(w, http.StatusOK, setSecretResponse{ReplacedPlainEnv: hadPlain, Warnings: hints})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setSecretResponse is sent only when the key also existed as a plain variable or the value drew a warning.
type setSecretResponse struct {
	ReplacedPlainEnv bool `json:"replaced_plain_env"`
	// Warnings never contain the value.
	Warnings []envrules.Issue `json:"warnings,omitempty"`
}

// secretEnvDeclarer and secretValueDeleter are the narrow store writes behind
// declaring a key as secret-backed and deleting its value. *store.DB
// provides both.
type secretEnvDeclarer interface {
	SetServiceSecretEnvDeclared(ctx context.Context, name, key string, declared bool) (bool, error)
}

type secretValueDeleter interface {
	DeleteSecretValue(ctx context.Context, serviceName, envKey string) (bool, error)
}

// secretValueUndoer reads a stored ciphertext and deletes the value only while it is still that one.
type secretValueUndoer interface {
	GetSecretValue(ctx context.Context, serviceName, envKey string) ([]byte, error)
	DeleteSecretValueIfCiphertext(ctx context.Context, serviceName, envKey string, ciphertext []byte) (bool, error)
}

// writtenSecret returns the ciphertext this request just stored, or nil when another writer
// may already have replaced it.
func (rt *Router) writtenSecret(ctx context.Context, name, key, value string) []byte {
	u, ok := rt.apps.(secretValueUndoer)
	if !ok || secrets.AppNamespace(name) != nil {
		return nil
	}
	ctx = context.WithoutCancel(ctx)
	ciphertext, err := u.GetSecretValue(ctx, name, key)
	if err != nil {
		return nil
	}
	if stored, err := rt.secrets.Resolve(ctx, name, key); err != nil || stored != value {
		return nil
	}
	return ciphertext
}

// undoCreatedSecret removes the value a failed create-only write just stored, so a retry is not
// refused as already set. Not every writer takes the app lock, so any other value is kept.
func (rt *Router) undoCreatedSecret(ctx context.Context, name, key string, written []byte) bool {
	u, ok := rt.apps.(secretValueUndoer)
	if !ok || len(written) == 0 {
		return false
	}
	// The caller may have gone away, which can be why the write failed.
	deleted, err := u.DeleteSecretValueIfCiphertext(context.WithoutCancel(ctx), name, key, written)
	if err != nil {
		rt.logger.Error("api: set secret: undo failed", slog.String("error", err.Error()), slog.String("name", name), slog.String("key", key))
		return false
	}
	return deleted
}

// declareSecretEnv makes key a secret-backed env name on the app, so its
// stored value is injected at container creation. Without it a stored value
// is never read.
func (rt *Router) declareSecretEnv(ctx context.Context, name, key string, declared bool) (bool, error) {
	d, ok := rt.apps.(secretEnvDeclarer)
	if !ok {
		return false, nil
	}
	changed, err := d.SetServiceSecretEnvDeclared(ctx, name, key, declared)
	if err != nil {
		return false, fmt.Errorf("declare secret env %q: %w", key, err)
	}
	return changed, nil
}

// handleDeleteSecret handles DELETE /api/v1/apps/{name}/secrets/{key}: removes
// the stored value and undeclares the key. A locked secret needs force=true.
func (rt *Router) handleDeleteSecret(w http.ResponseWriter, r *http.Request) {
	if rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return
	}
	deleter, ok := rt.apps.(secretValueDeleter)
	if !ok {
		writeError(w, http.StatusNotImplemented, "deleting secrets is not supported by this store")
		return
	}
	name, key := r.PathValue("name"), r.PathValue("key")
	if !checkEnvKeys(w, []string{key}) {
		return
	}
	if refuseReservedApp(w, name) {
		return
	}
	defer lockAppName(name)()
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete secret: load app failed", err, slog.String("name", name))
		return
	}
	if rt.refuseModelOwned(w, r, name, key) {
		return
	}
	keys, err := rt.secrets.ListKeys(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: delete secret: list keys failed", err, slog.String("name", name))
		return
	}
	for _, k := range keys {
		if k.Key == key && k.Locked && r.URL.Query().Get("force") != "true" {
			writeError(w, http.StatusConflict, "this key is locked, pass force=true to delete it")
			return
		}
	}
	target := envContractTarget(svc)
	target.SecretEnv = dropSecretEnvRef(target.SecretEnv, key)
	contractDone, ok := rt.envContractWriteGuardService(w, r, svc, target)
	if !ok {
		return
	}
	// Undeclare first: if the value delete then fails, the key is already no
	// longer injected and a retry finishes the job.
	undeclared, err := rt.declareSecretEnv(r.Context(), name, key, false)
	if err != nil {
		rt.internalError(w, "api: delete secret: undeclare failed", err, slog.String("name", name), slog.String("key", key))
		return
	}
	existed, err := deleter.DeleteSecretValue(r.Context(), name, key)
	if err != nil {
		rt.internalError(w, "api: delete secret failed", err, slog.String("name", name), slog.String("key", key))
		return
	}
	if !existed && !undeclared && !slices.Contains(store.SecretEnvNames(svc.SecretEnv), key) {
		writeError(w, http.StatusNotFound, "no secret with this key")
		return
	}
	contractDone()
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventSecretChange, Keys: []string{key}, Title: "Secret deleted: " + key})
	rt.nudgeReconciler()
	w.WriteHeader(http.StatusNoContent)
}

type secretKeyResource struct {
	Key    string `json:"key"`
	Locked bool   `json:"locked"`
	// BuildTime reports whether build.secrets may mount this secret.
	BuildTime bool `json:"build_time"`
	// UpdatedAt is when this key's value was last set or rotated
	// (RFC3339), and Stale reports whether that's older than the
	// effective secret rotation warning threshold
	// (Router.effectiveSecretRotationWarnAge, secret_rotation.go),
	// letting a UI show a secret's age and flag it as due for rotation.
	UpdatedAt string `json:"updated_at"`
	Stale     bool   `json:"stale"`
	// ExpiresAt is the optional expiry date (RFC3339), omitted when none.
	ExpiresAt string `json:"expires_at,omitempty"`
}

// handleListSecrets handles GET /api/v1/apps/{name}/secrets: every known
// secret key for the app, with its locked state, never a value. This is
// the "names only" companion GET the PUT-only secrets route has always
// been missing (store.DesiredService.SecretEnv holds names from the app
// spec's { secret: true } declarations, but this is names of keys that
// actually have a stored value, a different and more useful set for a
// developer-view UI to render).
func (rt *Router) handleListSecrets(w http.ResponseWriter, r *http.Request) {
	if rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return
	}

	name := r.PathValue("name")
	if refuseReservedApp(w, name) {
		return
	}
	_, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: list secrets: load app failed", err, slog.String("name", name))
		return
	}

	keys, err := rt.secrets.ListKeys(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: list secrets failed", err, slog.String("name", name))
		return
	}

	out := make([]secretKeyResource, len(keys))
	for i, k := range keys {
		out[i] = secretKeyResource{
			Key:       k.Key,
			Locked:    k.Locked,
			BuildTime: k.BuildTime,
			UpdatedAt: k.UpdatedAt.UTC().Format(time.RFC3339),
			Stale:     rt.secretIsStale(k.UpdatedAt),
		}
		if k.ExpiresAt != nil {
			out[i].ExpiresAt = k.ExpiresAt.UTC().Format(time.RFC3339)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type setSecretLockRequest struct {
	Locked bool `json:"locked"`
}

// handleSetSecretLock handles POST /api/v1/apps/{name}/secrets/{key}/lock.
// Reversible either direction: this is a safety guard against accidental
// overwrite, not a permanent write-once marker.
func (rt *Router) handleSetSecretLock(w http.ResponseWriter, r *http.Request) {
	if rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return
	}

	name := r.PathValue("name")
	key := r.PathValue("key")

	if refuseReservedApp(w, name) {
		return
	}
	_, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: set secret lock: load app failed", err, slog.String("name", name))
		return
	}

	var req setSecretLockRequest
	if !decodeReq(w, r, &req) {
		return
	}

	err = rt.secrets.SetLocked(r.Context(), name, key, req.Locked)
	if errors.Is(err, store.ErrSecretValueNotFound) {
		writeError(w, http.StatusNotFound, "no secret value set for this key yet")
		return
	}
	if err != nil {
		rt.internalError(w, "api: set secret lock failed", err, slog.String("name", name), slog.String("key", key))
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

type setSecretBuildTimeRequest struct {
	BuildTime bool `json:"build_time"`
}

// handleSetSecretBuildTime handles POST /api/v1/apps/{name}/secrets/{key}/build-time.
// It opts one secret in or out of build.secrets; the default is out.
func (rt *Router) handleSetSecretBuildTime(w http.ResponseWriter, r *http.Request) {
	if rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return
	}
	name := r.PathValue("name")
	key := r.PathValue("key")

	if refuseReservedApp(w, name) {
		return
	}
	_, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: set secret build_time: load app failed", err, slog.String("name", name))
		return
	}
	var req setSecretBuildTimeRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if !rt.applySecretBuildTime(w, r, name, key, req.BuildTime) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// applySecretBuildTime stores the flag and records an app event, so the
// change shows beside the request's audit_log row. It writes the error
// response and returns false on failure.
func (rt *Router) applySecretBuildTime(w http.ResponseWriter, r *http.Request, name, key string, enabled bool) bool {
	err := rt.secrets.SetBuildEnabled(r.Context(), name, key, enabled)
	if errors.Is(err, store.ErrSecretValueNotFound) {
		writeError(w, http.StatusNotFound, "no secret value set for this key yet")
		return false
	}
	if err != nil {
		rt.internalError(w, "api: set secret build_time failed", err, slog.String("name", name), slog.String("key", key))
		return false
	}
	title := "Secret disabled for build use: " + key
	if enabled {
		title = "Secret enabled for build use: " + key
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventSecretChange, Keys: []string{key}, Title: title})
	return true
}
