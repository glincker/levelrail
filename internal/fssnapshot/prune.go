package fssnapshot

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const replacedMarker = ".before-rollback-"

// PrunePlan is what a cleanup removes: old snapshots, and data a Btrfs rollback set aside.
type PrunePlan struct {
	Snapshots []string `json:"snapshots"`
	Replaced  []string `json:"replaced"`
}

// PlanPrune keeps the newest keep snapshots. It only ever names Levelrail's own.
func (t *Tool) PlanPrune(ctx context.Context, target Target, keep int) (PrunePlan, error) {
	// ref: f5039c0665d7
	plan := PrunePlan{Snapshots: []string{}, Replaced: []string{}}
	have, err := t.List(ctx, target)
	if err != nil {
		return plan, err
	}
	for _, s := range have[min(max(keep, 1), len(have)):] {
		plan.Snapshots = append(plan.Snapshots, s.Name)
	}
	if target.Kind != KindBtrfs {
		return plan, nil
	}
	entries, err := os.ReadDir(filepath.Dir(target.Path))
	if err != nil {
		return plan, fmt.Errorf("fssnapshot: list replaced data: %w", err)
	}
	for _, e := range entries {
		stamp, ok := strings.CutPrefix(e.Name(), filepath.Base(target.Path)+replacedMarker)
		if _, err := strconv.ParseInt(stamp, 10, 64); ok && err == nil && e.IsDir() {
			plan.Replaced = append(plan.Replaced, e.Name())
		}
	}
	slices.Sort(plan.Replaced)
	return plan, nil
}

// Prune removes exactly agreed, and refuses when the plan has changed since it was shown.
func (t *Tool) Prune(ctx context.Context, target Target, keep int, agreed PrunePlan) error {
	plan, err := t.PlanPrune(ctx, target, keep)
	if err != nil {
		return err
	}
	same := func(a, b []string) bool {
		return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
	}
	if !same(plan.Snapshots, agreed.Snapshots) || !same(plan.Replaced, agreed.Replaced) {
		return ErrChanged
	}
	var errs []error
	for _, name := range plan.Snapshots {
		argv := []string{"btrfs", "subvolume", "delete", filepath.Join(btrfsSnapshots(target), name)}
		if target.Kind == KindZFS {
			argv = []string{"zfs", "destroy", target.Dataset + "@" + name}
		}
		if _, err := t.run(ctx, argv...); err != nil {
			errs = append(errs, fmt.Errorf("fssnapshot: delete %s: %w", name, err))
		}
	}
	for _, dir := range plan.Replaced {
		if _, err := t.run(ctx, "btrfs", "subvolume", "delete", filepath.Join(filepath.Dir(target.Path), dir)); err != nil {
			errs = append(errs, fmt.Errorf("fssnapshot: delete %s: %w", dir, err))
		}
	}
	return errors.Join(errs...)
}
