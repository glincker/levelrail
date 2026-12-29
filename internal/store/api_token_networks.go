package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// SetAPITokenNetworks replaces a token's allowed networks. An empty list removes the row, so the token accepts any address again.
func (db *DB) SetAPITokenNetworks(ctx context.Context, tokenID string, networks []string) error {
	if len(networks) == 0 {
		if _, err := db.ExecContext(ctx, `DELETE FROM api_token_networks WHERE token_id = ?`, tokenID); err != nil {
			return fmt.Errorf("store: clear token networks: %w", err)
		}
		return nil
	}
	raw, err := json.Marshal(networks)
	if err != nil {
		return fmt.Errorf("store: encode token networks: %w", err)
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO api_token_networks (token_id, networks, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(token_id) DO UPDATE SET networks = excluded.networks, updated_at = excluded.updated_at`,
		tokenID, string(raw), time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("store: set token networks: %w", err)
	}
	return nil
}

// GetAPITokenNetworks returns a token's allowed networks, nil when it has none.
func (db *DB) GetAPITokenNetworks(ctx context.Context, tokenID string) ([]string, error) {
	var raw string
	err := db.reader().QueryRowContext(ctx, `SELECT networks FROM api_token_networks WHERE token_id = ?`, tokenID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get token networks: %w", err)
	}
	return decodeNetworks(raw)
}

// ListAPITokenNetworks returns every token's allowed networks by token id.
func (db *DB) ListAPITokenNetworks(ctx context.Context) (map[string][]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT token_id, networks FROM api_token_networks`)
	if err != nil {
		return nil, fmt.Errorf("store: list token networks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]string{}
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, fmt.Errorf("store: scan token networks: %w", err)
		}
		list, err := decodeNetworks(raw)
		if err != nil {
			return nil, err
		}
		out[id] = list
	}
	return out, rows.Err()
}

func decodeNetworks(raw string) ([]string, error) {
	var list []string
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, fmt.Errorf("store: decode token networks: %w", err)
	}
	return list, nil
}
