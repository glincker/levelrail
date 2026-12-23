package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ProviderBuiltin marks the backup_targets row backing one built-in bucket.
const ProviderBuiltin = "builtin"

// Built-in bucket states.
const (
	BucketStatePending  = "pending"
	BucketStateReady    = "ready"
	BucketStateDeleting = "deleting"
	BucketStateFailed   = "failed"
)

// ObjectStorageSettings is the built-in object storage switch.
type ObjectStorageSettings struct {
	Enabled    bool
	PublicHost string
	UpdatedAt  string
}

// BuiltinTargetID names the destination row that holds one built-in bucket's own key.
func BuiltinTargetID(bucketID string) string { return "bt_obj_" + bucketID }

// GetObjectStorageSettings returns the settings, disabled when never saved.
func (db *DB) GetObjectStorageSettings(ctx context.Context) (ObjectStorageSettings, error) {
	// ref: b6f93cda716e
	var s ObjectStorageSettings
	var enabled int
	err := db.QueryRowContext(ctx, `SELECT enabled, public_host, updated_at FROM object_storage_settings WHERE id = 1`).
		Scan(&enabled, &s.PublicHost, &s.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ObjectStorageSettings{}, nil
	}
	if err != nil {
		return ObjectStorageSettings{}, fmt.Errorf("store: get object storage settings: %w", err)
	}
	s.Enabled = enabled != 0
	return s, nil
}

// PublicObjectHost returns the built-in gateway's public host name, empty when it has none.
func (db *DB) PublicObjectHost(ctx context.Context) (string, error) {
	s, err := db.GetObjectStorageSettings(ctx)
	return s.PublicHost, err
}

// SaveObjectStorageSettings upserts the settings row.
func (db *DB) SaveObjectStorageSettings(ctx context.Context, s ObjectStorageSettings) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO object_storage_settings (id, enabled, public_host, updated_at) VALUES (1, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET enabled = excluded.enabled, public_host = excluded.public_host, updated_at = excluded.updated_at
	`, boolInt(s.Enabled), s.PublicHost, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("store: save object storage settings: %w", err)
	}
	return nil
}

// CreateBuiltinBucket inserts a pending bucket together with its own destination row.
func (db *DB) CreateBuiltinBucket(ctx context.Context, b StorageBucket) (StorageBucket, error) {
	b.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	b.Purpose = StorageBucketPurposeApp
	b.TargetID = BuiltinTargetID(b.ID)
	b.Prefix = ""
	b.State = BucketStatePending
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return StorageBucket{}, fmt.Errorf("store: begin create built-in bucket: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO backup_targets (id, name, provider, endpoint, region, bucket, created_at) VALUES (?, ?, ?, '', '', ?, ?)
	`, b.TargetID, "builtin/"+b.Name, ProviderBuiltin, b.BackendBucket, b.CreatedAt); err != nil {
		return StorageBucket{}, fmt.Errorf("store: create destination for bucket %q: %w", b.Name, err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO storage_buckets (`+storageBucketCols+`, backend_bucket, state) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, b.ID, b.Name, b.TargetID, b.Prefix, boolInt(b.Public), b.QuotaBytes, b.LifecycleDays, b.LastSweptAt, b.CreatedAt, b.Purpose,
		b.BackendBucket, b.State); err != nil {
		if isStorageBucketConflict(err) {
			return StorageBucket{}, ErrStorageBucketExists
		}
		return StorageBucket{}, fmt.Errorf("store: create built-in bucket %q: %w", b.Name, err)
	}
	if err := tx.Commit(); err != nil {
		return StorageBucket{}, fmt.Errorf("store: commit built-in bucket %q: %w", b.Name, err)
	}
	return b, nil
}

// SetStorageBucketState records what the object storage controller last saw; a deleting row stays deleting.
func (db *DB) SetStorageBucketState(ctx context.Context, id, state, reason string) error {
	if _, err := db.ExecContext(ctx, `UPDATE storage_buckets SET state = ?, state_reason = ? WHERE id = ? AND state <> ?`,
		state, reason, id, BucketStateDeleting); err != nil {
		return fmt.Errorf("store: set state of storage bucket %q: %w", id, err)
	}
	return nil
}

// MarkStorageBucketDeleting hands a built-in bucket to the controller for removal.
func (db *DB) MarkStorageBucketDeleting(ctx context.Context, id string, purge bool) error {
	res, err := db.ExecContext(ctx, `UPDATE storage_buckets SET state = ?, state_reason = '', purge = ? WHERE id = ?`,
		BucketStateDeleting, boolInt(purge), id)
	if err != nil {
		return fmt.Errorf("store: mark storage bucket %q deleting: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrStorageBucketNotFound
	}
	return nil
}

// SetBackupTargetEndpoint repoints a built-in destination row at the gateway.
func (db *DB) SetBackupTargetEndpoint(ctx context.Context, id, endpoint string) error {
	if _, err := db.ExecContext(ctx, `UPDATE backup_targets SET endpoint = ? WHERE id = ? AND provider = ?`,
		endpoint, id, ProviderBuiltin); err != nil {
		return fmt.Errorf("store: set endpoint of backup target %q: %w", id, err)
	}
	return nil
}

// SetStorageBucketStateIf writes only if the row still holds what the caller observed.
func (db *DB) SetStorageBucketStateIf(ctx context.Context, observed StorageBucket, state, reason string) error {
	if _, err := db.ExecContext(ctx, `UPDATE storage_buckets SET state = ?, state_reason = ? WHERE id = ? AND state = ? AND state_reason = ? AND state <> ?`,
		state, reason, observed.ID, observed.State, observed.StateReason, BucketStateDeleting); err != nil {
		return fmt.Errorf("store: set state of storage bucket %q: %w", observed.ID, err)
	}
	return nil
}

// CancelStorageBucketDelete returns a bucket the gateway refused to remove to service.
func (db *DB) CancelStorageBucketDelete(ctx context.Context, id, reason string) error {
	if _, err := db.ExecContext(ctx, `UPDATE storage_buckets SET state = ?, state_reason = ?, purge = 0 WHERE id = ? AND state = ?`,
		BucketStateReady, reason, id, BucketStateDeleting); err != nil {
		return fmt.Errorf("store: cancel delete of storage bucket %q: %w", id, err)
	}
	return nil
}

// DeleteBuiltinBucket removes the bucket, its bindings, its destination row and that row's secrets in one transaction.
func (db *DB) DeleteBuiltinBucket(ctx context.Context, id string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: delete built-in bucket %q: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := deleteBucketWebhooksFor(ctx, tx, id); err != nil {
		return err
	}
	if err := deleteBucketUploadWatchFor(ctx, tx, id); err != nil {
		return err
	}
	target := BuiltinTargetID(id)
	for _, q := range []struct{ query, arg string }{
		{`DELETE FROM storage_bucket_bindings WHERE bucket_id = ?`, id},
		{`DELETE FROM storage_buckets WHERE id = ?`, id},
		{`DELETE FROM backup_targets WHERE id = ?`, target},
	} {
		if _, err := tx.ExecContext(ctx, q.query, q.arg); err != nil {
			return fmt.Errorf("store: delete built-in bucket %q: %w", id, err)
		}
	}
	if err := deleteServiceSecretsTx(ctx, tx, BackupTargetSecretsKey(target)); err != nil {
		return err
	}
	if err := forgetConnectionRef(ctx, tx, ConnectionRefBackupTarget+target); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: delete built-in bucket %q: %w", id, err)
	}
	return nil
}
