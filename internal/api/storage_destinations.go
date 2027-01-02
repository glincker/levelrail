package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/store"
)

const storageProbeTimeout = 30 * time.Second

// StorageOptionsStore persists per-destination options.
type StorageOptionsStore interface {
	SaveStorageOptions(ctx context.Context, o store.StorageOptions) error
	GetStorageOptions(ctx context.Context, targetID string) (store.StorageOptions, bool, error)
	ListStorageOptions(ctx context.Context) (map[string]store.StorageOptions, error)
}

// LogArchiveStore persists log archive policies and run history.
type LogArchiveStore interface {
	UpsertLogArchivePolicy(ctx context.Context, p store.LogArchivePolicy) error
	GetLogArchivePolicy(ctx context.Context, appName string) (store.LogArchivePolicy, error)
	ListLogArchivePolicies(ctx context.Context) ([]store.LogArchivePolicy, error)
	DeleteLogArchivePolicy(ctx context.Context, appName string) error
	CountLogArchivePoliciesForTarget(ctx context.Context, targetID string) (int, error)
	ListLogArchiveRuns(ctx context.Context, appName string, all bool, limit int) ([]store.LogArchiveRun, error)
}

// ObjectClientResolver builds a bucket client for a stored destination.
type ObjectClientResolver interface {
	Client(ctx context.Context, targetID string) (*objectstore.Client, store.BackupTarget, error)
}

// LogArchiver starts manual log dumps.
type LogArchiver interface {
	StartDump(ctx context.Context, req objectstore.DumpRequest) (store.LogArchiveRun, error)
}

// StorageDeps groups what the storage destination and log archive routes need.
type StorageDeps struct {
	Options     StorageOptionsStore
	Archive     LogArchiveStore
	Clients     ObjectClientResolver
	Archiver    LogArchiver
	ArchiveRoot string

	// Policy enables per-class defaults, usage and quota reporting; nil answers 501 for defaults and omits usage.
	Policy StoragePolicyStore

	// BuildCache and BuildCacheSettings enable /api/v1/build-cache; nil answers 501.
	BuildCache         BuildCacheService
	BuildCacheSettings BuildCacheSettingsStore

	// Objects and ObjectKeys enable built-in object storage; nil answers 501.
	Objects    ObjectStorageStore
	ObjectKeys ObjectKeyWriter

	// Buckets enables /api/v1/storage/buckets; nil answers 501. BucketSweeper runs lifecycle rules on demand.
	Buckets       BucketRowStore
	BucketSweeper BucketSweepService

	// AssetBuckets enables /api/v1/assets; nil answers 501.
	AssetBuckets AssetBucketStore
}

// WithStorage enables the /api/v1/storage and /api/v1/log-archive routes.
// Without it they return 501.
func WithStorage(d StorageDeps) Option {
	return func(rt *Router) { rt.storage = &d }
}

// SetStorage enables the storage routes after construction, for wiring that
// needs the built Router first. Call it before the server starts serving.
func (rt *Router) SetStorage(d StorageDeps) { rt.storage = &d }

func (rt *Router) storageOrNotImplemented(w http.ResponseWriter) (*StorageDeps, bool) {
	if rt.storage == nil {
		writeError(w, http.StatusNotImplemented, "storage destinations are not configured on this control plane")
		return nil, false
	}
	return rt.storage, true
}

type storageDestinationResource struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Preset          string `json:"preset"`
	Provider        string `json:"provider"`
	Endpoint        string `json:"endpoint,omitempty"`
	Region          string `json:"region,omitempty"`
	Bucket          string `json:"bucket"`
	PathStyle       bool   `json:"path_style"`
	AccountID       string `json:"account_id,omitempty"`
	CreatedAt       string `json:"created_at"`
	ArchivePolicies int    `json:"archive_policies"`

	Kind           string   `json:"kind"`
	NodeID         string   `json:"node_id,omitempty"`
	Directory      string   `json:"directory,omitempty"`
	QuotaBytes     int64    `json:"quota_bytes"`
	UsedBytes      int64    `json:"used_bytes"`
	Objects        int64    `json:"objects"`
	OverQuota      bool     `json:"over_quota"`
	MonthlyCostUSD float64  `json:"monthly_cost_usd"`
	DefaultFor     []string `json:"default_for"`
}

