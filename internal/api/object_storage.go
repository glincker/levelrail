package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/reconcile/objectstorage"
	"github.com/glincker/levelrail/internal/store"
)

const (
	builtinTargetName         = "builtin"
	builtinBackendPrefix      = "lr-"
	objectStorageUnavailable  = "built-in object storage is not available on this control plane (no master key set)"
	objectStorageOffMessage   = "turn built-in object storage on first"
	bucketNotEmptyMessage     = "bucket is not empty; pass purge=true to delete its objects too"
	bucketEmptyUnknownMessage = "cannot check that the bucket is empty; retry, or pass purge=true"
	remoteNodeBucketMessage   = "this app runs on another server and cannot reach built-in object storage; use a connected destination"
)

// ObjectStorageStore persists built-in object storage state. *store.DB satisfies it.
type ObjectStorageStore interface {
	GetObjectStorageSettings(ctx context.Context) (store.ObjectStorageSettings, error)
	SaveObjectStorageSettings(ctx context.Context, s store.ObjectStorageSettings) error
	CreateBuiltinBucket(ctx context.Context, b store.StorageBucket) (store.StorageBucket, error)
	SetStorageBucketState(ctx context.Context, id, state, reason string) error
	MarkStorageBucketDeleting(ctx context.Context, id string, purge bool) error
}

// ObjectKeyWriter stores a built-in bucket's secret key.
type ObjectKeyWriter interface {
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
}

