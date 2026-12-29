package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/models"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const (
	defaultModelEnvPrefix = "MODEL"
	maxModelKeyNameLen    = 48
)

var modelEnvPrefixRe = lazyre.New(`^[A-Z][A-Z0-9_]{0,39}$`)

type appModelStore interface {
	ListAppModelAttachments(ctx context.Context, app string) ([]store.AppModelAttachment, error)
	AddAppModelAttachment(ctx context.Context, a store.AppModelAttachment) error
	DeleteAppModelAttachment(ctx context.Context, app, model string) error
}

type attachModelRequest struct {
	Model     string `json:"model"`
	EnvPrefix string `json:"env_prefix,omitempty"`
}

// appModelResource never carries the key: it exists only in the app's secrets.
type appModelResource struct {
	Model     string    `json:"model"`
	ModelRef  string    `json:"model_ref"`
	BaseURL   string    `json:"base_url"`
	KeyID     string    `json:"key_id"`
	EnvPrefix string    `json:"env_prefix"`
	EnvVars   []string  `json:"env_vars"`
	CreatedAt time.Time `json:"created_at"`
}

func appModelJSON(a store.AppModelAttachment, v models.View) appModelResource {
	// ref: 98e28fd5116f
	return appModelResource{
		Model: a.ModelName, ModelRef: v.Model.ModelRef, BaseURL: v.BaseURL, KeyID: a.KeyID,
		EnvPrefix: a.EnvPrefix, EnvVars: a.EnvVars(), CreatedAt: a.CreatedAt,
	}
}

// appModelsReady writes 501 when this server cannot attach models, then 404 for an unknown app.
func (rt *Router) appModelsReady(w http.ResponseWriter, r *http.Request, name string) (appModelStore, *store.DesiredService, bool) {
	if !rt.modelsConfigured(w) {
		return nil, nil, false
	}
	db, ok := rt.apps.(appModelStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "model attachments are not available on this server")
		return nil, nil, false
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return nil, nil, false
	}
	if err != nil {
		rt.internalError(w, "api: app models: load app", err)
		return nil, nil, false
	}
	return db, svc, true
}

// handleListAppModels lists the models attached to an app.
func (rt *Router) handleListAppModels(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	db, _, ok := rt.appModelsReady(w, r, name)
	if !ok {
		return
	}
	list, err := db.ListAppModelAttachments(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: list app models", err)
		return
	}
	out := make([]appModelResource, 0, len(list))
	allowed := make([]store.AppModelAttachment, 0, len(list))
	for _, a := range list {
		denied, err := rt.firstDeniedRef(r, AbilityRead, []resourceRef{modelRef(a.ModelName)})
		if err != nil {
			rt.internalError(w, "api: list app models: authz", err)
			return
		}
		if denied == nil {
			allowed = append(allowed, a)
		}
	}
	views, err := rt.modelViewsFor(r.Context(), allowed)
	if err != nil {
		rt.writeModelError(w, "list app models", err)
		return
	}
	for _, a := range allowed {
		out = append(out, appModelJSON(a, views[a.ModelName]))
	}
	writeJSON(w, http.StatusOK, out)
}

// modelViewsFor reads the attached models: one List call (a fixed few queries) for several rows,
// a plain Get for one, so the cost no longer grows per attachment.
func (rt *Router) modelViewsFor(ctx context.Context, atts []store.AppModelAttachment) (map[string]models.View, error) {
	out := make(map[string]models.View, len(atts))
	if len(atts) == 1 {
		v, err := rt.models.Get(ctx, atts[0].ModelName)
		if err != nil {
			return nil, err
		}
		out[atts[0].ModelName] = v
		return out, nil
	}
	if len(atts) == 0 {
		return out, nil
	}
	all, err := rt.models.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, v := range all {
		out[v.Model.Name] = v
	}
	for _, a := range atts {
		if _, ok := out[a.ModelName]; !ok {
			return nil, store.ErrModelNotFound
		}
	}
	return out, nil
}

