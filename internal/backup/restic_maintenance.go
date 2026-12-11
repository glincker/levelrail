package backup

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// RepositoryCheckStore remembers when each incremental repository was last maintained.
type RepositoryCheckStore interface {
	ListIncrementalRepositoryTargets(ctx context.Context) ([]string, error)
	GetRepositoryCheck(ctx context.Context, targetID string) (store.RepositoryCheck, error)
	SaveRepositoryCheck(ctx context.Context, c store.RepositoryCheck) error
}

// RepositoryMaintainer prunes a repository and reads back one slice of its data.
type RepositoryMaintainer interface {
	Maintain(ctx context.Context, d Destination, subset, total int) error
}

// RepositoryMaintenance runs the periodic prune and check, one repository per call.
type RepositoryMaintenance struct {
	Store    RepositoryCheckStore
	Repo     RepositoryMaintainer
	Resolve  func(ctx context.Context, targetID string) (Destination, error)
	Interval func(ctx context.Context) time.Duration
	// Subsets is how many runs it takes to read the whole repository.
	Subsets func(ctx context.Context) int
	Logger  *slog.Logger
}

// Run maintains the first repository that is due. A failure is recorded and retried next interval.
func (m *RepositoryMaintenance) Run(ctx context.Context, now time.Time) error {
	// ref: 0880df16364c
	interval := m.Interval(ctx)
	if interval <= 0 {
		return nil
	}
	targets, err := m.Store.ListIncrementalRepositoryTargets(ctx)
	if err != nil {
		return err
	}
	for _, id := range targets {
		last, err := m.Store.GetRepositoryCheck(ctx, id)
		if err != nil {
			return err
		}
		if now.Sub(last.LastRunAt) < interval {
			continue
		}
		total := max(m.Subsets(ctx), 1)
		next := store.RepositoryCheck{TargetID: id, LastRunAt: now, Subset: last.Subset%total + 1}
		dest, err := m.Resolve(ctx, id)
		if err == nil {
			err = m.Repo.Maintain(ctx, dest, next.Subset, total)
		}
		if err != nil {
			// The same slice is read again, so a failure cannot rotate out of sight.
			next.Subset, next.LastError = last.Subset, err.Error()
			if m.Logger != nil {
				m.Logger.Error("backup: repository check failed", slog.String("target_id", id), slog.String("error", err.Error()))
			}
		}
		if serr := m.Store.SaveRepositoryCheck(ctx, next); serr != nil {
			return fmt.Errorf("backup: record repository check: %w", serr)
		}
		return nil
	}
	return nil
}

// Maintain removes unreferenced data, then reads subset of total of what is stored.
func (s *Restic) Maintain(ctx context.Context, d Destination, subset, total int) error {
	sess, err := s.open(ctx, nil, d, "")
	if err != nil {
		return err
	}
	defer sess.close()
	if _, err := sess.run(ctx, "unlock"); err != nil {
		return err
	}
	if _, err := sess.run(ctx, "prune"); err != nil {
		return fmt.Errorf("prune: %w", err)
	}
	if _, err := sess.run(ctx, "check", "--read-data-subset="+strconv.Itoa(subset)+"/"+strconv.Itoa(total)); err != nil {
		return fmt.Errorf("check: %w", err)
	}
	return nil
}
