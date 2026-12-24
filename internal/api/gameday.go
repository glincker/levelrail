package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/gameday"
	"github.com/glincker/levelrail/internal/lognorm"
	"github.com/glincker/levelrail/internal/rehydrate"
	"github.com/glincker/levelrail/internal/store"
)

const (
	gameDayTimeoutEnv = "APP_GAMEDAY_TIMEOUT"

	maxGameDayHistory = 100

	gameDayDrillStep   = "restore_drill"
	gameDayDrillPassed = "the newest backup was restored into scratch space and passed every check"
)

// gameDayBusy keeps a second game day from starting while one runs.
var gameDayBusy atomic.Bool

// controlPlaneDRView is the DR status plus the latest game day, so the settings page needs no extra request.
type controlPlaneDRView struct {
	cpbackup.Status
	GameDay *gameday.Report `json:"game_day,omitempty"`
}

type gameDayResponse struct {
	Running bool            `json:"running"`
	Report  *gameday.Report `json:"report,omitempty"`
	// Current is the newest run while it has no result: state "running", or "interrupted" when the control plane stopped mid-run.
	Current *gameday.Report `json:"current,omitempty"`
	// History holds past runs, newest first, only when ?history=N asks for them.
	History []gameday.Report `json:"history,omitempty"`
}

type gameDayStarted struct {
	Started bool   `json:"started"`
	ID      string `json:"id"`
}

type gameDayRunStore interface {
	SaveGameDayRun(ctx context.Context, r store.GameDayRun) error
	LatestGameDayRun(ctx context.Context) (store.GameDayRun, error)
	ListGameDayRuns(ctx context.Context, limit int) ([]store.GameDayRun, error)
}

// gameDayAdapter maps the store rows onto the gameday package's own row type.
type gameDayAdapter struct{ s gameDayRunStore }

func (a gameDayAdapter) SaveRun(ctx context.Context, r gameday.Row) error {
	return a.s.SaveGameDayRun(ctx, store.GameDayRun(r))
}

func (a gameDayAdapter) LatestRun(ctx context.Context) (gameday.Row, error) {
	r, err := a.s.LatestGameDayRun(ctx)
	if errors.Is(err, store.ErrGameDayRunNotFound) {
		return gameday.Row{}, gameday.ErrNotFound
	}
	return gameday.Row(r), err
}

