package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/platformreceipt"
	"github.com/glincker/levelrail/internal/store"
)

const (
	receiptDefaultDays = 7
	receiptMaxDays     = 30
	receiptEventLimit  = 500
	receiptSleepLimit  = 1000
	receiptDrillLimit  = 1000
	// receiptSleepKept mirrors the store's default per-resource sleep history bound.
	receiptSleepKept = 500
)

type receiptDatabaseSleep interface {
	GetDatabaseSleep(ctx context.Context, name string) (store.DatabaseSleep, error)
	ListDatabaseSleepEvents(ctx context.Context, name string, since time.Time, limit int) ([]store.SleepEvent, error)
}

type receiptCount struct {
	Status string `json:"status"`
	Count  int    `json:"count"`
}

type receiptIdleSleep struct {
	Status          string   `json:"status"`
	Sleeps          int      `json:"sleeps"`
	AsleepSeconds   int64    `json:"asleep_seconds"`
	MeasuredSeconds int64    `json:"measured_seconds"`
	MemoryGiBHours  *float64 `json:"memory_gib_hours"`
}

type receiptWakes struct {
	Status string `json:"status"`
	Wakes  int    `json:"wakes"`
	Failed int    `json:"failed"`
	Timed  int    `json:"timed"`
	P50Ms  *int64 `json:"p50_ms"`
	P95Ms  *int64 `json:"p95_ms"`
}

type platformReceiptResource struct {
	From                 time.Time        `json:"from"`
	To                   time.Time        `json:"to"`
	IdleSleep            receiptIdleSleep `json:"idle_sleep"`
	UnhealthyRestarts    receiptCount     `json:"unhealthy_restarts"`
	StoppedRestarts      receiptCount     `json:"stopped_restarts"`
	AutoRollbacks        receiptCount     `json:"auto_rollbacks"`
	RestoreProvenBackups receiptCount     `json:"restore_proven_backups"`
	Wakes                receiptWakes     `json:"wakes"`
	RequestsServedOnWake receiptCount     `json:"requests_served_on_wake"`
}

func toReceiptCount(c platformreceipt.Count) receiptCount {
	// ref: a1d33b05f1c2
	return receiptCount{Status: string(c.Status), Count: c.N}
}

func toPlatformReceiptResource(r platformreceipt.Receipt) platformReceiptResource {
	s, w := r.IdleSleep, r.Wakes
	out := platformReceiptResource{
		From: r.From, To: r.To,
		IdleSleep:            receiptIdleSleep{Status: string(s.Status), Sleeps: s.Sleeps, AsleepSeconds: s.AsleepSeconds, MeasuredSeconds: s.MeasuredSeconds},
		UnhealthyRestarts:    toReceiptCount(r.UnhealthyRestarts),
		StoppedRestarts:      toReceiptCount(r.StoppedRestarts),
		AutoRollbacks:        toReceiptCount(r.AutoRollbacks),
		RestoreProvenBackups: toReceiptCount(r.RestoreProvenBackups),
		Wakes:                receiptWakes{Status: string(w.Status), Wakes: w.Wakes, Failed: w.Failed, Timed: w.Timed, P50Ms: w.P50Ms, P95Ms: w.P95Ms},
		RequestsServedOnWake: toReceiptCount(r.RequestsServedOnWake),
	}
	if s.MemoryByteSeconds != nil {
		v := *s.MemoryByteSeconds / bytesPerGiB / secondsPerHour
		out.IdleSleep.MemoryGiBHours = &v
	}
	return out
}

// handleGetPlatformReceipt handles GET /api/v1/platform-receipt?days=, over
// only the apps and databases the caller can read.
func (rt *Router) handleGetPlatformReceipt(w http.ResponseWriter, r *http.Request) {
	days := receiptDefaultDays
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > receiptMaxDays {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("days must be between 1 and %d", receiptMaxDays))
			return
		}
		days = n
	}
	now := time.Now().UTC()
	in := platformreceipt.Input{From: now.AddDate(0, 0, -days), To: now}
	canReadApp, _, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: platform receipt: resolve caller", err)
		return
	}
	canSeeDatabase, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: platform receipt: resolve caller", err)
		return
	}
	allowed, err := rt.authorizeRefPredicate(r, AbilityRead)
	if err != nil {
		rt.internalError(w, "api: platform receipt: authorize", err)
		return
	}
	ctx := r.Context()
	if err := rt.loadReceiptApps(ctx, canReadApp, &in); err != nil {
		rt.internalError(w, "api: platform receipt: apps", err)
		return
	}
	if err := rt.loadReceiptDatabases(ctx, canSeeDatabase, &in); err != nil {
		rt.internalError(w, "api: platform receipt: databases", err)
		return
	}
	if err := rt.loadReceiptDrills(ctx, func(d store.BackupDrill) (bool, error) {
		if d.DatabaseName != "" {
			return allowed(databaseRef(d.DatabaseName))
		}
		return allowed(appRef(d.ServiceName))
	}, &in); err != nil {
		rt.internalError(w, "api: platform receipt: drills", err)
		return
	}
	writeJSON(w, http.StatusOK, toPlatformReceiptResource(platformreceipt.Compute(in)))
}

// addReceiptSleep marks the source incomplete when a history hit its bound.
func addReceiptSleep(in *platformreceipt.Input, rows []store.SleepEvent) {
	kept := receiptSleepKept
	if n, err := strconv.Atoi(os.Getenv(store.EnvSleepEventsKeep)); err == nil && n > 0 {
		kept = n
	}
	in.Sleep.Rows = append(in.Sleep.Rows, rows...)
	if len(rows) == 0 || len(rows) < min(kept, receiptSleepLimit) {
		return
	}
	// Rows are newest first.
	if oldest := rows[len(rows)-1].At; oldest.After(in.Sleep.CompleteFrom) {
		in.Sleep.CompleteFrom = oldest
	}
}

