package api

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/glincker/levelrail/internal/store"
)

// backupContentResource is one logical database inside a backup. Login names and hashes are never returned.
type backupContentResource struct {
	Database string `json:"database"`
	Main     bool   `json:"main"`
	Bytes    int64  `json:"bytes"`
	Logins   int    `json:"logins"`
	Checksum string `json:"checksum_sha256,omitempty"`
}

// backupContentsStore is optional on the history store, so test fakes need not implement it.
type backupContentsStore interface {
	BackupContents(ctx context.Context, ids []string) (map[string][]store.BackupDatabaseContent, error)
}

// attachBackupContents fills Contents; a read failure leaves it empty rather than failing the list.
func (rt *Router) attachBackupContents(ctx context.Context, out []backupHistoryResource) {
	// ref: 37753e4c0247
	cs, ok := rt.backupHistory.(backupContentsStore)
	if !ok || len(out) == 0 {
		return
	}
	ids := make([]string, len(out))
	for i := range out {
		ids[i] = out[i].ID
	}
	contents, err := cs.BackupContents(ctx, ids)
	if err != nil {
		rt.logger.Warn("api: read backup contents failed", slog.String("error", err.Error()))
		return
	}
	for i := range out {
		for _, c := range contents[out[i].ID] {
			out[i].Contents = append(out[i].Contents, backupContentResource{Database: c.Database, Main: c.Main, Bytes: c.Bytes, Logins: c.Logins, Checksum: c.Checksum})
		}
	}
}

// restoreSelection checks a chosen database list against what the backup holds.
// It returns a message for the caller when the choice cannot be honored.
func (rt *Router) restoreSelection(ctx context.Context, backupID string, chosen []string) (refusal string, err error) {
	if len(chosen) == 0 {
		return "", nil
	}
	cs, ok := rt.backupHistory.(backupContentsStore)
	if !ok {
		return "this server cannot choose databases from a backup", nil
	}
	contents, err := cs.BackupContents(ctx, []string{backupID})
	if err != nil {
		return "", fmt.Errorf("read backup contents: %w", err)
	}
	held := contents[backupID]
	if len(held) == 0 {
		return "this backup holds only the main database, restore it without choosing databases", nil
	}
	for _, name := range chosen {
		if !slices.ContainsFunc(held, func(c store.BackupDatabaseContent) bool { return c.Database == name }) {
			return fmt.Sprintf("backup %q does not hold a database called %q", backupID, name), nil
		}
	}
	return "", nil
}
