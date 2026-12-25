package backup

import (
	"context"
	"log/slog"

	"github.com/glincker/levelrail/internal/store"
)

const tombstoneSweepBatch = 50

// TombstoneStore remembers objects whose delete failed after their row was removed.
type TombstoneStore interface {
	AddBackupTombstone(ctx context.Context, targetID, objectKey, destination, reason string) error
	ListBackupTombstones(ctx context.Context, afterID int64, limit int) ([]store.BackupTombstone, error)
	ResolveBackupTombstone(ctx context.Context, id int64) error
	BumpBackupTombstone(ctx context.Context, id int64, reason string) error
}

// destinationID identifies the storage behind d, so a target that was changed since can be told apart.
func destinationID(d Destination) string {
	return store.BackupDestinationID(d.Endpoint, d.Region, d.Bucket)
}

// recordTombstone keeps an object whose delete failed; destination is "" when the delete was never sent.
func recordTombstone(ctx context.Context, ts TombstoneStore, log *slog.Logger, targetID, objectKey, destination string, cause error) {
	if ts == nil || objectKey == "" {
		return
	}
	if err := ts.AddBackupTombstone(ctx, targetID, objectKey, destination, cause.Error()); err != nil {
		log.Error("backup: could not record object tombstone, object may be orphaned",
			slog.String("target_id", targetID), slog.String("object_key", objectKey), slog.String("error", err.Error()))
	}
}

// sweepTombstones retries pending object deletes and clears the ones that succeed. A tombstone whose
// recorded storage is no longer the target's is left alone, and does not use up the batch; one without a
// record goes to the target as it is now. Each run continues after the last one and starts over at the end.
func (s *Scheduler) sweepTombstones(ctx context.Context) {
	if s.Tombstones == nil || s.Deleter == nil {
		return
	}
	destinations := make(map[string]Destination, 1)
	start := s.sweepAfter
	after, wrapped := start, start == 0
	for tried := 0; tried < tombstoneSweepBatch; {
		pending, err := s.Tombstones.ListBackupTombstones(ctx, after, tombstoneSweepBatch)
		if err != nil {
			s.log().Error("backup: list object tombstones failed", slog.String("error", err.Error()))
			return
		}
		for _, t := range pending {
			if tried == tombstoneSweepBatch || (wrapped && start > 0 && t.ID > start) {
				return
			}
			after, s.sweepAfter = t.ID, t.ID
			if s.sweepTombstone(ctx, t, destinations) {
				tried++
			}
		}
		if len(pending) == tombstoneSweepBatch {
			continue
		}
		if wrapped {
			return
		}
		after, wrapped = 0, true
	}
}

// sweepTombstone reports whether it retried t, false when the target now points at other storage.
func (s *Scheduler) sweepTombstone(ctx context.Context, t store.BackupTombstone, destinations map[string]Destination) bool {
	dest, ok := destinations[t.TargetID]
	if !ok {
		var err error
		if dest, err = s.Runner.ResolveDestination(ctx, t.TargetID); err != nil {
			_ = s.Tombstones.BumpBackupTombstone(ctx, t.ID, err.Error())
			return true
		}
		destinations[t.TargetID] = dest
	}
	if t.Destination != "" && destinationID(dest) != t.Destination {
		return false
	}
	if err := s.Deleter.Delete(ctx, dest, t.ObjectKey); err != nil {
		_ = s.Tombstones.BumpBackupTombstone(ctx, t.ID, err.Error())
		return true
	}
	if err := s.Tombstones.ResolveBackupTombstone(ctx, t.ID); err != nil {
		s.log().Error("backup: clear object tombstone failed", slog.Int64("id", t.ID), slog.String("error", err.Error()))
	}
	return true
}
