package store

import (
	"context"
	"fmt"
)

// Asset record owner kinds.
const (
	AssetServer = "server"
	AssetDevice = "device"
)

// AssetRecord is what the operator wrote down about one server or device.
type AssetRecord struct {
	Kind          string
	ID            string
	Serial        string
	PurchasedOn   string
	WarrantyUntil string
	Rack          string
	Owner         string
	Cost          string
	UpdatedAt     string
}

// Empty reports whether nothing is recorded.
func (a AssetRecord) Empty() bool {
	// ref: 95f4c91c4a1a
	return a.Serial == "" && a.PurchasedOn == "" && a.WarrantyUntil == "" && a.Rack == "" && a.Owner == "" && a.Cost == ""
}

// SaveAssetRecords writes all records or none. An empty record removes the stored one.
func (db *DB) SaveAssetRecords(ctx context.Context, records []AssetRecord) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: save asset records: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, a := range records {
		if a.Empty() {
			_, err = tx.ExecContext(ctx, `DELETE FROM asset_records WHERE kind = ? AND id = ?`, a.Kind, a.ID)
		} else {
			_, err = tx.ExecContext(ctx, `INSERT INTO asset_records (kind, id, serial, purchased_on, warranty_until, rack, owner, cost, updated_at)
				VALUES (?,?,?,?,?,?,?,?,?)
				ON CONFLICT(kind, id) DO UPDATE SET serial = excluded.serial, purchased_on = excluded.purchased_on,
					warranty_until = excluded.warranty_until, rack = excluded.rack, owner = excluded.owner,
					cost = excluded.cost, updated_at = excluded.updated_at`,
				a.Kind, a.ID, a.Serial, a.PurchasedOn, a.WarrantyUntil, a.Rack, a.Owner, a.Cost, a.UpdatedAt)
		}
		if err != nil {
			return fmt.Errorf("store: save asset record %s %q: %w", a.Kind, a.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: save asset records: %w", err)
	}
	return nil
}

// ListAssetRecords returns every record.
func (db *DB) ListAssetRecords(ctx context.Context) ([]AssetRecord, error) {
	rows, err := db.QueryContext(ctx, `SELECT kind, id, serial, purchased_on, warranty_until, rack, owner, cost, updated_at FROM asset_records ORDER BY kind, id`)
	if err != nil {
		return nil, fmt.Errorf("store: list asset records: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []AssetRecord
	for rows.Next() {
		var a AssetRecord
		if err := rows.Scan(&a.Kind, &a.ID, &a.Serial, &a.PurchasedOn, &a.WarrantyUntil, &a.Rack, &a.Owner, &a.Cost, &a.UpdatedAt); err != nil {
			return nil, fmt.Errorf("store: scan asset record: %w", err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate asset records: %w", err)
	}
	return out, nil
}
