package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	envRestoreWaitTimeout  = "LEVELRAIL_RESTORE_WAIT_TIMEOUT"
	envRestorePollInterval = "LEVELRAIL_RESTORE_POLL_INTERVAL"

	restoreItemStarted = "started"
	restoreItemFailed  = "failed"
	restoreItemDone    = "done"
)

// waitRestoreItems follows each started item in its restore history, rewriting
// its status in place. A row that is not written yet counts as still running.
func waitRestoreItems(ctx context.Context, client *Client, app string, items []apiclient.AppRestoreToNodeItem, interval, timeout time.Duration, progress io.Writer) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	guard := newPollGuard()
	for {
		running, dropped := 0, false
		for i := range items {
			it := &items[i]
			if it.Status != restoreItemStarted {
				continue
			}
			status, reason, err := restoreOutcome(ctx, client, app, *it)
			if err != nil && ctx.Err() == nil {
				if stop := guard.failed(err); stop != nil {
					return exitOK, stop
				}
				dropped = true
			}
			if status == "" {
				running++
				continue
			}
			it.Status, it.Reason = status, reason
			_, _ = fmt.Fprintf(progress, "%s %s: %s\n", it.Kind, it.Source, status)
		}
		if running == 0 {
			break
		}
		if !dropped {
			guard.ok()
		}
		select {
		case <-ctx.Done():
			_, _ = fmt.Fprintf(progress, "still restoring %d item(s) after %s; they continue on the server\n", running, timeout)
			return exitDeployTimeout, nil
		case <-time.After(interval):
		}
	}
	for _, it := range items {
		if it.Status == restoreItemFailed {
			return exitDeployFailed, nil
		}
	}
	return exitOK, nil
}

// restoreOutcome returns an empty status while the item is still running.
func restoreOutcome(ctx context.Context, client *Client, app string, it apiclient.AppRestoreToNodeItem) (status, reason string, err error) {
	var recorded, failure string
	switch it.Kind {
	case "database":
		rows, err := client.ListCloneRestores(ctx, it.Source)
		if err != nil {
			return "", "", err
		}
		for _, r := range rows {
			if r.ID == it.ID {
				recorded, failure = r.Status, r.Error
				break
			}
		}
	default:
		rows, err := client.ListVolumeCloneRestores(ctx, app, it.Source)
		if err != nil {
			return "", "", err
		}
		for _, r := range rows {
			if r.ID == it.ID {
				recorded, failure = r.Status, r.Error
				break
			}
		}
	}
	switch recorded {
	case "succeeded":
		return restoreItemDone, "", nil
	case restoreItemFailed:
		return restoreItemFailed, failure, nil
	}
	return "", "", nil
}