type storageDestinationRequest struct {
	Name            string `json:"name"`
	Preset          string `json:"preset"`
	Endpoint        string `json:"endpoint,omitempty"`
	Region          string `json:"region,omitempty"`
	Bucket          string `json:"bucket"`
	AccountID       string `json:"account_id,omitempty"`
	PathStyle       *bool  `json:"path_style,omitempty"`
	AccessKeyID     string `json:"access_key_id,omitempty"`
	SecretAccessKey string `json:"secret_access_key,omitempty"`
	// UseConnection is the ref of a saved connection to borrow the key from (create only).
	UseConnection string `json:"use_connection,omitempty"`
	// Verify runs the put/get/delete probe before saving and rejects a failing destination.
	Verify bool `json:"verify,omitempty"`
	// CheckOnly runs that probe and returns its steps without saving (create only).
	CheckOnly bool `json:"check_only,omitempty"`

	// Kind is "s3" (default) or "agent". An agent destination needs NodeID and Directory, no credentials.
	Kind       string `json:"kind,omitempty"`
	NodeID     string `json:"node_id,omitempty"`
	Directory  string `json:"directory,omitempty"`
	QuotaBytes *int64 `json:"quota_bytes,omitempty"`
}

func (rt *Router) toStorageResource(ctx context.Context, d *StorageDeps, t store.BackupTarget, opts store.StorageOptions, hasOpts bool) storageDestinationResource {
	if !hasOpts {
		opts = store.StorageOptions{Preset: objectstore.PresetForProvider(t.Provider), PathStyle: t.Endpoint != ""}
	}
	n, err := d.Archive.CountLogArchivePoliciesForTarget(ctx, t.ID)
	if err != nil {
		rt.logger.Warn("api: count archive policies failed", slog.String("error", err.Error()), slog.String("id", t.ID))
	}
	res := storageDestinationResource{
		ID: t.ID, Name: t.Name, Preset: opts.Preset, Provider: t.Provider, Endpoint: t.Endpoint, Region: t.Region,
		Bucket: t.Bucket, PathStyle: opts.PathStyle, AccountID: opts.AccountID, CreatedAt: t.CreatedAt, ArchivePolicies: n,
		Kind: storageKindS3, QuotaBytes: opts.QuotaBytes, DefaultFor: []string{},
	}
	if node, ok := strings.CutPrefix(t.Endpoint, store.AgentEndpointScheme); ok {
		res.Kind, res.NodeID, res.Directory, res.Preset = storageKindAgent, node, t.Bucket, storageKindAgent
		res.Endpoint, res.Bucket = "", ""
	}
	res.Endpoint = strings.TrimPrefix(res.Endpoint, store.AzureEndpointScheme)
	return res
}

// handleListStorageProviders handles GET /api/v1/storage/providers.
func (rt *Router) handleListStorageProviders(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, objectstore.Presets())
}

