package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/mailbackup"
	"github.com/glincker/levelrail/internal/mailbackup/moxrun"
	"github.com/glincker/levelrail/internal/mailstorage"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

const (
	mailScheduleDefaultCron    = "0 3 * * *"
	mailScheduleDefaultKeep    = 7
	mailScheduleDefaultMaxKeep = 365
	mailScheduleInterrupted    = "interrupted"
)

// mailBackupScheduleStore is satisfied by *store.DB.
type mailBackupScheduleStore interface {
	GetMailBackupSchedule(ctx context.Context, app string) (store.MailBackupSchedule, bool, error)
	ListEnabledMailBackupSchedules(ctx context.Context) ([]store.MailBackupSchedule, error)
	SaveMailBackupSchedule(ctx context.Context, s store.MailBackupSchedule, now time.Time) error
	ClaimMailBackupRun(ctx context.Context, app, anchor string, now time.Time) (bool, error)
	ReleaseMailBackupRun(ctx context.Context, prev store.MailBackupSchedule, claimedAt time.Time) error
	FinishMailBackupRun(ctx context.Context, app, status, message string) error
	DisableMailBackupSchedule(ctx context.Context, app, reason string) error
}

type mailBackupScheduleRequest struct {
	App     string `json:"app"`
	Enabled bool   `json:"enabled"`
	Cron    string `json:"cron"`
	Keep    int    `json:"keep"`
}

type mailBackupScheduleResponse struct {
	App        string `json:"app"`
	Enabled    bool   `json:"enabled"`
	Cron       string `json:"cron"`
	Keep       int    `json:"keep"`
	MaxKeep    int    `json:"max_keep"`
	NextRunAt  string `json:"next_run_at,omitempty"`
	LastRunAt  string `json:"last_run_at,omitempty"`
	LastStatus string `json:"last_status,omitempty"`
	LastError  string `json:"last_error,omitempty"`
}

func mailScheduleMaxKeep() int {
	// ref: 69084f719c24
	if n, err := strconv.Atoi(os.Getenv("APP_MAIL_BACKUP_SCHEDULE_MAX_KEEP")); err == nil && n > 0 {
		return n
	}
	return mailScheduleDefaultMaxKeep
}

func (rt *Router) mailScheduleResource(cfg *mailBackupConfig, s store.MailBackupSchedule, now time.Time) mailBackupScheduleResponse {
	out := mailBackupScheduleResponse{
		App: s.App, Enabled: s.Enabled, Cron: s.Cron, Keep: s.Keep, MaxKeep: mailScheduleMaxKeep(),
		LastRunAt: s.LastRunAt, LastStatus: s.LastStatus, LastError: s.LastError,
	}
	// A running row without a running job was cut off by a restart.
	if s.LastStatus == store.MailBackupRunRunning {
		if j := cfg.current(s.App); j == nil || j.State != mailJobRunning {
			out.LastStatus = mailScheduleInterrupted
		}
	}
	if next, ok := mailScheduleNext(s); s.Enabled && ok {
		if next.Before(now) {
			next = now
		}
		out.NextRunAt = next.UTC().Format(time.RFC3339)
	}
	return out
}

func mailScheduleNext(s store.MailBackupSchedule) (time.Time, bool) {
	sched, err := cronexpr.Parse(s.Cron)
	if err != nil {
		return time.Time{}, false
	}
	anchor, err := time.Parse(time.RFC3339Nano, s.AnchorAt)
	if err != nil {
		return time.Time{}, false
	}
	next := sched.Next(anchor.UTC())
	return next, !next.IsZero()
}

func (rt *Router) mailScheduleStore() (mailBackupScheduleStore, bool) {
	st, ok := rt.apps.(mailBackupScheduleStore)
	return st, ok
}

// handleGetMailBackupSchedule returns the mail backup schedule and its next run.
func (rt *Router) handleGetMailBackupSchedule(w http.ResponseWriter, r *http.Request) {
	cfg, t, ok := rt.mailBackupSetupOrHeld(w, r, r.URL.Query().Get("app"))
	if !ok {
		return
	}
	st, ok := rt.mailScheduleStore()
	if !ok {
		writeError(w, http.StatusNotImplemented, "mail backup schedules are not configured on this control plane")
		return
	}
	s, found, err := st.GetMailBackupSchedule(r.Context(), t.svc.Name)
	if err != nil {
		rt.internalError(w, "api: mail backup schedule: read", err)
		return
	}
	if !found {
		s = store.MailBackupSchedule{App: t.svc.Name, Cron: mailScheduleDefaultCron, Keep: mailScheduleDefaultKeep}
	}
	writeJSON(w, http.StatusOK, rt.mailScheduleResource(cfg, s, time.Now()))
}

// handlePutMailBackupSchedule saves the mail backup schedule.
func (rt *Router) handlePutMailBackupSchedule(w http.ResponseWriter, r *http.Request) {
	var req mailBackupScheduleRequest
	if err := decodeJSONBodyLimit(r, &req, 1<<12); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	cfg, t, ok := rt.mailBackupSetup(w, r, req.App, false)
	if !ok {
		return
	}
	st, ok := rt.mailScheduleStore()
	if !ok {
		writeError(w, http.StatusNotImplemented, "mail backup schedules are not configured on this control plane")
		return
	}
	now := time.Now()
	cron := strings.TrimSpace(req.Cron)
	if err := cronexpr.Validate(cron, time.UTC, now); err != nil {
		writeError(w, http.StatusBadRequest, "cron: "+err.Error())
		return
	}
	if limit := mailScheduleMaxKeep(); req.Keep < 1 || req.Keep > limit {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("keep must be from 1 to %d", limit))
		return
	}
	if req.Enabled && len(cfg.recipients) == 0 {
		writeError(w, http.StatusConflict, "mail backups are always encrypted, but the instance backup encryption key is off (APP_BACKUP_ENCRYPTION)")
		return
	}
	s := store.MailBackupSchedule{App: t.svc.Name, Enabled: req.Enabled, Cron: cron, Keep: req.Keep}
	if err := st.SaveMailBackupSchedule(r.Context(), s, now); err != nil {
		rt.internalError(w, "api: mail backup schedule: save", err)
		return
	}
	saved, _, err := st.GetMailBackupSchedule(r.Context(), t.svc.Name)
	if err != nil {
		rt.internalError(w, "api: mail backup schedule: read saved", err)
		return
	}
	writeJSON(w, http.StatusOK, rt.mailScheduleResource(cfg, saved, now))
}

