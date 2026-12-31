package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
)

// BucketWebhook is one signed webhook on a storage bucket. SecretPlain is empty
// while the signing secret is sealed in the secrets manager.
type BucketWebhook struct {
	ID          string
	BucketID    string
	URL         string
	Events      []string
	KeyPrefix   string
	SecretPlain string
	Sealed      bool
	CreatedAt   time.Time
}

// BucketWebhookDelivery is one event for one webhook: outbox row and log line.
type BucketWebhookDelivery struct {
	ID            string
	WebhookID     string
	EventID       string
	EventType     string
	Payload       string
	State         string
	Attempts      int
	NextAttemptAt time.Time
	LastStatus    int
	LastError     string
	CreatedAt     time.Time
	DeliveredAt   *time.Time
}

// Sentinel errors for bucket webhooks.
var (
	ErrBucketWebhookNotFound = errors.New("store: bucket webhook not found")
	ErrBucketWebhookLimit    = errors.New("store: bucket webhook limit reached")
)

const bucketWebhookColumns = `SELECT id, bucket_id, url, events, key_prefix, secret_plain, sealed, created_at FROM bucket_webhooks`

func scanBucketWebhook(scan func(dest ...any) error) (BucketWebhook, error) {
	// ref: cfa06ce9c0f0
	var (
		w       BucketWebhook
		events  string
		sealed  int
		created string
	)
	if err := scan(&w.ID, &w.BucketID, &w.URL, &events, &w.KeyPrefix, &w.SecretPlain, &sealed, &created); err != nil {
		return BucketWebhook{}, err
	}
	if events != "" {
		w.Events = strings.Split(events, ",")
	}
	w.Sealed = sealed == 1
	var err error
	w.CreatedAt, err = parseStatusTime(created)
	return w, err
}

// CreateBucketWebhook inserts a webhook unless the bucket already has limit of them.
func (db *DB) CreateBucketWebhook(ctx context.Context, w BucketWebhook, limit int) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: create bucket webhook: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM bucket_webhooks WHERE bucket_id = ?`, w.BucketID).Scan(&n); err != nil {
		return fmt.Errorf("store: count bucket webhooks: %w", err)
	}
	if limit > 0 && n >= limit {
		return ErrBucketWebhookLimit
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO bucket_webhooks (id, bucket_id, url, events, key_prefix, secret_plain, sealed, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		w.ID, w.BucketID, w.URL, strings.Join(w.Events, ","), w.KeyPrefix, w.SecretPlain, boolInt(w.Sealed), statusTime(time.Now())); err != nil {
		return fmt.Errorf("store: insert bucket webhook: %w", err)
	}
	return tx.Commit()
}

// ListBucketWebhooks returns a bucket's webhooks oldest first.
func (db *DB) ListBucketWebhooks(ctx context.Context, bucketID string) ([]BucketWebhook, error) {
	rows, err := db.QueryContext(ctx, bucketWebhookColumns+` WHERE bucket_id = ? ORDER BY created_at, id`, bucketID)
	if err != nil {
		return nil, fmt.Errorf("store: list bucket webhooks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []BucketWebhook
	for rows.Next() {
		w, err := scanBucketWebhook(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan bucket webhook: %w", err)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// GetBucketWebhook returns one webhook or ErrBucketWebhookNotFound.
func (db *DB) GetBucketWebhook(ctx context.Context, id string) (BucketWebhook, error) {
	w, err := scanBucketWebhook(db.QueryRowContext(ctx, bucketWebhookColumns+` WHERE id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return BucketWebhook{}, ErrBucketWebhookNotFound
	}
	if err != nil {
		return BucketWebhook{}, fmt.Errorf("store: get bucket webhook %q: %w", id, err)
	}
	return w, nil
}