// handleAttachAppModel attaches a model to an app with its own key.
func (rt *Router) handleAttachAppModel(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if refuseReservedApp(w, name) {
		return
	}
	var req attachModelRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Model == "" {
		writeError(w, http.StatusBadRequest, "model is required")
		return
	}
	if req.EnvPrefix == "" {
		req.EnvPrefix = defaultModelEnvPrefix
	}
	if !modelEnvPrefixRe.MatchString(req.EnvPrefix) {
		writeError(w, http.StatusBadRequest, "env_prefix must be 1 to 40 uppercase letters, digits or underscores, starting with a letter")
		return
	}
	if !rt.authorizeRefs(w, r, AbilityWriteSensitive, notFoundAs(http.StatusNotFound, "model not found"), modelRef(req.Model)) {
		return
	}
	if rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this server (APP_MASTER_KEY unset)")
		return
	}
	unlock := lockAppName(name)
	defer unlock()
	db, svc, ok := rt.appModelsReady(w, r, name)
	if !ok {
		return
	}
	view, err := rt.models.Get(r.Context(), req.Model)
	if err != nil {
		rt.writeModelError(w, "attach model", err)
		return
	}
	if view.Model.Deleting {
		writeError(w, http.StatusConflict, "the model is being deleted")
		return
	}
	if view.BaseURL == "" {
		writeError(w, http.StatusConflict, "the model has no reachable address yet; set a public hostname or domain for it first")
		return
	}
	a := store.AppModelAttachment{AppName: name, ModelName: req.Model, EnvPrefix: req.EnvPrefix, CreatedAt: time.Now().UTC()}
	conflict, err := rt.appModelConflict(r.Context(), db, svc, a)
	if err != nil {
		rt.internalError(w, "api: attach model: check env names", err)
		return
	}
	if conflict != "" {
		writeError(w, http.StatusConflict, conflict)
		return
	}
	key, err := rt.models.CreateKey(r.Context(), req.Model, models.CreateKeyInput{Name: appModelKeyName(name), CreatedBy: rt.eventActor(r)})
	if err != nil {
		rt.writeModelKeyError(w, "attach model", err)
		return
	}
	a.KeyID = key.ID
	if err := rt.saveAppModelAttachment(r, db, a, key.Plaintext); err != nil {
		if errors.Is(err, store.ErrModelNotFound) {
			writeError(w, http.StatusNotFound, "model not found")
			return
		}
		rt.internalError(w, "api: attach model", err)
		return
	}
	rt.nudgeReconciler()
	writeJSON(w, http.StatusCreated, appModelJSON(a, view))
}

// saveAppModelAttachment stores the minted key and the attachment, revoking the key when either fails.
func (rt *Router) saveAppModelAttachment(r *http.Request, db appModelStore, a store.AppModelAttachment, plaintext string) error {
	// Cleanup must survive a client disconnect, or a live key is left behind.
	cleanup := context.WithoutCancel(r.Context())
	if err := secrets.AppNamespace(a.AppName); err != nil {
		_ = rt.revokeAttachedKey(cleanup, a)
		return err
	}
	if err := rt.secrets.SetValueGuarded(r.Context(), a.AppName, a.SecretKey(), plaintext, false); err != nil {
		_ = rt.revokeAttachedKey(cleanup, a)
		return fmt.Errorf("store key: %w", err)
	}
	if err := db.AddAppModelAttachment(r.Context(), a); err != nil {
		_ = rt.revokeAttachedKey(cleanup, a)
		rt.deleteAttachedSecret(cleanup, a)
		return fmt.Errorf("save: %w", err)
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: a.AppName, Kind: store.AppEventSecretChange, Keys: a.EnvVars(), Title: "model " + a.ModelName + " attached"})
	return nil
}

// handleDetachAppModel detaches a model from an app and revokes its key.
func (rt *Router) handleDetachAppModel(w http.ResponseWriter, r *http.Request) {
	name, model := r.PathValue("name"), r.PathValue("model")
	if !rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusNotFound, "model not found"), modelRef(model)) {
		return
	}
	unlock := lockAppName(name)
	defer unlock()
	db, _, ok := rt.appModelsReady(w, r, name)
	if !ok {
		return
	}
	list, err := db.ListAppModelAttachments(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: detach model", err)
		return
	}
	for _, a := range list {
		if a.ModelName != model {
			continue
		}
		// Revoke first: a failure keeps the attachment so the detach can be repeated.
		if err := rt.revokeAttachedKey(r.Context(), a); err != nil {
			rt.internalError(w, "api: detach model: revoke key", err)
			return
		}
		rt.deleteAttachedSecret(context.WithoutCancel(r.Context()), a)
		if err := db.DeleteAppModelAttachment(r.Context(), name, model); err != nil {
			rt.internalError(w, "api: detach model", err)
			return
		}
		rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventSecretChange, Keys: a.EnvVars(), Title: "model " + model + " detached"})
		rt.nudgeReconciler()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeError(w, http.StatusNotFound, "model is not attached to this app")
}

