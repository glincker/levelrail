package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// upgradeSafeStages are the only cleanup stages an upgrade may run. Volumes,
// containers and records hold data, so they are left to the janitor policy.
var upgradeSafeStages = map[string]bool{"images": true, "build_cache": true}

// previewFreeSpace prints what a cleanup would remove and returns exactly that set.
func previewFreeSpace(ctx context.Context, client *Client, plan apiclient.SelfUpgradePlan, out io.Writer) ([]apiclient.JanitorSelection, error) {
	// ref: 61581b9c6d44
	rep, err := client.RunJanitor(ctx, true, true)
	if err != nil {
		return nil, fmt.Errorf("preview cleanup: %w", err)
	}
	_, _ = fmt.Fprintf(out, "disk is short: %d MiB free, about %d MiB needed\n", plan.Disk.FreeBytes>>20, plan.Disk.RequiredBytes>>20)
	var selected []apiclient.JanitorSelection
	var total int64
	for _, s := range rep.Stages {
		if !upgradeSafeStages[s.Stage] {
			continue
		}
		var names []string
		for _, it := range s.Items {
			if it.Action != "would_remove" {
				continue
			}
			if len(selected) == 0 && len(names) == 0 {
				_, _ = fmt.Fprintln(out, "cleanup would remove:")
			}
			_, _ = fmt.Fprintf(termWriter(out), "  %s  %s  %s\n", s.Stage, it.Name, humanBytes(it.SizeBytes))
			names = append(names, it.Name)
			total += it.SizeBytes
		}
		if len(names) > 0 {
			selected = append(selected, apiclient.JanitorSelection{Stage: s.Stage, Names: names})
		}
	}
	if len(selected) == 0 {
		_, _ = fmt.Fprintln(out, "no unused images or build cache to remove")
		return nil, nil
	}
	_, _ = fmt.Fprintf(out, "up to %s in total; volumes and containers are not touched\n", humanBytes(total))
	return selected, nil
}

// freeSpaceForUpgrade removes the previewed items after confirmation and returns
// a fresh plan for the same target, or an error if there is still no room.
func freeSpaceForUpgrade(ctx context.Context, client *Client, plan apiclient.SelfUpgradePlan, opts upgradeApplyOptions, out, stderr io.Writer) (apiclient.SelfUpgradePlan, error) {
	selected, err := previewFreeSpace(ctx, client, plan, out)
	if err != nil {
		return plan, err
	}
	if len(selected) == 0 {
		return plan, fmt.Errorf("not upgraded: cleanup cannot free anything. Grow the disk or see `%s janitor status`", opts.prog)
	}
	if err := confirmAction(stdinSource, stderr, "Remove these and continue the upgrade", opts.yes, "--yes"); err != nil {
		return plan, err
	}
	rep, err := client.RunJanitorItems(ctx, selected)
	if err != nil {
		return plan, fmt.Errorf("not upgraded: cleanup: %w", err)
	}
	_, _ = fmt.Fprintf(out, "freed %s\n", humanBytes(rep.ReclaimedBytes))
	if rep.Error != "" {
		return plan, fmt.Errorf("not upgraded: cleanup failed: %s", rep.Error)
	}
	next, err := client.GetSelfUpgradePlan(ctx, plan.TargetVersion)
	if err != nil {
		return plan, fmt.Errorf("not upgraded: re-check upgrade plan: %w", err)
	}
	if !next.CanApply {
		return next, fmt.Errorf("not upgraded: %s. Run on the host: %s", next.CannotApplyWhy, next.Command)
	}
	// An unknown disk after cleanup is not proof of room.
	if !next.Disk.Known || !next.Disk.OK {
		return next, fmt.Errorf("not upgraded: still not enough free disk after cleanup (%d MiB free, about %d MiB needed). Grow the disk or see `%s janitor status`", next.Disk.FreeBytes>>20, next.Disk.RequiredBytes>>20, opts.prog)
	}
	return next, nil
}