// RunMailBackupScheduler takes the scheduled mail backups until ctx ends. It returns at once.
func (rt *Router) RunMailBackupScheduler(ctx context.Context) {
	interval := envMinutes("APP_MAIL_BACKUP_SCHEDULE_TICK_MINUTES", 1)
	footprint.Schedule(ctx, "mail backup scheduler", interval, rt.logger, func(ctx context.Context) error {
		return rt.runDueMailBackups(ctx, time.Now())
	})
}

// runDueMailBackups runs due schedules one after another. A missed point is
// claimed once, however many cron times passed while the server was down.
func (rt *Router) runDueMailBackups(ctx context.Context, now time.Time) error {
	cfg := rt.mail.backup
	st, ok := rt.mailScheduleStore()
	if !ok || cfg == nil || rt.mail.demo != nil || !featureOn(experimental.Mail) {
		return nil
	}
	list, err := st.ListEnabledMailBackupSchedules(ctx)
	if err != nil || len(list) == 0 {
		return err
	}
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return fmt.Errorf("mail backup scheduler: list services: %w", err)
	}
	byName := make(map[string]store.DesiredService, len(svcs))
	for _, s := range svcs {
		byName[s.Name] = s
	}
	for _, s := range list {
		svc, found := byName[s.App]
		if !found {
			// A later app reusing the name must not inherit the schedule and prune older backups.
			if err := st.DisableMailBackupSchedule(ctx, s.App, "the mail app was removed"); err != nil {
				return err
			}
			continue
		}
		next, ok := mailScheduleNext(s)
		if !ok || next.After(now) || !mailstorage.ValidServiceID(svc.Name) || !rt.isInstanceMailApp(ctx, svc) {
			continue
		}
		if err := rt.runScheduledMailBackup(ctx, st, cfg, svc, s, now); err != nil {
			rt.logger.Warn("api: scheduled mail backup", slog.String("app", s.App), slog.String("error", err.Error()))
		}
	}
	return nil
}

func (rt *Router) runScheduledMailBackup(ctx context.Context, st mailBackupScheduleStore, cfg *mailBackupConfig, svc store.DesiredService, s store.MailBackupSchedule, now time.Time) error {
	// A restore or manual run keeps this point due for a later tick.
	if j := cfg.current(svc.Name); (j != nil && j.State == mailJobRunning) || strings.HasPrefix(svc.MaintenanceHold, mailRestoreHoldPrefix) {
		return nil
	}
	claimed, err := st.ClaimMailBackupRun(ctx, s.App, s.AnchorAt, now)
	if err != nil || !claimed {
		return err
	}
	job, started := cfg.start(svc.Name, "backup", "")
	if !started {
		return st.ReleaseMailBackupRun(ctx, s, now)
	}
	runErr := func() error {
		if len(cfg.recipients) == 0 {
			return fmt.Errorf("the instance backup encryption key is off")
		}
		t, _, msg := rt.mailBackupEngine(ctx, svc)
		if msg != "" {
			return fmt.Errorf("%s", msg)
		}
		sink, err := cfg.sink(svc.Name)
		if err != nil {
			return err
		}
		return rt.runMailBackup(ctx, cfg, t, sink, job.ID, s.Keep)
	}()
	status, message := store.MailBackupRunSucceeded, ""
	if runErr != nil {
		status, message = store.MailBackupRunFailed, runErr.Error()
	}
	// Early exits leave the job running; a finished, succeeded job with an error means only pruning failed.
	if j := cfg.current(svc.Name); j != nil && j.ID == job.ID {
		switch j.State {
		case mailJobRunning:
			cfg.finish(svc.Name, "", runErr)
		case mailJobSucceeded:
			status = store.MailBackupRunSucceeded
		}
	}
	return st.FinishMailBackupRun(context.WithoutCancel(ctx), s.App, status, message)
}

// pruneMailBackupsToKeep removes backups older than the newest keep good ones.
// Good means verified with its archive present, so the last good one always stays.
// newID is the backup just made; CreatedAt order (clock changes) never gets it deleted.
func pruneMailBackupsToKeep(ctx context.Context, sink mailbackup.Sink, keep int, newID string) error {
	ms, err := mailbackup.List(ctx, sink)
	if err != nil {
		return err
	}
	good := 0
	for _, m := range ms {
		if !moxrun.ValidID(m.ID) {
			continue
		}
		archive := "mail-" + m.ID + ".tar.zst.age"
		if good < max(keep, 1) {
			if m.Verified {
				if rc, err := sink.Open(ctx, archive); err == nil {
					_ = rc.Close()
					good++
				}
			}
			continue
		}
		if m.ID == newID {
			continue
		}
		if err := sink.Delete(ctx, archive); err != nil {
			return err
		}
		if err := sink.Delete(ctx, mailbackup.ManifestName(m.ID)); err != nil {
			return err
		}
	}
	return nil
}