func appModelKeyName(app string) string {
	name := "app-" + app
	if len(name) > maxModelKeyNameLen {
		name = name[:maxModelKeyNameLen]
	}
	return name
}

// appModelConflict returns why a's env names cannot be used, or "".
func (rt *Router) appModelConflict(ctx context.Context, db appModelStore, svc *store.DesiredService, a store.AppModelAttachment) (string, error) {
	used := existingServiceEnvKeys(svc)
	list, err := db.ListAppModelAttachments(ctx, a.AppName)
	if err != nil {
		return "", err
	}
	for _, o := range list {
		if o.ModelName == a.ModelName {
			return "the model is already attached to this app", nil
		}
		for _, k := range o.EnvVars() {
			used[k] = true
		}
	}
	if err := secrets.AppNamespace(a.AppName); err != nil {
		return "", err
	}
	secretKeys, err := rt.secrets.ListKeys(ctx, a.AppName)
	if err != nil {
		return "", err
	}
	for _, k := range secretKeys {
		used[k.Key] = true
	}
	for _, k := range a.EnvVars() {
		if used[k] {
			return "env var " + k + " is already set on this app; choose another env_prefix", nil
		}
	}
	return "", nil
}

// modelOwnedEnv returns the env names the app's attached models inject.
func (rt *Router) modelOwnedEnv(ctx context.Context, app string) (map[string]bool, error) {
	owned := map[string]bool{}
	db, ok := rt.apps.(appModelStore)
	if !ok {
		return owned, nil
	}
	list, err := db.ListAppModelAttachments(ctx, app)
	if err != nil {
		return nil, fmt.Errorf("list model attachments: %w", err)
	}
	for _, a := range list {
		for _, k := range a.EnvVars() {
			owned[k] = true
		}
	}
	return owned, nil
}

func modelOwnedMessage(key string) string {
	return "env var " + key + " belongs to an attached model; detach the model first or use another name"
}

// refuseModelOwned answers 409 when a key belongs to an attached model, and fails closed on a read error.
func (rt *Router) refuseModelOwned(w http.ResponseWriter, r *http.Request, app string, keys ...string) bool {
	owned, err := rt.modelOwnedEnv(r.Context(), app)
	if err != nil {
		rt.internalError(w, "api: check model env names", err, slog.String("name", app))
		return true
	}
	slices.Sort(keys)
	for _, k := range keys {
		if owned[k] {
			writeError(w, http.StatusConflict, modelOwnedMessage(k))
			return true
		}
	}
	return false
}

// revokeAttachedKey revokes the attachment's key and every key rotated from it.
func (rt *Router) revokeAttachedKey(ctx context.Context, a store.AppModelAttachment) error {
	if rt.models == nil {
		return nil
	}
	keys, err := rt.models.ListKeys(ctx, a.ModelName)
	if errors.Is(err, store.ErrModelNotFound) {
		return nil
	}
	if err != nil {
		rt.logger.Warn("api: app model: list keys failed", slog.String("model", a.ModelName), slog.Any("error", err))
		return err
	}
	next := make(map[string]string, len(keys))
	for _, k := range keys {
		next[k.ID] = k.ReplacedBy
	}
	seen := map[string]bool{}
	for id := a.KeyID; id != "" && !seen[id]; id = next[id] {
		seen[id] = true
		if err := rt.models.RevokeKey(ctx, a.ModelName, id); err != nil && !errors.Is(err, models.ErrKeyNotFound) {
			rt.logger.Warn("api: app model: revoke key failed", slog.String("model", a.ModelName), slog.String("key_id", id), slog.Any("error", err))
			return err
		}
	}
	return nil
}

func (rt *Router) deleteAttachedSecret(ctx context.Context, a store.AppModelAttachment) {
	deleter, ok := rt.apps.(secretValueDeleter)
	if !ok {
		return
	}
	if _, err := deleter.DeleteSecretValue(ctx, a.AppName, a.SecretKey()); err != nil {
		rt.logger.Warn("api: app model: delete secret failed", slog.String("app", a.AppName), slog.Any("error", err))
	}
}

// attachedModels lists an app's attachments ahead of a delete, which cascades the rows away.
func (rt *Router) attachedModels(ctx context.Context, name string) ([]store.AppModelAttachment, error) {
	db, ok := rt.apps.(appModelStore)
	if !ok {
		return nil, nil
	}
	list, err := db.ListAppModelAttachments(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("list attached models: %w", err)
	}
	return list, nil
}
