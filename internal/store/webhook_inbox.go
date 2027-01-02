package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Errors of the webhook inbox.
var (
	ErrWebhookInboxNotFound   = errors.New("store: webhook inbox entry not found")
	ErrWebhookInboxNameTaken  = errors.New("store: webhook inbox name already used")
	ErrWebhookInboxAppFull    = errors.New("store: webhook inbox full for this app")
	ErrWebhookInboxGlobalFull = errors.New("store: webhook inbox full")
)

// Delivery states of a stored webhook.
const (
	WebhookDeliveryPending   = "pending"
	WebhookDeliveryDelivered = "delivered"
)

// WebhookInboxSecretsKey is the secrets namespace holding a hook's signing secret.
func WebhookInboxSecretsKey(hookID string) string { return "webhook-inbox/" + hookID }

// WebhookInboxHook is one public intake address of an app.
type WebhookInboxHook struct {
	ID          string
	AppName     string
	Incarnation string
	Name        string
	Mode        string
	TargetPath  string
	TokenHash   string
	Enabled     bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// WebhookInboxDelivery is one stored webhook. Headers and Body are empty in lists.
type WebhookInboxDelivery struct {
	ID          string
	HookID      string
	AppName     string
	Incarnation string
	DedupeKey   string
	Status      string
	Size        int64
	Attempts    int
	LastStatus  int
	LastError   string
	ReceivedAt  time.Time
	DeliveredAt time.Time
	Headers     map[string][]string
	Body        []byte
}

// WebhookInboxLimits bounds stored, not yet delivered and total data.
type WebhookInboxLimits struct {
	AppPending      int
	AppPendingBytes int64
	GlobalBytes     int64
}

const webhookHookColumns = `id, app_name, incarnation, name, mode, target_path, token_hash, enabled, created_at, updated_at`

func scanWebhookHook(row interface{ Scan(...any) error }) (WebhookInboxHook, error) {
	// ref: 3acf1d7aed5c
	var h WebhookInboxHook
	var enabled int
	var created, updated int64
	err := row.Scan(&h.ID, &h.AppName, &h.Incarnation, &h.Name, &h.Mode, &h.TargetPath, &h.TokenHash, &enabled, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return h, ErrWebhookInboxNotFound
	}
	if err != nil {
		return h, fmt.Errorf("store: read webhook inbox hook: %w", err)
	}
	h.Enabled = enabled != 0
	h.CreatedAt, h.UpdatedAt = time.Unix(0, created).UTC(), time.Unix(0, updated).UTC()
	return h, nil
}

// CreateWebhookInboxHook saves a new hook.
func (db *DB) CreateWebhookInboxHook(ctx context.Context, h WebhookInboxHook) error {
	res, err := db.ExecContext(ctx, `INSERT INTO webhook_inbox_hooks (`+webhookHookColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT (app_name, incarnation, name) DO NOTHING`,
		h.ID, h.AppName, h.Incarnation, h.Name, h.Mode, h.TargetPath, h.TokenHash, h.Enabled, h.CreatedAt.UnixNano(), h.UpdatedAt.UnixNano())
	if err != nil {
		return fmt.Errorf("store: create webhook inbox hook: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrWebhookInboxNameTaken
	}
	return nil
}

// UpdateWebhookInboxHook changes a hook's target path and enabled flag.
func (db *DB) UpdateWebhookInboxHook(ctx context.Context, h WebhookInboxHook) error {
	_, err := db.ExecContext(ctx, `UPDATE webhook_inbox_hooks SET target_path = ?, enabled = ?, updated_at = ? WHERE id = ? AND app_name = ? AND incarnation = ?`,
		h.TargetPath, h.Enabled, h.UpdatedAt.UnixNano(), h.ID, h.AppName, h.Incarnation)
	if err != nil {
		return fmt.Errorf("store: update webhook inbox hook: %w", err)
	}
	return nil
}

// GetWebhookInboxHook reads a hook by id; the caller must check the app and incarnation.
func (db *DB) GetWebhookInboxHook(ctx context.Context, id string) (WebhookInboxHook, error) {
	return scanWebhookHook(db.QueryRowContext(ctx, `SELECT `+webhookHookColumns+` FROM webhook_inbox_hooks WHERE id = ?`, id))
}

// ListWebhookInboxHooks returns the hooks of one app incarnation.
func (db *DB) ListWebhookInboxHooks(ctx context.Context, app, incarnation string) ([]WebhookInboxHook, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+webhookHookColumns+` FROM webhook_inbox_hooks WHERE app_name = ? AND incarnation = ? ORDER BY name`, app, incarnation)
	if err != nil {
		return nil, fmt.Errorf("store: list webhook inbox hooks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []WebhookInboxHook
	for rows.Next() {
		h, err := scanWebhookHook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list webhook inbox hooks: %w", err)
	}
	return out, nil
}

// DeleteWebhookInboxHook removes a hook and everything it received.
func (db *DB) DeleteWebhookInboxHook(ctx context.Context, app, incarnation, id string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: delete webhook inbox hook: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `DELETE FROM webhook_inbox_hooks WHERE id = ? AND app_name = ? AND incarnation = ?`, id, app, incarnation)
	if err != nil {
		return fmt.Errorf("store: delete webhook inbox hook: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrWebhookInboxNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM webhook_inbox_deliveries WHERE hook_id = ?`, id); err != nil {
		return fmt.Errorf("store: delete webhook inbox deliveries: %w", err)
	}
	if err := deleteServiceSecretsTx(ctx, tx, WebhookInboxSecretsKey(id)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: delete webhook inbox hook: %w", err)
	}
	return nil
}

// BindWebhookInbox moves a restored app's hooks and stored webhooks from its old life to the new one.
func (db *DB) BindWebhookInbox(ctx context.Context, app, from, to string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: bind webhook inbox: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []string{
		`UPDATE webhook_inbox_hooks SET incarnation = ? WHERE app_name = ? AND incarnation = ?`,
		`UPDATE webhook_inbox_deliveries SET incarnation = ? WHERE app_name = ? AND incarnation = ?`,
	} {
		if _, err := tx.ExecContext(ctx, q, to, app, from); err != nil {
			return fmt.Errorf("store: bind webhook inbox: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: bind webhook inbox: %w", err)
	}
	return nil
}

// dropWebhookInboxTx removes an app's hooks, their signing secrets and stored webhooks.
func dropWebhookInboxTx(ctx context.Context, tx *sql.Tx, app string) error {
	ids, err := webhookHookIDs(ctx, tx, app)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := deleteServiceSecretsTx(ctx, tx, WebhookInboxSecretsKey(id)); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM webhook_inbox_hooks WHERE app_name = ?`, app); err != nil {
		return fmt.Errorf("webhook inbox hooks: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM webhook_inbox_deliveries WHERE app_name = ?`, app); err != nil {
		return fmt.Errorf("webhook inbox deliveries: %w", err)
	}
	return nil
}

func webhookHookIDs(ctx context.Context, tx *sql.Tx, app string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM webhook_inbox_hooks WHERE app_name = ?`, app)
	if err != nil {
		return nil, fmt.Errorf("webhook inbox hooks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("webhook inbox hooks: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("webhook inbox hooks: %w", err)
	}
	return ids, nil
}

// AddWebhookInboxDelivery commits one webhook. It returns the stored id and whether
// it was already there. The limits are checked in the insert itself, and nothing is evicted.
func (db *DB) AddWebhookInboxDelivery(ctx context.Context, d WebhookInboxDelivery, lim WebhookInboxLimits) (string, bool, error) {
	if id, err := db.webhookDuplicate(ctx, d.HookID, d.DedupeKey); err != nil || id != "" {
		return id, id != "", err
	}
	headers, err := json.Marshal(d.Headers)
	if err != nil {
		return "", false, fmt.Errorf("store: encode webhook headers: %w", err)
	}
	if d.Body == nil {
		d.Body = []byte{}
	}
	res, err := db.ExecContext(ctx, `INSERT INTO webhook_inbox_deliveries
		(id, hook_id, app_name, incarnation, dedupe_key, status, size, received_at, headers, body)
		SELECT ?,?,?,?,?,?,?,?,?,?
		WHERE EXISTS (SELECT 1 FROM webhook_inbox_hooks WHERE id = ? AND app_name = ? AND incarnation = ?)
		AND (SELECT COUNT(*) FROM webhook_inbox_deliveries WHERE app_name = ? AND status <> ?) < ?
		AND (SELECT COALESCE(SUM(size), 0) FROM webhook_inbox_deliveries WHERE app_name = ? AND status <> ?) + ? <= ?
		AND (SELECT COALESCE(SUM(size), 0) FROM webhook_inbox_deliveries) + ? <= ?
		ON CONFLICT (hook_id, dedupe_key) DO NOTHING`,
		d.ID, d.HookID, d.AppName, d.Incarnation, d.DedupeKey, WebhookDeliveryPending, d.Size, d.ReceivedAt.UnixNano(), string(headers), d.Body,
		d.HookID, d.AppName, d.Incarnation,
		d.AppName, WebhookDeliveryDelivered, lim.AppPending,
		d.AppName, WebhookDeliveryDelivered, d.Size, lim.AppPendingBytes,
		d.Size, lim.GlobalBytes)
	if err != nil {
		return "", false, fmt.Errorf("store: add webhook delivery: %w", err)
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return d.ID, false, nil
	}
	return db.webhookRefusal(ctx, d, lim)
}

func (db *DB) webhookDuplicate(ctx context.Context, hookID, key string) (string, error) {
	var id string
	err := db.QueryRowContext(ctx, `SELECT id FROM webhook_inbox_deliveries WHERE hook_id = ? AND dedupe_key = ?`, hookID, key).Scan(&id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("store: find webhook delivery: %w", err)
	}
	return id, nil
}

// webhookRefusal says why an insert stored nothing.
func (db *DB) webhookRefusal(ctx context.Context, d WebhookInboxDelivery, lim WebhookInboxLimits) (string, bool, error) {
	if id, err := db.webhookDuplicate(ctx, d.HookID, d.DedupeKey); err != nil || id != "" {
		return id, id != "", err
	}
	if _, err := db.GetWebhookInboxHook(ctx, d.HookID); err != nil {
		return "", false, err
	}
	var count int
	var size int64
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(size), 0) FROM webhook_inbox_deliveries WHERE app_name = ? AND status <> ?`,
		d.AppName, WebhookDeliveryDelivered).Scan(&count, &size); err != nil {
		return "", false, fmt.Errorf("store: count webhook deliveries: %w", err)
	}
	if count >= lim.AppPending || size+d.Size > lim.AppPendingBytes {
		return "", false, ErrWebhookInboxAppFull
	}
	return "", false, ErrWebhookInboxGlobalFull
}

