package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// EditServiceDomains rewrites only name's domain list, reading and writing
// it in one transaction so a concurrent edit to any other setting is never
// overwritten. edit returns the new list; its error aborts the change.
// Returns ErrServiceNotFound, or *ErrDomainTaken via errors.As.
func (db *DB) EditServiceDomains(ctx context.Context, name string, edit func(current []string) ([]string, error)) (domains []string, changed bool, err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, fmt.Errorf("store: edit domains for %q: begin transaction: %w", name, err)
	}
	defer func() {
		_ = tx.Rollback() // no-op if Commit already succeeded
	}()

	var added []string
	next, changed, err := editServiceDomainsTx(ctx, tx, name, func(current []string) ([]string, error) {
		out, err := edit(current)
		for _, d := range out {
			if !slices.Contains(current, d) {
				added = append(added, d)
			}
		}
		return out, err
	})
	if err != nil || !changed {
		return next, false, err
	}
	if err := copyDomainSettingsTx(ctx, tx, added); err != nil {
		return nil, false, fmt.Errorf("store: edit domains for %q: %w", name, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, false, fmt.Errorf("store: edit domains for %q: commit: %w", name, err)
	}
	return next, true, nil
}

// editServiceDomainsTx is EditServiceDomains inside the caller's transaction.
func editServiceDomainsTx(ctx context.Context, tx *sql.Tx, name string, edit func(current []string) ([]string, error)) ([]string, bool, error) {
	var raw string
	err := tx.QueryRowContext(ctx, `SELECT domains FROM desired_services WHERE name = ?`, name).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, ErrServiceNotFound
	}
	if err != nil {
		return nil, false, fmt.Errorf("store: edit domains for %q: read: %w", name, err)
	}
	current, err := decodeDomainList(raw)
	if err != nil {
		return nil, false, fmt.Errorf("store: edit domains for %q: decode: %w", name, err)
	}
	next, err := edit(slices.Clone(current))
	if err != nil {
		return nil, false, err
	}
	next = nonNilSlice(next)
	if slices.Equal(current, next) {
		return next, false, nil
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		return nil, false, fmt.Errorf("store: edit domains for %q: encode: %w", name, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE desired_services SET domains = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?`, string(encoded), name); err != nil {
		return nil, false, fmt.Errorf("store: edit domains for %q: write: %w", name, err)
	}
	if err := claimServiceDomains(ctx, tx, name, next); err != nil {
		return nil, false, fmt.Errorf("store: edit domains for %q: %w", name, err)
	}
	// A Pages site is routed from static_sites, so mirror the edit there or ingress never sees it.
	res, err := tx.ExecContext(ctx, `UPDATE static_sites SET domains = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?`, string(encoded), name)
	if err != nil {
		return nil, false, fmt.Errorf("store: edit domains for %q: sync static site: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, false, fmt.Errorf("store: edit domains for %q: static site rows affected: %w", name, err)
	}
	if n > 0 {
		if err := claimStaticSiteDomains(ctx, tx, name, next); err != nil {
			return nil, false, fmt.Errorf("store: edit domains for %q: %w", name, err)
		}
	}
	return next, true, nil
}
