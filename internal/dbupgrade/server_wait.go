package dbupgrade

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// ErrServerLost marks a step cut off because the database's server is not connected.
// It says nothing about the upgrade, so the runner waits and repeats the step.
var ErrServerLost = errors.New("the server that runs this database is not connected")

// Knobs for how long a run waits for a lost server.
const (
	EnvServerWait   = "APP_DB_UPGRADE_SERVER_WAIT"
	EnvServerGiveUp = "APP_DB_UPGRADE_SERVER_GIVE_UP"

	DefaultServerWait   = 30 * time.Minute
	DefaultServerGiveUp = 7 * 24 * time.Hour
)

// TimingWaitingServer is present in a run's timings only while the run waits for its server.
const TimingWaitingServer = "waiting_server"

// outage remembers when the server was first lost in one step, so a connection
// that keeps dropping cannot repeat that step forever.
type outage struct {
	step  string
	first time.Time
}

// untouched reports whether the run has not stopped or changed the database yet.
func untouched(run *store.DBUpgradeRun) bool {
	// ref: 0232f1ee6b82
	switch run.State {
	case store.DBUpgradeStatePending, store.DBUpgradeStateBackingUp:
		return true
	case store.DBUpgradeStateUpgrading:
		return run.Phase == PhasePreflight
	}
	return false
}

// waitForServer parks the run until its server answers again, then leaves it on
// the same step. Every step starts over cleanly, so repeating it is safe.
func (r *Runner) waitForServer(ctx context.Context, run *store.DBUpgradeRun, o *outage, cause error) error {
	since := r.now()
	fresh := false
	if step := run.State + "." + run.Phase; o.step != step {
		*o, fresh = outage{step: step, first: since}, true
	}
	if t, err := time.Parse(time.RFC3339, run.Timings[TimingWaitingServer]); err == nil {
		// The control plane restarted while this run waited: the outage is older than this process.
		since, fresh = t, false
		if t.Before(o.first) {
			o.first = t
		}
	}
	if run.State == store.DBUpgradeStateBackingUp && run.Phase == PhaseBackup {
		run.BackupID = "" // A cut off backup is never trusted, take a new one.
	}
	if run.Timings == nil {
		run.Timings = map[string]string{}
	}
	run.Timings[TimingWaitingServer] = since.UTC().Format(time.RFC3339)
	if err := r.save(ctx, run); err != nil {
		return err
	}
	r.log().Warn("dbupgrade: waiting for the database's server", slog.String("run", run.ID),
		slog.String("database", run.DatabaseName), slog.String("phase", run.Phase), slog.String("error", cause.Error()))
	if fresh {
		r.notify(ctx, run, fmt.Sprintf("Database %s: the upgrade to %s is waiting because its server is not connected. It continues when the server is back.", run.DatabaseName, run.ToVersion))
	}

	deadline, limit := r.notBeforeReconnect(since.Add(r.serverGiveUp())), r.serverGiveUp()
	tooLong := r.notBeforeReconnect(o.first.Add(r.serverWait()))
	if untouched(run) {
		deadline, limit = tooLong, r.serverWait()
	}
	for r.Runtime.Reachable(ctx, run.DatabaseName) != nil {
		if reason, _ := r.databaseChanged(ctx, *run); reason != "" {
			return nil // Drive ends the run on its next pass.
		}
		if !r.now().Before(deadline) {
			return r.giveUpOnServer(ctx, run, limit)
		}
		if err := sleepCtx(ctx, r.poll()); err != nil {
			return err
		}
	}

	delete(run.Timings, TimingWaitingServer)
	if !r.now().Before(tooLong) {
		lost := fmt.Sprintf("the server was away, or kept disconnecting, for longer than %s", r.serverWait())
		if untouched(run) {
			return r.finish(ctx, run, store.DBUpgradeStateFailed, lost+"; nothing was changed")
		}
		if run.Phase == PhaseSnapshot {
			// The data is still the old version's: starting it beats a second long copy.
			return r.abortBeforeBump(ctx, run, lost)
		}
	}
	if run.State == store.DBUpgradeStateVerifying {
		return r.enter(ctx, run, run.State, run.Phase) // A full health timeout from now.
	}
	return r.save(ctx, run)
}

// notBeforeReconnect moves a deadline from before a restart to ServerWait after it. While the
// control plane was down no server could connect, so that time says nothing about the server.
func (r *Runner) notBeforeReconnect(deadline time.Time) time.Time {
	if r.Started.IsZero() {
		return deadline
	}
	if floor := r.Started.Add(r.serverWait()); floor.After(deadline) {
		return floor
	}
	return deadline
}

// giveUpOnServer ends a run whose server never came back. It removes nothing.
func (r *Runner) giveUpOnServer(ctx context.Context, run *store.DBUpgradeRun, limit time.Duration) error {
	lost := fmt.Sprintf("the server that runs this database did not reconnect within %s", limit)
	if untouched(run) {
		return r.finish(ctx, run, store.DBUpgradeStateFailed, lost+"; nothing was changed")
	}
	switch run.Phase {
	case PhaseCleanup:
		return r.finish(ctx, run, provenState(run), joinReason(run.Reason, lost+"; the snapshot volume "+run.SnapshotVolume+" is still on it"))
	case PhaseSnapshot:
		if err := r.Runtime.Resume(ctx, run.DatabaseName); err != nil {
			lost += "; asking for the database to start again also failed: " + err.Error()
		}
		return r.finish(ctx, run, store.DBUpgradeStateFailed, lost+"; the version was not changed, and the database starts again when the server is back. The unfinished snapshot volume "+run.SnapshotVolume+" is still on it")
	}
	return r.finish(ctx, run, store.DBUpgradeStateFailed, joinReason(run.Reason, lost+"; the upgrade was not confirmed and the database may be stopped. The pre-upgrade data is kept in "+keptData(run)))
}

func joinReason(before, add string) string {
	if before == "" {
		return add
	}
	return before + "; " + add
}

func keptSnapshot(run *store.DBUpgradeRun) string {
	return "the snapshot volume " + run.SnapshotVolume + " is kept on the server that runs this database"
}

// keptData names every copy of the pre-upgrade data a run still has.
func keptData(run *store.DBUpgradeRun) string {
	if run.SnapshotVolume == "" {
		return "backup " + run.BackupID
	}
	return fmt.Sprintf("volume %s and backup %s", run.SnapshotVolume, run.BackupID)
}

func (r *Runner) serverWait() time.Duration {
	if r.ServerWait > 0 {
		return r.ServerWait
	}
	return DefaultServerWait
}

func (r *Runner) serverGiveUp() time.Duration {
	if r.ServerGiveUp > 0 {
		return r.ServerGiveUp
	}
	return DefaultServerGiveUp
}
