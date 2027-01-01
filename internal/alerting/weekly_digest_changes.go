package alerting

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/glincker/levelrail/internal/platformreceipt"
)

const (
	// digestTroubledApps and digestChangesPerApp keep the since-healthy section short enough to read in a mail.
	digestTroubledApps  = 5
	digestChangesPerApp = 3
)

// AppChanges is what changed on one app since it was last healthy, newest last; More counts the older ones left out.
type AppChanges struct {
	App     string
	Changes []string
	More    int
}

// addDigestChanges fills the platform receipt and the changes on apps that had a failed deploy or a restart.
func addDigestChanges(ctx context.Context, f *WeeklyFacts, src WeeklySources, troubled []string, logger *slog.Logger) {
	// ref: f092d031127b
	if src.Receipt != nil {
		r, err := src.Receipt(ctx, f.Since, f.Until)
		if err != nil {
			logger.Warn("weekly digest: read platform receipt failed", slog.String("error", err.Error()))
		} else {
			f.Receipt = &r
		}
	}
	if src.SinceHealthy == nil {
		return
	}
	for _, name := range troubled {
		if len(f.Changed) == digestTroubledApps {
			break
		}
		res, err := src.SinceHealthy(ctx, name)
		if err != nil {
			logger.Warn("weekly digest: read since healthy failed", slog.String("app", name), slog.String("error", err.Error()))
			continue
		}
		if len(res.Entries) == 0 {
			continue
		}
		c := AppChanges{App: name, More: max(len(res.Entries)-digestChangesPerApp, 0)}
		for _, e := range res.Entries[c.More:] {
			title := e.Title
			if e.Count > 1 {
				title += fmt.Sprintf(" (%d times)", e.Count)
			}
			c.Changes = append(c.Changes, RedactDeliveryError(title))
		}
		f.Changed = append(f.Changed, c)
	}
}

// receiptLine is empty when the platform did nothing it measured.
func receiptLine(r *platformreceipt.Receipt) string {
	if r == nil {
		return ""
	}
	var parts []string
	add := func(status platformreceipt.Status, n int, label string) {
		if status == platformreceipt.NotMeasured || n == 0 {
			return
		}
		part := fmt.Sprintf("%d %s", n, label)
		if status == platformreceipt.AtLeast {
			part = "at least " + part
		}
		parts = append(parts, part)
	}
	add(r.IdleSleep.Status, r.IdleSleep.Sleeps, "idle sleeps")
	add(r.IdleSleep.Status, int(r.IdleSleep.AsleepSeconds/3600), "hours asleep")
	add(r.Wakes.Status, r.Wakes.Wakes, "wakes")
	add(r.Wakes.Status, r.Wakes.Failed, "failed wakes")
	add(r.UnhealthyRestarts.Status, r.UnhealthyRestarts.N, "unhealthy restarts")
	add(r.StoppedRestarts.Status, r.StoppedRestarts.N, "restarts of stopped containers")
	add(r.AutoRollbacks.Status, r.AutoRollbacks.N, "automatic rollbacks")
	add(r.RestoreProvenBackups.Status, r.RestoreProvenBackups.N, "backups proven by restore")
	if len(parts) == 0 {
		return ""
	}
	return "Done by the platform: " + strings.Join(parts, ", ")
}

func changeLines(changed []AppChanges) []string {
	out := make([]string, 0, len(changed))
	for _, c := range changed {
		line := "Changed since healthy, " + c.App + ": " + strings.Join(c.Changes, "; ")
		if c.More > 0 {
			line += fmt.Sprintf(" (%d earlier not shown)", c.More)
		}
		out = append(out, line)
	}
	return out
}