const webhookDeliveryColumns = `id, hook_id, app_name, incarnation, dedupe_key, status, size, attempts, last_status, last_error, received_at, delivered_at`

func scanWebhookInboxDelivery(row interface{ Scan(...any) error }, extra ...any) (WebhookInboxDelivery, error) {
	var d WebhookInboxDelivery
	var received, delivered int64
	dest := append([]any{&d.ID, &d.HookID, &d.AppName, &d.Incarnation, &d.DedupeKey, &d.Status, &d.Size, &d.Attempts, &d.LastStatus, &d.LastError, &received, &delivered}, extra...)
	err := row.Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrWebhookInboxNotFound
	}
	if err != nil {
		return d, fmt.Errorf("store: read webhook delivery: %w", err)
	}
	d.ReceivedAt = time.Unix(0, received).UTC()
	if delivered > 0 {
		d.DeliveredAt = time.Unix(0, delivered).UTC()
	}
	return d, nil
}

// ListWebhookInboxDeliveries returns the newest stored webhooks of a hook, without content.
func (db *DB) ListWebhookInboxDeliveries(ctx context.Context, app, incarnation, hookID string, limit int) ([]WebhookInboxDelivery, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+webhookDeliveryColumns+` FROM webhook_inbox_deliveries
		WHERE app_name = ? AND incarnation = ? AND hook_id = ? ORDER BY received_at DESC LIMIT ?`, app, incarnation, hookID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list webhook deliveries: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []WebhookInboxDelivery
	for rows.Next() {
		d, err := scanWebhookInboxDelivery(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list webhook deliveries: %w", err)
	}
	return out, nil
}

// GetWebhookInboxDelivery reads one stored webhook with its content.
func (db *DB) GetWebhookInboxDelivery(ctx context.Context, app, incarnation, hookID, id string) (WebhookInboxDelivery, error) {
	var headers string
	var body []byte
	d, err := scanWebhookInboxDelivery(db.QueryRowContext(ctx, `SELECT `+webhookDeliveryColumns+`, headers, body FROM webhook_inbox_deliveries
		WHERE id = ? AND hook_id = ? AND app_name = ? AND incarnation = ?`, id, hookID, app, incarnation), &headers, &body)
	if err != nil {
		return d, err
	}
	if err := json.Unmarshal([]byte(headers), &d.Headers); err != nil {
		return d, fmt.Errorf("store: decode webhook headers: %w", err)
	}
	d.Body = body
	return d, nil
}

// RecordWebhookInboxAttempt saves the outcome of one send. A delivered row stays delivered.
func (db *DB) RecordWebhookInboxAttempt(ctx context.Context, id string, ok bool, code int, errMsg string, now time.Time) error {
	var delivered int64
	status := WebhookDeliveryPending
	if ok {
		delivered, status = now.UnixNano(), WebhookDeliveryDelivered
	}
	_, err := db.ExecContext(ctx, `UPDATE webhook_inbox_deliveries SET attempts = attempts + 1, last_status = ?, last_error = ?,
		status = CASE WHEN status = ? THEN status ELSE ? END,
		delivered_at = CASE WHEN ? > 0 THEN ? ELSE delivered_at END WHERE id = ?`,
		code, errMsg, WebhookDeliveryDelivered, status, delivered, delivered, id)
	if err != nil {
		return fmt.Errorf("store: record webhook attempt: %w", err)
	}
	return nil
}

// PruneWebhookInbox drops webhooks past their retention.
func (db *DB) PruneWebhookInbox(ctx context.Context, deliveredBefore, pendingBefore time.Time) (int64, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM webhook_inbox_deliveries
		WHERE (status = ? AND delivered_at < ?) OR (status <> ? AND received_at < ?)`,
		WebhookDeliveryDelivered, deliveredBefore.UnixNano(), WebhookDeliveryDelivered, pendingBefore.UnixNano())
	if err != nil {
		return 0, fmt.Errorf("store: prune webhook inbox: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}