func (a gameDayAdapter) ListRuns(ctx context.Context, limit int) ([]gameday.Row, error) {
	runs, err := a.s.ListGameDayRuns(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := make([]gameday.Row, 0, len(runs))
	for _, r := range runs {
		out = append(out, gameday.Row(r))
	}
	return out, nil
}

func (rt *Router) gameDayStore() (gameDayAdapter, bool) {
	s, ok := rt.rehydrateStore.(gameDayRunStore)
	if !ok {
		return gameDayAdapter{}, false
	}
	return gameDayAdapter{s}, true
}

// hideOldDrillDetail blanks the drill text of reports stored by earlier releases, which named the backup object.
func hideOldDrillDetail(rep *gameday.Report) {
	for i := range rep.Steps {
		if s := &rep.Steps[i]; s.Name == gameDayDrillStep && s.Reason == "" && s.Detail != gameDayDrillPassed {
			s.Detail = ""
		}
	}
}

func (rt *Router) latestGameDay(ctx context.Context) *gameday.Report {
	s, ok := rt.gameDayStore()
	if !ok || rt.demo != nil {
		return nil
	}
	rep, found, err := gameday.Latest(ctx, s)
	if err != nil || !found {
		return nil
	}
	hideOldDrillDetail(&rep)
	return &rep
}

func gameDayTimeout() time.Duration {
	if d, err := time.ParseDuration(os.Getenv(gameDayTimeoutEnv)); err == nil && d > 0 {
		return d
	}
	return 30 * time.Minute
}

// parseGameDayHistory reads ?history=N; 0 means the caller did not ask for past runs.
func parseGameDayHistory(raw string) (int, error) {
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > maxGameDayHistory {
		return 0, fmt.Errorf("history must be a number from 1 to %d", maxGameDayHistory)
	}
	return n, nil
}

// gameDayRuns splits stored runs into the unfinished newest one and the past ones. A running row while no run is
// going here means the control plane stopped mid-run, so it is reported as interrupted.
func gameDayRuns(reports []gameday.Report, busy bool, limit int) (current *gameday.Report, past []gameday.Report) {
	for i, rep := range reports {
		hideOldDrillDetail(&rep)
		if rep.State == gameday.StateRunning {
			live := i == 0 && busy
			if !live {
				rep.State = gameday.StateInterrupted
			}
			if i == 0 {
				c := rep
				current = &c
			}
			if live {
				continue
			}
		}
		if len(past) < limit {
			past = append(past, rep)
		}
	}
	return current, past
}

// handleGetGameDay returns the latest recovery rehearsal report, a run in progress or cut off by a restart, and past runs with ?history=N.
func (rt *Router) handleGetGameDay(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.gameDayStore()
	if !ok {
		writeError(w, http.StatusNotImplemented, "game day reports are not configured on this control plane")
		return
	}
	limit, err := parseGameDayHistory(r.URL.Query().Get("history"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Read before and after the rows, so a run that starts or ends in between is never called interrupted.
	running := gameDayBusy.Load()
	reports, err := gameday.History(r.Context(), st, limit+1)
	if err != nil {
		rt.internalError(w, "api: list game day runs failed", err)
		return
	}
	busy := running || gameDayBusy.Load()
	res := gameDayResponse{Report: rt.latestGameDay(r.Context())}
	res.Current, res.History = gameDayRuns(reports, busy, limit)
	res.Running = running || (res.Current != nil && res.Current.State == gameday.StateRunning)
	writeJSON(w, http.StatusOK, res)
}

// handleRunGameDay starts a recovery rehearsal and answers 202 with the run's id; a second start gets 409.
// It restores into scratch space only; it needs root because it chains the root-only control plane drill and rehydrate plan.
func (rt *Router) handleRunGameDay(w http.ResponseWriter, r *http.Request) {
	_, _, abilities, err := rt.callerPrincipal(r)
	if err != nil || !hasAbility(abilities, AbilityRoot) {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	dr, ok := rt.cpDROrNotImplemented(w)
	if !ok {
		return
	}
	st, ok := rt.gameDayStore()
	if !ok {
		writeError(w, http.StatusNotImplemented, "game day reports are not configured on this control plane")
		return
	}
	svc, ok := rt.rehydrateService(w)
	if !ok {
		return
	}
	if !gameDayBusy.CompareAndSwap(false, true) {
		writeError(w, http.StatusConflict, gameday.ErrBusy.Error())
		return
	}
	_, rpoHours, rtoMinutes := rt.postureTargets(r.Context())
	runner := &gameday.Runner{
		Targets: gameday.Targets{RPOHours: rpoHours, RTOMinutes: rtoMinutes},
		Store:   st,
		Steps:   rt.gameDaySteps(dr, svc),
	}
	id, err := runner.Begin(r.Context())
	if err != nil {
		gameDayBusy.Store(false)
		rt.internalError(w, "api: start game day failed", err)
		return
	}
	// The run outlives the request that started it, so it keeps the request's values but not its cancellation.
	bg := context.WithoutCancel(r.Context())
	go func() {
		defer gameDayBusy.Store(false)
		ctx, cancel := context.WithTimeout(bg, gameDayTimeout())
		defer cancel()
		if _, err := runner.Run(ctx); err != nil {
			rt.logger.Error("api: game day failed", slog.String("error", err.Error()))
		}
	}()
	writeJSON(w, http.StatusAccepted, gameDayStarted{Started: true, ID: id})
}

type gameDayPreflighter interface {
	GameDayPreflight(ctx context.Context, maxObjects, maxSnapshots int) (cpbackup.PreflightResult, error)
}

type gameDayDriller interface {
	RunDrill(ctx context.Context) (cpbackup.DrillResult, error)
}

// gameDaySteps wires the existing pieces: restore preflight, restore drill, rehydrate plan.
func (rt *Router) gameDaySteps(dr ControlPlaneDR, svc *rehydrate.Service) []gameday.NamedStep {
	return []gameday.NamedStep{
		{Name: "preflight", Run: func(ctx context.Context) (gameday.Outcome, error) {
			p, ok := dr.(gameDayPreflighter)
			if !ok {
				return gameday.Outcome{Skip: true, Reason: gameday.ReasonUnsupported, Detail: "off-box backups are not available here"}, nil
			}
			res, err := p.GameDayPreflight(ctx, restorePreflightLimit(restorePreflightObjectsEnv, 10000), restorePreflightLimit(restorePreflightSnapshotsEnv, 25))
			if err != nil {
				return gameday.Outcome{}, rt.gameDayStepError("preflight", err)
			}
			if len(res.Snapshots) == 0 {
				return gameday.Outcome{}, &gameday.StepError{Reason: gameday.ReasonNoBackup, Message: "no restorable backup found at the destination"}
			}
			if res.KeyCheck == cpbackup.KeyWrong || res.KeyCheck == cpbackup.KeyUnreadable {
				return gameday.Outcome{}, &gameday.StepError{Reason: gameday.ReasonKeyWrong, Message: fmt.Sprintf("the drill key does not open the newest backup (%s)", res.KeyCheck)}
			}
			age := res.Snapshots[0].AgeSeconds
			return gameday.Outcome{DataAgeSeconds: &age, Detail: fmt.Sprintf("%d backups, newest %s old, key check %s", res.Total, (time.Duration(age) * time.Second).Round(time.Second), res.KeyCheck)}, nil
		}},
		{Name: gameDayDrillStep, Run: func(ctx context.Context) (gameday.Outcome, error) {
			d, ok := dr.(gameDayDriller)
			if !ok {
				return gameday.Outcome{Skip: true, Reason: gameday.ReasonUnsupported, Detail: "off-box restore drills are not available here"}, nil
			}
			res, err := d.RunDrill(ctx)
			if err != nil {
				return gameday.Outcome{}, rt.gameDayStepError("restore drill", err)
			}
			if !res.OK {
				return gameday.Outcome{}, &gameday.StepError{Reason: gameday.ReasonCouldNotRun, Message: "the restore drill did not pass"}
			}
			// The drill's own detail names the backup object, so the report gets a plain sentence instead.
			if res.Partial {
				return gameday.Outcome{Reason: gameday.ReasonKeyMissing, Detail: "checksum and manifest verified, decryption not tested because no drill key is configured"}, nil
			}
			return gameday.Outcome{Detail: gameDayDrillPassed}, nil
		}},
		{Name: "rehydrate_plan", Run: func(ctx context.Context) (gameday.Outcome, error) {
			rep, err := svc.Plan(ctx, rehydrate.PlanOptions{BytesPerSecond: rt.measuredRestoreThroughput(ctx)})
			if err != nil {
				return gameday.Outcome{}, rt.gameDayStepError("rehydrate plan", err)
			}
			if rep.Summary.Blocked > 0 {
				return gameday.Outcome{}, &gameday.StepError{Reason: gameday.ReasonResourcesBlocked, Message: fmt.Sprintf("%d of %d resources have no usable backup", rep.Summary.Blocked, rep.Summary.Total)}
			}
			age := rep.Summary.WorstBackupAgeSeconds
			return gameday.Outcome{
				EstimateSeconds: rep.Summary.EstimateSeconds,
				DataAgeSeconds:  &age,
				Detail:          fmt.Sprintf("%d resources restorable, estimated %s", rep.Summary.Restorable, (time.Duration(rep.Summary.EstimateSeconds) * time.Second).Round(time.Second)),
			}, nil
		}},
	}
}

// gameDayStepError logs the cause for the operator, then returns the safe error the report stores.
func (rt *Router) gameDayStepError(step string, err error) error {
	rt.logger.Error("api: game day step failed", slog.String("step", step), slog.String("error", lognorm.Scrub(err.Error())))
	return gameDayError(step, err)
}

// gameDayError keeps raw store replies, which can quote bucket names or paths, out of the stored report.
func gameDayError(step string, err error) error {
	switch {
	case errors.Is(err, cpbackup.ErrNotConfigured):
		return &gameday.StepError{Reason: gameday.ReasonNotConfigured, Message: cpbackup.ErrNotConfigured.Error()}
	case errors.Is(err, cpbackup.ErrNoBackups):
		return &gameday.StepError{Reason: gameday.ReasonNoBackup, Message: cpbackup.ErrNoBackups.Error()}
	case errors.Is(err, cpbackup.ErrChecksumMismatch), errors.Is(err, cpbackup.ErrBadManifest):
		return &gameday.StepError{Reason: gameday.ReasonBackupDamaged, Message: "the newest backup is damaged: it does not match its manifest"}
	case errors.Is(err, cpbackup.ErrNewerSchema):
		return &gameday.StepError{Reason: gameday.ReasonNewerSchema, Message: cpbackup.ErrNewerSchema.Error()}
	case errors.Is(err, cpbackup.ErrWrongIdentity):
		return &gameday.StepError{Reason: gameday.ReasonKeyWrong, Message: "the drill key does not open the newest backup"}
	case errors.Is(err, cpbackup.ErrBusy):
		return &gameday.StepError{Reason: gameday.ReasonBusy, Message: "a drill is already running"}
	case errors.Is(err, context.DeadlineExceeded):
		return &gameday.StepError{Reason: gameday.ReasonTimedOut, Message: step + " timed out"}
	}
	return &gameday.StepError{Reason: gameday.ReasonCouldNotRun, Message: step + " could not run"}
}