func (rt *Router) loadReceiptApps(ctx context.Context, canRead func(string) bool, in *platformreceipt.Input) error {
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return fmt.Errorf("list apps: %w", err)
	}
	sleeps, events := rt.sleepEvents(), rt.appEvents()
	in.Sleep.Read = sleeps != nil
	in.Events.Read = events != nil
	in.Attempts.Read = rt.deployAttempts != nil
	if sleeps != nil {
		rows, err := rt.appSleep.ListAppSleep(ctx)
		if err != nil {
			return fmt.Errorf("list sleep settings: %w", err)
		}
		for _, a := range rows {
			if a.Sleeping && canRead(a.ServiceName) {
				in.Asleep = append(in.Asleep, platformreceipt.Resource{Kind: store.SleepResourceApp, Name: a.ServiceName})
			}
		}
	}
	for _, svc := range svcs {
		if !canRead(svc.Name) {
			continue
		}
		if sleeps != nil {
			rows, err := sleeps.ListSleepEvents(ctx, svc.Name, time.Time{}, receiptSleepLimit)
			if err != nil {
				return fmt.Errorf("list sleep events of %q: %w", svc.Name, err)
			}
			addReceiptSleep(in, rows)
		}
		if events != nil {
			rows, err := events.ListAppEvents(ctx, svc.Name, nil, in.From, []string{store.AppEventSelfHeal}, receiptEventLimit)
			if err != nil {
				return fmt.Errorf("list events of %q: %w", svc.Name, err)
			}
			in.Events.Rows = append(in.Events.Rows, rows...)
			if len(rows) == receiptEventLimit && rows[len(rows)-1].CreatedAt.After(in.Events.CompleteFrom) {
				in.Events.CompleteFrom = rows[len(rows)-1].CreatedAt
			}
		}
		if rt.deployAttempts != nil {
			rows, err := rt.deployAttempts.ListDeployAttempts(ctx, svc.Name)
			if err != nil {
				return fmt.Errorf("list deploys of %q: %w", svc.Name, err)
			}
			in.Attempts.Rows = append(in.Attempts.Rows, rows...)
		}
	}
	return nil
}

func (rt *Router) loadReceiptDatabases(ctx context.Context, canSee func(string) bool, in *platformreceipt.Input) error {
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return fmt.Errorf("list databases: %w", err)
	}
	sleeps, hasSleep := rt.databases.(receiptDatabaseSleep)
	verify, hasVerify := rt.restoreHistory.(RestoreVerificationStore)
	in.Restores.Read = rt.restoreHistory != nil
	in.Verifications.Read = hasVerify
	for _, d := range dbs {
		if !canSee(d.Name) {
			continue
		}
		if !hasSleep {
			in.Sleep.Read = false
		} else {
			state, err := sleeps.GetDatabaseSleep(ctx, d.Name)
			if err != nil {
				return fmt.Errorf("sleep state of %q: %w", d.Name, err)
			}
			if state.Sleeping {
				in.Asleep = append(in.Asleep, platformreceipt.Resource{Kind: store.SleepResourceDatabase, Name: d.Name})
			}
			rows, err := sleeps.ListDatabaseSleepEvents(ctx, d.Name, time.Time{}, receiptSleepLimit)
			if err != nil {
				return fmt.Errorf("list sleep events of %q: %w", d.Name, err)
			}
			addReceiptSleep(in, rows)
		}
		if rt.restoreHistory == nil {
			continue
		}
		history, err := rt.restoreHistory.ListRestoreHistory(ctx, d.Name)
		if err != nil {
			return fmt.Errorf("list restores of %q: %w", d.Name, err)
		}
		in.Restores.Rows = append(in.Restores.Rows, history...)
		if !hasVerify {
			continue
		}
		for _, h := range history {
			finished, err := time.Parse(time.RFC3339, h.FinishedAt)
			if err != nil || finished.Before(in.From) || h.Status != store.BackupStatusSucceeded {
				continue
			}
			v, err := verify.GetRestoreVerification(ctx, d.Name, h.ID)
			if errors.Is(err, store.ErrRestoreVerificationNotFound) {
				continue
			}
			if err != nil {
				return fmt.Errorf("verification of restore %q: %w", h.ID, err)
			}
			in.Verifications.Rows = append(in.Verifications.Rows, v)
		}
	}
	return nil
}

func (rt *Router) loadReceiptDrills(ctx context.Context, allowed func(store.BackupDrill) (bool, error), in *platformreceipt.Input) error {
	if rt.backupProtectionStore == nil {
		return nil
	}
	drills, err := rt.backupProtectionStore.ListBackupDrills(ctx, "", "", "", receiptDrillLimit)
	if err != nil {
		return fmt.Errorf("list drills: %w", err)
	}
	in.Drills.Read = true
	if len(drills) == receiptDrillLimit {
		// An unparsable time leaves the figure marked incomplete up to now.
		oldest, err := time.Parse(time.RFC3339, drills[len(drills)-1].StartedAt)
		if err != nil {
			oldest = in.To
		}
		in.Drills.CompleteFrom = oldest
	}
	for _, d := range drills {
		ok, err := allowed(d)
		if err != nil {
			return fmt.Errorf("authorize drill %q: %w", d.ID, err)
		}
		if ok {
			in.Drills.Rows = append(in.Drills.Rows, d)
		}
	}
	return nil
}
