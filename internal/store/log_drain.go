package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// LogDrainType selects which external sink protocol a service's log
// drain uses.
type LogDrainType string

// The sink protocols internal/telemetry's forwarder knows how to
// build (internal/telemetry/drain.go).
const (
	LogDrainHTTP   LogDrainType = "http"
	LogDrainSyslog LogDrainType = "syslog"
	LogDrainSplunk LogDrainType = "splunk"
	// LogDrainElasticsearch also covers OpenSearch.
	LogDrainElasticsearch LogDrainType = "elasticsearch"
)

// LogDrain is one service's external log-forwarding configuration
// (migrations/0047_service_log_drain.sql), the Coolify-parity per-app
// log_drain field: forward this service's container log stream to Target
// alongside the existing node-local store, in addition to it, never
// instead of it. Enabled lets an operator keep Target configured but
// pause forwarding without losing the value.
type LogDrain struct {
	Type    LogDrainType `json:"type"`
	Target  string       `json:"target"`
	Enabled bool         `json:"enabled"`
	// HeaderName is the optional auth header; its value lives in the secrets store
	// under LogDrainSecretService, never in this row.
	HeaderName string `json:"header_name,omitempty"`
	// Index is the optional Splunk index; the HEC token lives in the same secret slot as a header value.
	Index string `json:"index,omitempty"`
	// Username selects basic auth on an elasticsearch drain; empty means the secret is an API key.
	Username string `json:"username,omitempty"`
}

// LogDrainSecretKey is the secrets store key of a drain's header value.
const LogDrainSecretKey = "header"

// LogDrainSecretService is the secrets namespace of one app's drain header, separate from the
// app's own env secrets so it never shows in its secret list.
func LogDrainSecretService(app string) string { return "logdrain:" + app }

// UpdateServiceLogDrain sets or clears svc's log drain, the only way
// log_drain ever changes: SaveDesiredService's own doc comment explains
// why this is deliberately excluded from that method's full-record-
// replace semantics, the same reasoning UpdateServiceStorageTarget
// already establishes for storage_target_id. drain nil clears it.
func (db *DB) UpdateServiceLogDrain(ctx context.Context, name string, drain *LogDrain) error {
	drainJSON, err := logDrainColumn(name, drain)
	if err != nil {
		return err
	}

	res, err := db.ExecContext(ctx, `
		UPDATE desired_services SET log_drain = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?
	`, drainJSON, name)
	if err != nil {
		return fmt.Errorf("store: update log drain for service %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: update log drain for service %q: rows affected: %w", name, err)
	}
	if n == 0 {
		return ErrServiceNotFound
	}
	return nil
}

// ErrLogDrainChanged means the stored drain no longer matches the one the writer read.
var ErrLogDrainChanged = errors.New("store: log drain changed since it was read")

func logDrainColumn(name string, drain *LogDrain) (sql.NullString, error) {
	if drain == nil {
		return sql.NullString{}, nil
	}
	b, err := json.Marshal(drain)
	if err != nil {
		return sql.NullString{}, fmt.Errorf("store: marshal log drain for service %q: %w", name, err)
	}
	return sql.NullString{String: string(b), Valid: true}, nil
}

// SwapServiceLogDrain replaces prev with next in one statement, or returns ErrLogDrainChanged. nil means no drain.
func (db *DB) SwapServiceLogDrain(ctx context.Context, name string, prev, next *LogDrain) error {
	prevJSON, err := logDrainColumn(name, prev)
	if err != nil {
		return err
	}
	nextJSON, err := logDrainColumn(name, next)
	if err != nil {
		return err
	}
	res, err := db.ExecContext(ctx, `
		UPDATE desired_services SET log_drain = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ? AND log_drain IS ?
	`, nextJSON, name, prevJSON)
	if err != nil {
		return fmt.Errorf("store: swap log drain for service %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: swap log drain for service %q: rows affected: %w", name, err)
	}
	if n > 0 {
		return nil
	}
	if _, err := db.GetDesiredService(ctx, name); err != nil {
		return err
	}
	return ErrLogDrainChanged
}
