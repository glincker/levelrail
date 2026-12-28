package hostpatch

import (
	"context"
	"fmt"
)

// SafetyTarget is one database to back up before a patch run.
type SafetyTarget struct {
	Name, Engine string
	// Skip says why nothing is backed up, empty when it must be.
	Skip string
	// HasTarget is false when the database has nowhere to be backed up to.
	HasTarget bool
}

// SafetyBackup backs every target up in turn and stops at the first one that
// cannot be, so a patch never starts without a fresh copy.
func SafetyBackup(ctx context.Context, targets []SafetyTarget, backup func(context.Context, string) error) error {
	// ref: 20cdb1ce0d0b
	for _, t := range targets {
		if t.Skip != "" {
			continue
		}
		if !t.HasTarget {
			return fmt.Errorf("database %s has no backup target", t.Name)
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("safety backup stopped before %s: %w", t.Name, err)
		}
		if err := backup(ctx, t.Name); err != nil {
			return fmt.Errorf("back up %s: %w", t.Name, err)
		}
	}
	return nil
}
