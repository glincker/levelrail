package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// incrementalVolumeSetter is optional on BackupTargetStore, so older fakes keep compiling.
type incrementalVolumeSetter interface {
	SetBackupTargetIncrementalVolumes(ctx context.Context, id string, enabled bool) error
}

// incrementalProblem says why a destination cannot hold an incremental repository; "" is fine.
func incrementalProblem(provider, privateKey, passphrase string) string {
	// ref: fe0968498a3f
	switch {
	case provider == backupProviderWebDAV:
		return "incremental_volumes is not available for WebDAV: use S3, SFTP with a private key, or a local directory"
	case provider == backupProviderAzure:
		return "incremental_volumes is not available for Azure Blob: use S3, SFTP with a private key, or a local directory"
	case provider == backupProviderSFTP && (privateKey == "" || passphrase != ""):
		return "incremental_volumes over SFTP needs a private key without a passphrase"
	}
	return ""
}

// ensureResticPassword creates the repository password once. It never replaces one: that
// would strand every snapshot already written.
func (rt *Router) ensureResticPassword(ctx context.Context, id string) error {
	reader, ok := rt.backupSecrets.(backup.SecretsResolver)
	if !ok {
		return errors.New("the secrets store cannot be read back")
	}
	key := store.BackupTargetSecretsKey(id)
	if _, err := reader.Resolve(ctx, key, backup.ResticPasswordKey); !errors.Is(err, secrets.ErrValueNotFound) {
		return err
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Errorf("generate repository password: %w", err)
	}
	return rt.backupSecrets.SetValue(ctx, key, backup.ResticPasswordKey, base64.RawURLEncoding.EncodeToString(buf))
}

type setIncrementalVolumesRequest struct {
	Enabled bool `json:"enabled"`
}

// handleSetBackupTargetIncremental turns encrypted, deduplicated volume backups on or off for a target.
// Existing backups are never rewritten.
func (rt *Router) handleSetBackupTargetIncremental(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	setter, ok := rt.backupTargets.(incrementalVolumeSetter)
	if !ok || rt.backupSecrets == nil {
		writeError(w, http.StatusNotImplemented, "incremental volume backups are not available on this control plane")
		return
	}
	if hidden, err := rt.backupTargetsHidden(r); err != nil {
		rt.internalError(w, "api: set incremental volumes: resolve caller", err)
		return
	} else if hidden {
		writeError(w, http.StatusNotFound, "backup target not found")
		return
	}
	if rt.refuseStandbyTargetChange(w, r, id) {
		return
	}
	current, err := rt.userBackupTarget(r.Context(), id)
	if errors.Is(err, store.ErrBackupTargetNotFound) {
		writeError(w, http.StatusNotFound, "backup target not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: set incremental volumes: load failed", err, slog.String("id", id))
		return
	}
	var req setIncrementalVolumesRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.Enabled {
		if p := rt.storedIncrementalProblem(r.Context(), current); p != "" {
			writeError(w, http.StatusBadRequest, p)
			return
		}
		if err := rt.ensureResticPassword(r.Context(), id); err != nil {
			rt.internalError(w, "api: set incremental volumes: repository password failed", err, slog.String("id", id))
			return
		}
	}
	if err := setter.SetBackupTargetIncrementalVolumes(r.Context(), id, req.Enabled); err != nil {
		rt.internalError(w, "api: set incremental volumes failed", err, slog.String("id", id))
		return
	}
	current.IncrementalVolumes = req.Enabled
	writeJSON(w, http.StatusOK, toBackupTargetResource(current))
}

func (rt *Router) storedIncrementalProblem(ctx context.Context, t store.BackupTarget) string {
	provider := toBackupTargetResource(t).Provider
	privateKey, passphrase := "", ""
	if reader, ok := rt.backupSecrets.(backup.SecretsResolver); ok && provider == backupProviderSFTP {
		key := store.BackupTargetSecretsKey(t.ID)
		privateKey, _ = reader.Resolve(ctx, key, "private_key")
		passphrase, _ = reader.Resolve(ctx, key, "key_passphrase")
	}
	return incrementalProblem(provider, privateKey, passphrase)
}