type objectStorageSettingsResource struct {
	Enabled bool   `json:"enabled"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

type updateObjectStorageRequest struct {
	Enabled bool `json:"enabled"`
}

func (rt *Router) objectStorageOrNotImplemented(w http.ResponseWriter) (*StorageDeps, bool) {
	// ref: d037d8df4140
	d, ok := rt.bucketsOrNotImplemented(w)
	if !ok {
		return nil, false
	}
	if d.Objects == nil || d.ObjectKeys == nil {
		writeError(w, http.StatusNotImplemented, objectStorageUnavailable)
		return nil, false
	}
	return d, true
}

func (rt *Router) objectStorageResource(ctx context.Context, enabled bool) objectStorageSettingsResource {
	res := objectStorageSettingsResource{Enabled: enabled, Status: "stopped"}
	conditions, err := rt.deploys.GetConditions(ctx, objectstorage.ControllerName)
	if err != nil {
		rt.logger.Warn("api: get object storage conditions failed", slog.String("error", err.Error()))
		return res
	}
	res.Status, res.Message = registryStatus(conditions)
	return res
}

// handleGetObjectStorageSettings reports whether built-in object storage is on and running.
func (rt *Router) handleGetObjectStorageSettings(w http.ResponseWriter, r *http.Request) {
	d, ok := rt.objectStorageOrNotImplemented(w)
	if !ok {
		return
	}
	s, err := d.Objects.GetObjectStorageSettings(r.Context())
	if err != nil {
		rt.internalError(w, "api: get object storage settings failed", err)
		return
	}
	writeJSON(w, http.StatusOK, rt.objectStorageResource(r.Context(), s.Enabled))
}

// handleUpdateObjectStorageSettings turns built-in object storage on or off; off keeps the data.
func (rt *Router) handleUpdateObjectStorageSettings(w http.ResponseWriter, r *http.Request) {
	d, ok := rt.objectStorageOrNotImplemented(w)
	if !ok {
		return
	}
	member, err := rt.callerIsInstanceMember(r)
	if err != nil {
		rt.internalError(w, "api: object storage scope check failed", err)
		return
	}
	if !member {
		writeError(w, http.StatusForbidden, "only instance members can change object storage")
		return
	}
	var req updateObjectStorageRequest
	if !decodeReq(w, r, &req) {
		return
	}
	s, err := d.Objects.GetObjectStorageSettings(r.Context())
	if err != nil {
		rt.internalError(w, "api: get object storage settings failed", err)
		return
	}
	s.Enabled = req.Enabled
	if err := d.Objects.SaveObjectStorageSettings(r.Context(), s); err != nil {
		rt.internalError(w, "api: save object storage settings failed", err)
		return
	}
	rt.auditStorage(r, "object_storage.settings_changed", http.StatusOK, map[string]string{"enabled": strconv.FormatBool(s.Enabled)})
	writeJSON(w, http.StatusOK, rt.objectStorageResource(r.Context(), s.Enabled))
}

// createBuiltinBucket creates the row; the controller creates the account and bucket on the gateway.
func (rt *Router) createBuiltinBucket(w http.ResponseWriter, r *http.Request, b store.StorageBucket) (store.StorageBucket, bool) {
	d, ok := rt.objectStorageOrNotImplemented(w)
	if !ok {
		return store.StorageBucket{}, false
	}
	s, err := d.Objects.GetObjectStorageSettings(r.Context())
	if err != nil {
		rt.internalError(w, "api: get object storage settings failed", err)
		return store.StorageBucket{}, false
	}
	if !s.Enabled {
		writeError(w, http.StatusBadRequest, objectStorageOffMessage)
		return store.StorageBucket{}, false
	}
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		rt.internalError(w, "api: create bucket: mint backend name failed", err)
		return store.StorageBucket{}, false
	}
	b.BackendBucket = builtinBackendPrefix + hex.EncodeToString(buf)
	created, err := d.Objects.CreateBuiltinBucket(r.Context(), b)
	if errors.Is(err, store.ErrStorageBucketExists) {
		writeError(w, http.StatusConflict, "a bucket with that name already exists")
		return store.StorageBucket{}, false
	}
	if err != nil {
		rt.internalError(w, "api: create built-in bucket failed", err)
		return store.StorageBucket{}, false
	}
	return created, true
}

// deleteBuiltinBucket marks the bucket for the controller, refusing to drop objects without purge.
func (rt *Router) deleteBuiltinBucket(w http.ResponseWriter, r *http.Request, d *StorageDeps, b store.StorageBucket) {
	if d.Objects == nil {
		writeError(w, http.StatusNotImplemented, objectStorageUnavailable)
		return
	}
	purge := r.URL.Query().Get("purge") == "true"
	if !purge && b.State != store.BucketStateDeleting {
		if err := rt.builtinBucketEmpty(r.Context(), d, b); errors.Is(err, errBucketNotEmpty) {
			writeError(w, http.StatusConflict, bucketNotEmptyMessage)
			return
		} else if err != nil {
			rt.logger.Warn("api: check bucket is empty failed", slog.String("bucket_id", b.ID), slog.String("error", err.Error()))
			writeError(w, http.StatusConflict, bucketEmptyUnknownMessage)
			return
		}
	}
	if err := d.Objects.MarkStorageBucketDeleting(r.Context(), b.ID, purge); err != nil {
		rt.internalError(w, "api: delete bucket failed", err, slog.String("bucket_id", b.ID))
		return
	}
	action := "storage_bucket.deleted"
	if purge {
		action = "storage_bucket.purged"
	}
	rt.auditStorage(r, action, http.StatusAccepted, map[string]string{"bucket_id": b.ID, "name": b.Name})
	// The controller removes the bucket later, so this is accepted rather than done.
	writeJSON(w, http.StatusAccepted, map[string]string{"id": b.ID, "name": b.Name, "state": store.BucketStateDeleting})
}

var errBucketNotEmpty = errors.New("api: bucket is not empty")

// builtinBucketEmpty treats a bucket that never reached the gateway as empty.
func (rt *Router) builtinBucketEmpty(ctx context.Context, d *StorageDeps, b store.StorageBucket) error {
	t, err := rt.backupTargets.GetBackupTarget(ctx, b.TargetID)
	if err != nil {
		return fmt.Errorf("get bucket destination: %w", err)
	}
	if t.Endpoint == "" {
		return nil
	}
	return bucketEmpty(ctx, d, b)
}

func bucketEmpty(ctx context.Context, d *StorageDeps, b store.StorageBucket) error {
	ctx, cancel := context.WithTimeout(ctx, bucketOpTimeout)
	defer cancel()
	client, _, err := d.Clients.Client(ctx, b.TargetID)
	if err != nil {
		return fmt.Errorf("resolve client: %w", err)
	}
	page, err := client.List(ctx, b.Prefix, "", 1)
	if err != nil {
		return fmt.Errorf("list bucket: %w", err)
	}
	if len(page.Objects) > 0 {
		return errBucketNotEmpty
	}
	return nil
}

// handleRotateBucketKey issues a new secret key for a built-in bucket and restarts the bound apps.
func (rt *Router) handleRotateBucketKey(w http.ResponseWriter, r *http.Request) {
	d, b, ok := rt.loadBucketFor(w, r, AbilityWriteSensitive)
	if !ok {
		return
	}
	if b.BackendBucket == "" {
		writeError(w, http.StatusBadRequest, "only built-in buckets have a key to rotate")
		return
	}
	if d.Objects == nil || d.ObjectKeys == nil {
		writeError(w, http.StatusNotImplemented, objectStorageUnavailable)
		return
	}
	if b.State == store.BucketStateDeleting {
		writeError(w, http.StatusConflict, "bucket is being deleted")
		return
	}
	_, secret, err := objectstore.NewKeyPair()
	if err != nil {
		rt.internalError(w, "api: rotate bucket key failed", err)
		return
	}
	if err := d.ObjectKeys.SetValue(r.Context(), store.BackupTargetSecretsKey(b.TargetID), objectstorage.SecretKeyEnvKey, secret); err != nil {
		rt.internalError(w, "api: rotate bucket key: store failed", err, slog.String("bucket_id", b.ID))
		return
	}
	if err := d.Objects.SetStorageBucketState(r.Context(), b.ID, store.BucketStatePending, "key rotated"); err != nil {
		rt.internalError(w, "api: rotate bucket key: set state failed", err, slog.String("bucket_id", b.ID))
		return
	}
	b.State, b.StateReason = store.BucketStatePending, "key rotated"
	apps, err := rt.bucketAppRefs(r.Context(), d, b.ID)
	if err != nil {
		rt.internalError(w, "api: get bucket bindings failed", err)
		return
	}
	res := bucketResource(b, apps)
	for _, a := range apps {
		if rt.restartAppForBucketChange(r.Context(), a.AppName) {
			res.AppRestarted = true
		}
	}
	rt.auditStorage(r, "storage_bucket.key_rotated", http.StatusOK, map[string]string{"bucket_id": b.ID, "name": b.Name})
	writeJSON(w, http.StatusOK, res)
}

// userBackupTarget looks up an id a caller typed: a built-in bucket's hidden row does not exist to them.
func (rt *Router) userBackupTarget(ctx context.Context, id string) (store.BackupTarget, error) {
	t, err := rt.backupTargets.GetBackupTarget(ctx, id)
	if err != nil {
		return store.BackupTarget{}, fmt.Errorf("get backup target: %w", err)
	}
	if t.Provider == store.ProviderBuiltin {
		return store.BackupTarget{}, store.ErrBackupTargetNotFound
	}
	return t, nil
}

// callerBackupTarget is userBackupTarget for a request. A caller who cannot see the ownerless targets
// may only reuse one already assigned to the resource they are authorized for.
func (rt *Router) callerBackupTarget(r *http.Request, id string, assigned ...string) (store.BackupTarget, error) {
	hidden, err := rt.backupTargetsHidden(r)
	if err != nil {
		return store.BackupTarget{}, fmt.Errorf("resolve caller: %w", err)
	}
	if hidden && !slices.Contains(assigned, id) {
		return store.BackupTarget{}, store.ErrBackupTargetNotFound
	}
	return rt.userBackupTarget(r.Context(), id)
}

// isHiddenTarget is the check for paths whose own validation handles unknown ids.
func (rt *Router) isHiddenTarget(ctx context.Context, id string) bool {
	if id == "" || rt.backupTargets == nil {
		return false
	}
	t, err := rt.backupTargets.GetBackupTarget(ctx, id)
	return err == nil && t.Provider == store.ProviderBuiltin
}

func (rt *Router) rejectHiddenTargets(w http.ResponseWriter, r *http.Request, ids ...string) bool {
	for _, id := range ids {
		if rt.isHiddenTarget(r.Context(), id) {
			writeError(w, http.StatusNotFound, "backup target not found")
			return true
		}
	}
	return false
}

// appOnRemoteNode reports an app that cannot reach the loopback-only gateway.
func (rt *Router) appOnRemoteNode(nodeID string) bool {
	return nodeID != "" && nodeID != rt.localNodeID
}

func (rt *Router) auditStorage(r *http.Request, action string, status int, detail map[string]string) {
	if rt.auditLog == nil {
		return
	}
	entryID, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: storage audit id failed", slog.String("error", err.Error()))
		return
	}
	a := rt.accessActor(r)
	raw, err := json.Marshal(detail)
	if err != nil {
		rt.logger.Warn("api: storage audit detail failed", slog.String("error", err.Error()))
		return
	}
	entry := store.AuditEntry{
		ID: entryID, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityWriteSensitive, Method: r.Method, Path: r.URL.Path, StatusCode: status,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action:     action, Detail: string(raw),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: storage audit save failed", slog.String("error", err.Error()))
	}
}