// handleListStorageDestinations handles GET /api/v1/storage/destinations.
func (rt *Router) handleListStorageDestinations(w http.ResponseWriter, r *http.Request) {
	d, ok := rt.storageOrNotImplemented(w)
	if !ok {
		return
	}
	if hidden, err := rt.backupTargetsHidden(r); err != nil {
		rt.internalError(w, "api: list storage destinations: resolve caller", err)
		return
	} else if hidden {
		writeJSON(w, http.StatusOK, []storageDestinationResource{})
		return
	}
	targets, err := rt.backupTargets.ListBackupTargets(r.Context())
	if err != nil {
		rt.internalError(w, "api: list storage destinations failed", err)
		return
	}
	opts, err := d.Options.ListStorageOptions(r.Context())
	if err != nil {
		rt.internalError(w, "api: list storage options failed", err)
		return
	}
	dec := rt.storageDecorations(r.Context())
	out := make([]storageDestinationResource, 0, len(targets))
	for _, t := range targets {
		o, has := opts[t.ID]
		res := rt.toStorageResource(r.Context(), d, t, o, has)
		dec.apply(&res)
		out = append(out, res)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetStorageDestination handles GET /api/v1/storage/destinations/{id}.
func (rt *Router) handleGetStorageDestination(w http.ResponseWriter, r *http.Request) {
	d, ok := rt.storageOrNotImplemented(w)
	if !ok {
		return
	}
	if rt.storageTargetHidden(w, r) {
		return
	}
	t, ok := rt.loadStorageTarget(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	o, has, err := d.Options.GetStorageOptions(r.Context(), t.ID)
	if err != nil {
		rt.internalError(w, "api: get storage options failed", err, slog.String("id", t.ID))
		return
	}
	res := rt.toStorageResource(r.Context(), d, t, o, has)
	rt.storageDecorations(r.Context()).apply(&res)
	writeJSON(w, http.StatusOK, res)
}

// storageTargetHidden answers 404 when strict isolation hides the ownerless targets from the caller.
func (rt *Router) storageTargetHidden(w http.ResponseWriter, r *http.Request) bool {
	hidden, err := rt.backupTargetsHidden(r)
	if err != nil {
		rt.internalError(w, "api: storage destination: resolve caller", err)
		return true
	}
	if hidden {
		writeError(w, http.StatusNotFound, "storage destination not found")
	}
	return hidden
}

func (rt *Router) loadStorageTarget(w http.ResponseWriter, r *http.Request, id string) (store.BackupTarget, bool) {
	t, err := rt.userBackupTarget(r.Context(), id)
	if errors.Is(err, store.ErrBackupTargetNotFound) {
		writeError(w, http.StatusNotFound, "storage destination not found")
		return store.BackupTarget{}, false
	}
	if err != nil {
		rt.internalError(w, "api: load storage destination failed", err, slog.String("id", id))
		return store.BackupTarget{}, false
	}
	return t, true
}

// verifyStorageRequest probes a destination that is not stored yet.
func verifyStorageRequest(ctx context.Context, req storageDestinationRequest, res objectstore.Resolved, pathStyle bool) objectstore.ProbeResult {
	ctx, cancel := context.WithTimeout(ctx, storageProbeTimeout)
	defer cancel()
	c, err := objectstore.New(objectstore.Config{
		Endpoint: res.Endpoint, Region: res.Region, Bucket: req.Bucket,
		AccessKeyID: req.AccessKeyID, SecretAccessKey: req.SecretAccessKey, PathStyle: pathStyle, MaxAttempts: 2,
	})
	if err != nil {
		return objectstore.ProbeResult{Reason: objectstore.ReasonUnknown, Message: err.Error(), Steps: []objectstore.ProbeStep{}}
	}
	return objectstore.Probe(ctx, c)
}

func normalizeStorageRequest(req *storageDestinationRequest) (objectstore.Resolved, bool, error) {
	req.Name = strings.TrimSpace(req.Name)
	req.Bucket = strings.TrimSpace(req.Bucket)
	if req.Name == "" {
		return objectstore.Resolved{}, false, errors.New("name is required")
	}
	if req.Bucket == "" {
		return objectstore.Resolved{}, false, errors.New("bucket is required")
	}
	if req.Preset == "" {
		req.Preset = objectstore.PresetCustom
	}
	res, err := objectstore.Resolve(req.Preset, req.Endpoint, req.Region, req.AccountID)
	if err != nil {
		return objectstore.Resolved{}, false, err
	}
	preset, _ := objectstore.PresetByID(req.Preset)
	pathStyle := preset.PathStyle
	if req.PathStyle != nil {
		pathStyle = *req.PathStyle
	}
	return res, pathStyle, nil
}

// handleCreateStorageDestination handles POST /api/v1/storage/destinations.
func (rt *Router) handleCreateStorageDestination(w http.ResponseWriter, r *http.Request) {
	d, ok := rt.storageOrNotImplemented(w)
	if !ok {
		return
	}
	if rt.backupSecrets == nil {
		writeError(w, http.StatusNotImplemented, "storage destinations need a master key configured on this control plane")
		return
	}
	if rt.refuseHiddenTargetWrite(w, r) {
		return
	}
	var req storageDestinationRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.CheckOnly && req.Kind == storageKindAgent {
		writeError(w, http.StatusBadRequest, "check_only is for S3-compatible destinations")
		return
	}
	// Any request that probes is limited, before validation, which already resolves the host name.
	if (req.CheckOnly || req.Verify) && !rt.allowTargetCheck(r) {
		writeError(w, http.StatusTooManyRequests, "too many destination tests, try again in a minute")
		return
	}
	if req.CheckOnly {
		setAuditDetail(w, map[string]string{"preset": req.Preset, "check_only": "true"})
	}
	if req.Kind == storageKindAgent {
		rt.createAgentStorageDestination(w, r, d, req)
		return
	}
	res, pathStyle, err := normalizeStorageRequest(&req)
	if err == nil && req.QuotaBytes != nil && *req.QuotaBytes < 0 {
		err = errors.New("quota_bytes must not be negative")
	}
	switch {
	case err != nil:
	case req.UseConnection != "" && (req.AccessKeyID != "" || req.SecretAccessKey != ""):
		err = errors.New("use_connection cannot be combined with keys in the same request")
	case req.UseConnection == "" && (req.AccessKeyID == "" || req.SecretAccessKey == ""):
		err = errors.New("access_key_id and secret_access_key are required")
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	preset, _ := objectstore.PresetByID(req.Preset)
	if req.Verify || req.CheckOnly {
		probeReq := req
		if req.UseConnection != "" {
			t := store.BackupTarget{Provider: preset.Provider, Endpoint: res.Endpoint, Region: res.Region, Bucket: req.Bucket}
			if !rt.authorizeTargetConnection(w, r, t, req.UseConnection) {
				return
			}
			probeReq.AccessKeyID, probeReq.SecretAccessKey, err = rt.storageCreds().Borrow(r.Context(), t, req.UseConnection)
			if err != nil {
				rt.logger.Warn("api: create storage destination: borrow key failed", slog.String("error", err.Error()))
				writeError(w, http.StatusBadRequest, "the saved connection cannot be used")
				return
			}
		}
		probe := suggestPathStyle(verifyStorageRequest(r.Context(), probeReq, res, pathStyle), res.Endpoint, pathStyle)
		if req.CheckOnly {
			writeJSON(w, http.StatusOK, probe)
			return
		}
		if !probe.OK {
			writeError(w, http.StatusBadRequest, "connection test failed ("+probe.Reason+"): "+probe.Message)
			return
		}
	}

	id, err := randomBackupTargetID()
	if err != nil {
		rt.internalError(w, "api: create storage destination: generate id failed", err)
		return
	}
	target := store.BackupTarget{ID: id, Name: req.Name, Provider: preset.Provider, Endpoint: res.Endpoint, Region: res.Region, Bucket: req.Bucket, CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	creds := map[string]string{"access_key_id": req.AccessKeyID, "secret_access_key": req.SecretAccessKey}
	if req.UseConnection != "" {
		// Held until the row is saved, so the lender cannot switch or retire in between.
		rt.backupTargetKeyMu.Lock()
		defer rt.backupTargetKeyMu.Unlock()
		if !rt.authorizeTargetConnection(w, r, target, req.UseConnection) {
			return
		}
		creds = map[string]string{objectstore.ConnectionRefKey: req.UseConnection}
	}
	key := store.BackupTargetSecretsKey(id)
	for envKey, val := range creds {
		if err := rt.backupSecrets.SetValue(r.Context(), key, envKey, val); err != nil {
			rt.internalError(w, "api: create storage destination: store credential failed", err, slog.String("id", id), slog.String("key", envKey))
			return
		}
	}
	if err := rt.backupTargets.SaveBackupTarget(r.Context(), target); err != nil {
		rt.internalError(w, "api: create storage destination: save failed", err, slog.String("id", id))
		return
	}
	opts := store.StorageOptions{TargetID: id, Preset: req.Preset, PathStyle: pathStyle, AccountID: strings.TrimSpace(req.AccountID), QuotaBytes: quotaOrZero(req.QuotaBytes)}
	if err := d.Options.SaveStorageOptions(r.Context(), opts); err != nil {
		rt.internalError(w, "api: create storage destination: save options failed", err, slog.String("id", id))
		return
	}
	writeJSON(w, http.StatusCreated, rt.toStorageResource(r.Context(), d, target, opts, true))
}

// writeStorageUpdate stores the row and any new keys; the caller holds backupTargetKeyMu.
// On a move the stored keys are blank while the address changes, so no key meets the other address.
func (rt *Router) writeStorageUpdate(ctx context.Context, id string, req storageDestinationRequest, moved bool, writeRow func(context.Context) error) error {
	if req.AccessKeyID == "" {
		return writeRow(ctx)
	}
	ns := store.BackupTargetSecretsKey(id)
	set := func(ctx context.Context, values map[string]string) error {
		for key, value := range values {
			if err := rt.backupSecrets.SetValue(ctx, ns, key, value); err != nil {
				return fmt.Errorf("set storage destination %s: %w", key, err)
			}
		}
		return nil
	}
	next := map[string]string{"access_key_id": req.AccessKeyID, "secret_access_key": req.SecretAccessKey}
	if !moved {
		if err := set(ctx, next); err != nil {
			return err
		}
		if err := rt.dropConnectionRef(ctx, id); err != nil {
			return err
		}
		return writeRow(ctx)
	}
	// Finish every write even if the caller disconnects.
	ctx = context.WithoutCancel(ctx)
	previous := map[string]string{}
	if reader, ok := rt.backupSecrets.(backup.SecretsResolver); ok {
		for _, key := range []string{"access_key_id", "secret_access_key", objectstore.ConnectionRefKey} {
			// A value that was never stored is an error here, and needs no restore.
			if v, err := reader.Resolve(ctx, ns, key); err == nil && v != "" {
				previous[key] = v
			}
		}
	}
	if err := set(ctx, map[string]string{"access_key_id": "", "secret_access_key": ""}); err != nil {
		return err
	}
	if err := rt.dropConnectionRef(ctx, id); err != nil {
		return err
	}
	if err := writeRow(ctx); err != nil {
		return errors.Join(err, set(ctx, previous))
	}
	return set(ctx, next)
}

// handleUpdateStorageDestination handles PUT /api/v1/storage/destinations/{id}.
func (rt *Router) handleUpdateStorageDestination(w http.ResponseWriter, r *http.Request) {
	d, ok := rt.storageOrNotImplemented(w)
	if !ok {
		return
	}
	if rt.storageTargetHidden(w, r) {
		return
	}
	existing, ok := rt.loadStorageTarget(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	var req storageDestinationRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.UseConnection != "" {
		writeError(w, http.StatusBadRequest, "use_connection applies only when a destination is added")
		return
	}
	if req.CheckOnly {
		writeError(w, http.StatusBadRequest, "check_only applies only when a destination is added")
		return
	}
	if !rt.authorizeRefs(w, r, AbilityWriteSensitive, notFoundAs(http.StatusBadRequest, "unknown node_id"), nodeRef(strings.TrimSpace(req.NodeID))) {
		return
	}
	prev, _, err := d.Options.GetStorageOptions(r.Context(), existing.ID)
	if err != nil {
		rt.internalError(w, "api: update storage destination: load options failed", err, slog.String("id", existing.ID))
		return
	}
	if strings.HasPrefix(existing.Endpoint, store.AgentEndpointScheme) {
		rt.updateAgentStorageDestination(w, r, d, existing, prev, req)
		return
	}
	if strings.HasPrefix(existing.Endpoint, store.AzureEndpointScheme) {
		writeError(w, http.StatusBadRequest, "edit an Azure Blob destination under backup targets")
		return
	}
	res, pathStyle, err := normalizeStorageRequest(&req)
	if err == nil && req.QuotaBytes != nil && *req.QuotaBytes < 0 {
		err = errors.New("quota_bytes must not be negative")
	}
	if err == nil && (req.AccessKeyID == "") != (req.SecretAccessKey == "") {
		err = errors.New("access_key_id and secret_access_key must be set together to rotate credentials")
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if rt.refuseStandbyTargetChange(w, r, existing.ID) {
		return
	}
	preset, _ := objectstore.PresetByID(req.Preset)
	// Held through the row update, so a new own key cannot interleave with a switch.
	rt.backupTargetKeyMu.Lock()
	defer rt.backupTargetKeyMu.Unlock()
	// Reloaded under the lock: a concurrent switch or move changes what the kept key may follow.
	if existing, ok = rt.loadStorageTarget(w, r, existing.ID); !ok {
		return
	}
	moved := existing
	moved.Provider, moved.Endpoint, moved.Region, moved.Bucket = preset.Provider, res.Endpoint, res.Region, req.Bucket
	if req.AccessKeyID == "" {
		if !rt.authorizeKeptKey(w, r, existing, moved) {
			return
		}
	} else if rt.backupSecrets == nil {
		writeError(w, http.StatusNotImplemented, "storage destinations need a master key configured on this control plane")
		return
	}
	writeRow := func(ctx context.Context) error {
		return rt.backupTargets.UpdateBackupTarget(ctx, existing.ID, req.Name, moved.Provider, moved.Endpoint, moved.Region, moved.Bucket)
	}
	relocated := backupTargetDestination(existing.Provider, existing.Endpoint, existing.Region) != backupTargetDestination(moved.Provider, moved.Endpoint, moved.Region)
	if err := rt.writeStorageUpdate(r.Context(), existing.ID, req, relocated, writeRow); err != nil {
		rt.internalError(w, "api: update storage destination failed", err, slog.String("id", existing.ID))
		return
	}
	opts := store.StorageOptions{TargetID: existing.ID, Preset: req.Preset, PathStyle: pathStyle, AccountID: strings.TrimSpace(req.AccountID), QuotaBytes: prev.QuotaBytes}
	if req.QuotaBytes != nil {
		opts.QuotaBytes = *req.QuotaBytes
	}
	if err := d.Options.SaveStorageOptions(r.Context(), opts); err != nil {
		rt.internalError(w, "api: update storage destination: save options failed", err, slog.String("id", existing.ID))
		return
	}
	updated, ok := rt.loadStorageTarget(w, r, existing.ID)
	if !ok {
		return
	}
	out := rt.toStorageResource(r.Context(), d, updated, opts, true)
	rt.storageDecorations(r.Context()).apply(&out)
	writeJSON(w, http.StatusOK, out)
}

// handleDeleteStorageDestination handles DELETE /api/v1/storage/destinations/{id}.
func (rt *Router) handleDeleteStorageDestination(w http.ResponseWriter, r *http.Request) {
	d, ok := rt.storageOrNotImplemented(w)
	if !ok {
		return
	}
	if rt.storageTargetHidden(w, r) {
		return
	}
	id := r.PathValue("id")
	// An unreadable count must not retire a destination a policy still writes to.
	n, err := d.Archive.CountLogArchivePoliciesForTarget(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: delete storage destination: count policies failed", err, slog.String("id", id))
		return
	}
	if n > 0 {
		writeError(w, http.StatusConflict, "storage destination is used by a log archive policy; remove the policy first")
		return
	}
	rt.retireBackupTarget(w, r, id, "storage destination")
}

// handleTestStorageDestination handles POST /api/v1/storage/destinations/{id}/test.
// It answers 200 with the probe outcome even when the probe fails, so
// callers can show the reason and per-step results.
func (rt *Router) handleTestStorageDestination(w http.ResponseWriter, r *http.Request) {
	d, ok := rt.storageOrNotImplemented(w)
	if !ok {
		return
	}
	if rt.storageTargetHidden(w, r) {
		return
	}
	id := r.PathValue("id")
	target, ok := rt.loadStorageTarget(w, r, id)
	if !ok {
		return
	}
	if strings.HasPrefix(target.Endpoint, store.AgentEndpointScheme) {
		writeJSON(w, http.StatusOK, rt.probeAgentDestination(r.Context(), id))
		return
	}
	c, _, err := d.Clients.Client(r.Context(), id)
	if err != nil {
		rt.logger.Error("api: test storage destination: resolve failed", slog.String("error", err.Error()), slog.String("id", id))
		writeError(w, http.StatusBadGateway, "could not load the destination credentials")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), storageProbeTimeout)
	defer cancel()
	probe := objectstore.Probe(ctx, c)
	if opts, has, oerr := d.Options.GetStorageOptions(r.Context(), id); oerr == nil && has {
		probe = suggestPathStyle(probe, target.Endpoint, opts.PathStyle)
	}
	writeJSON(w, http.StatusOK, probe)
}