// SetBucketWebhookSecret replaces the stored secret column and its sealed flag.
func (db *DB) SetBucketWebhookSecret(ctx context.Context, id, plain string, sealed bool) error {
	res, err := db.ExecContext(ctx, `UPDATE bucket_webhooks SET secret_plain = ?, sealed = ? WHERE id = ?`, plain, boolInt(sealed), id)
	if err != nil {
		return fmt.Errorf("store: set bucket webhook secret: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrBucketWebhookNotFound
	}
	return nil
}

// DeleteBucketWebhook removes a webhook and its delivery log.
func (db *DB) DeleteBucketWebhook(ctx context.Context, id string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: delete bucket webhook: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM bucket_webhook_deliveries WHERE webhook_id = ?`, id); err != nil {
		return fmt.Errorf("store: delete bucket webhook deliveries: %w", err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM bucket_webhooks WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete bucket webhook: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrBucketWebhookNotFound
	}
	return tx.Commit()
}

// bucketWebhookExecer is satisfied by both *DB and *sql.Tx so a bucket delete can run it either way.
type bucketWebhookExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// deleteBucketWebhooksFor drops every webhook of a bucket and its delivery log, so a deleted bucket leaves no signing secrets behind.
func deleteBucketWebhooksFor(ctx context.Context, ex bucketWebhookExecer, bucketID string) error {
	if _, err := ex.ExecContext(ctx, `DELETE FROM bucket_webhook_deliveries WHERE webhook_id IN (SELECT id FROM bucket_webhooks WHERE bucket_id = ?)`, bucketID); err != nil {
		return fmt.Errorf("store: delete bucket %q webhook deliveries: %w", bucketID, err)
	}
	if _, err := ex.ExecContext(ctx, `DELETE FROM bucket_webhooks WHERE bucket_id = ?`, bucketID); err != nil {
		return fmt.Errorf("store: delete bucket %q webhooks: %w", bucketID, err)
	}
	return nil
}

// AddBucketWebhookDelivery inserts a delivery; a repeated (webhook, event) pair is ignored and reported as false.
func (db *DB) AddBucketWebhookDelivery(ctx context.Context, d BucketWebhookDelivery) (bool, error) {
	var delivered any
	if d.DeliveredAt != nil {
		delivered = statusTime(*d.DeliveredAt)
	}
	res, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO bucket_webhook_deliveries
		(id, webhook_id, event_id, event_type, payload, state, attempts, next_attempt_at, last_status, last_error, created_at, delivered_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ID, d.WebhookID, d.EventID, d.EventType, d.Payload, d.State, d.Attempts, statusTime(d.NextAttemptAt),
		d.LastStatus, secretmask.Mask(d.LastError), d.CreatedAt.UTC().Format(appEventTimeFormat), delivered)
	if err != nil {
		return false, fmt.Errorf("store: add bucket webhook delivery: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

const bucketWebhookDeliveryColumns = `SELECT id, webhook_id, event_id, event_type, payload, state, attempts, next_attempt_at, last_status, last_error, created_at, delivered_at FROM bucket_webhook_deliveries`

func queryBucketWebhookDeliveries(ctx context.Context, db *DB, q string, args ...any) ([]BucketWebhookDelivery, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: query bucket webhook deliveries: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []BucketWebhookDelivery
	for rows.Next() {
		var (
			d             BucketWebhookDelivery
			next, created string
			delivered     sql.NullString
		)
		if err := rows.Scan(&d.ID, &d.WebhookID, &d.EventID, &d.EventType, &d.Payload, &d.State, &d.Attempts, &next, &d.LastStatus, &d.LastError, &created, &delivered); err != nil {
			return nil, fmt.Errorf("store: scan bucket webhook delivery: %w", err)
		}
		if d.NextAttemptAt, err = parseStatusTime(next); err != nil {
			return nil, err
		}
		if d.CreatedAt, err = parseStatusTime(created); err != nil {
			return nil, err
		}
		if d.DeliveredAt, err = parseNullableStatusTime(delivered); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ListFailingBucketWebhooks returns the webhooks whose newest finished delivery failed.
func (db *DB) ListFailingBucketWebhooks(ctx context.Context) ([]BucketWebhook, error) {
	rows, err := db.QueryContext(ctx, bucketWebhookColumns+` WHERE (SELECT d.state FROM bucket_webhook_deliveries d
		WHERE d.webhook_id = bucket_webhooks.id AND d.state != ? ORDER BY d.created_at DESC, d.id DESC LIMIT 1) = ?
		ORDER BY created_at, id`, WebhookPending, WebhookFailed)
	if err != nil {
		return nil, fmt.Errorf("store: list failing bucket webhooks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []BucketWebhook
	for rows.Next() {
		w, err := scanBucketWebhook(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan bucket webhook: %w", err)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// DueBucketWebhookDeliveries returns pending deliveries whose retry time has come, oldest first.
func (db *DB) DueBucketWebhookDeliveries(ctx context.Context, now time.Time, limit int) ([]BucketWebhookDelivery, error) {
	return queryBucketWebhookDeliveries(ctx, db, bucketWebhookDeliveryColumns+` WHERE state = ? AND next_attempt_at <= ? ORDER BY next_attempt_at LIMIT ?`,
		WebhookPending, statusTime(now), limit)
}

// ListBucketWebhookDeliveries returns a webhook's delivery log, newest first.
func (db *DB) ListBucketWebhookDeliveries(ctx context.Context, webhookID string, limit int) ([]BucketWebhookDelivery, error) {
	return queryBucketWebhookDeliveries(ctx, db, bucketWebhookDeliveryColumns+` WHERE webhook_id = ? ORDER BY created_at DESC, id DESC LIMIT ?`, webhookID, limit)
}

// RecordBucketWebhookAttempt stores one attempt's outcome and prunes settled log rows beyond keep.
func (db *DB) RecordBucketWebhookAttempt(ctx context.Context, d BucketWebhookDelivery, keep int) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: record bucket webhook attempt: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var delivered any
	if d.DeliveredAt != nil {
		delivered = statusTime(*d.DeliveredAt)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE bucket_webhook_deliveries SET state = ?, attempts = ?, next_attempt_at = ?, last_status = ?, last_error = ?, delivered_at = ? WHERE id = ?`,
		d.State, d.Attempts, statusTime(d.NextAttemptAt), d.LastStatus, secretmask.Mask(d.LastError), delivered, d.ID); err != nil {
		return fmt.Errorf("store: update bucket webhook delivery: %w", err)
	}
	if keep > 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM bucket_webhook_deliveries WHERE webhook_id = ? AND state != ? AND id NOT IN
			(SELECT id FROM bucket_webhook_deliveries WHERE webhook_id = ? ORDER BY created_at DESC, id DESC LIMIT ?)`, d.WebhookID, WebhookPending, d.WebhookID, keep); err != nil {
			return fmt.Errorf("store: prune bucket webhook deliveries: %w", err)
		}
	}
	return tx.Commit()
}
