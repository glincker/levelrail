package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/gameday"
	"github.com/glincker/levelrail/internal/rehydrate"
	"github.com/glincker/levelrail/internal/store"
)

const gameDayTimeoutEnv = "APP_GAMEDAY_TIMEOUT"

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
}

type gameDayRunStore interface {
	SaveGameDayRun(ctx context.Context, r store.GameDayRun) error
	LatestGameDayRun(ctx context.Context) (store.GameDayRun, error)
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

func (rt *Router) gameDayStore() (gameday.RunStore, bool) {
	s, ok := rt.rehydrateStore.(gameDayRunStore)
	if !ok {
		return nil, false
	}
	return gameDayAdapter{s}, true
}

func (rt *Router) latestGameDay(ctx context.Context) *gameday.Report {
	s, ok := rt.gameDayStore()
	if !ok {
		return nil
	}
	rep, found, err := gameday.Latest(ctx, s)
	if err != nil || !found {
		return nil
	}
	return &rep
}

func gameDayTimeout() time.Duration {
	if d, err := time.ParseDuration(os.Getenv(gameDayTimeoutEnv)); err == nil && d > 0 {
		return d
	}
	return 30 * time.Minute
}

// handleGetGameDay handles GET /api/v1/system/control-plane-dr/gameday: the latest report and whether a run is going.
func (rt *Router) handleGetGameDay(w http.ResponseWriter, r *http.Request) {
	if _, ok := rt.gameDayStore(); !ok {
		writeError(w, http.StatusNotImplemented, "game day reports are not configured on this control plane")
		return
	}
	writeJSON(w, http.StatusOK, gameDayResponse{Running: gameDayBusy.Load(), Report: rt.latestGameDay(r.Context())})
}

// handleRunGameDay handles POST /api/v1/system/control-plane-dr/gameday: starts the run and answers 202.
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
	writeJSON(w, http.StatusAccepted, map[string]bool{"started": true})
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
				return gameday.Outcome{Skip: true, Detail: "off-box backups are not available here"}, nil
			}
			res, err := p.GameDayPreflight(ctx, restorePreflightLimit(restorePreflightObjectsEnv, 10000), restorePreflightLimit(restorePreflightSnapshotsEnv, 25))
			if err != nil {
				return gameday.Outcome{}, gameDayError("preflight", err)
			}
			if len(res.Snapshots) == 0 {
				return gameday.Outcome{}, errors.New("no restorable backup found at the destination")
			}
			if res.KeyCheck == cpbackup.KeyWrong || res.KeyCheck == cpbackup.KeyUnreadable {
				return gameday.Outcome{}, fmt.Errorf("the drill key does not open the newest backup (%s)", res.KeyCheck)
			}
			age := res.Snapshots[0].AgeSeconds
			return gameday.Outcome{DataAgeSeconds: &age, Detail: fmt.Sprintf("%d backups, newest %s old, key check %s", res.Total, (time.Duration(age) * time.Second).Round(time.Second), res.KeyCheck)}, nil
		}},
		{Name: "restore_drill", Run: func(ctx context.Context) (gameday.Outcome, error) {
			d, ok := dr.(gameDayDriller)
			if !ok {
				return gameday.Outcome{Skip: true, Detail: "off-box restore drills are not available here"}, nil
			}
			res, err := d.RunDrill(ctx)
			if err != nil {
				return gameday.Outcome{}, gameDayError("restore drill", err)
			}
			if !res.OK {
				return gameday.Outcome{}, fmt.Errorf("restore drill failed: %s", res.Detail)
			}
			return gameday.Outcome{Detail: res.Detail}, nil
		}},
		{Name: "rehydrate_plan", Run: func(ctx context.Context) (gameday.Outcome, error) {
			rep, err := svc.Plan(ctx, rehydrate.PlanOptions{BytesPerSecond: rt.measuredRestoreThroughput(ctx)})
			if err != nil {
				return gameday.Outcome{}, gameDayError("rehydrate plan", err)
			}
			if rep.Summary.Blocked > 0 {
				return gameday.Outcome{}, fmt.Errorf("%d of %d resources have no usable backup", rep.Summary.Blocked, rep.Summary.Total)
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

// gameDayError keeps raw store replies, which can quote bucket names or paths, out of the stored report.
func gameDayError(step string, err error) error {
	switch {
	case errors.Is(err, cpbackup.ErrNotConfigured):
		return err
	case errors.Is(err, cpbackup.ErrNoBackups):
		return err
	case errors.Is(err, cpbackup.ErrBusy):
		return errors.New("a drill is already running")
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%s timed out", step)
	}
	return fmt.Errorf("%s could not run", step)
}
