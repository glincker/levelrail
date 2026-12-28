package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/selfupgrade"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/version"
)

type selfUpgradeStatusResource struct {
	CurrentVersion string                  `json:"current_version"`
	Running        *selfUpgradeAttemptItem `json:"running"`
	LastFinished   *selfUpgradeAttemptItem `json:"last_finished"`
	// Verified is true when the last finished attempt succeeded and its
	// health confirmation step passed.
	Verified bool `json:"verified"`
	// Progress is the live view of the newest attempt, with the valid buttons.
	Progress *selfUpgradeProgress `json:"progress"`
	// Install is how this server runs and whether it can upgrade itself.
	Install *InstallInfo `json:"install,omitempty"`
	// LastBackupAt is the newest control plane backup on disk, empty when none.
	LastBackupAt string `json:"last_backup_at,omitempty"`
}

// handleSelfUpgradeStatus handles GET /api/v1/updates/self-upgrade/status:
// the in-progress attempt, if any, and the last finished one. The server is
// the source of truth, so a reloaded page or a new process reads the same.
func (rt *Router) handleSelfUpgradeStatus(w http.ResponseWriter, r *http.Request) {
	out := selfUpgradeStatusResource{CurrentVersion: version.Version}
	if rt.selfUpgrade == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	rt.reapUpgrades(r.Context())
	install := rt.selfUpgrade.install()
	out.Install, out.LastBackupAt = &install, rt.newestBackupAt()
	rows, err := rt.selfUpgrade.store.ListSelfUpgradeAttempts(r.Context(), selfUpgradeListLimit)
	if err != nil {
		rt.internalError(w, "api: read self-upgrade status failed", err)
		return
	}
	out.Running, out.LastFinished = pickStatusAttempts(rows)
	if out.LastFinished != nil && out.LastFinished.Outcome == selfupgrade.OutcomeSucceeded {
		out.Verified = stepPassed(out.LastFinished.Steps, selfupgrade.StepHealth)
	}
	if out.Running != nil {
		out.Running.Failure = nil
	}
	if out.LastFinished != nil {
		out.LastFinished.Failure = rt.attemptFailure(r.Context(), *out.LastFinished)
	}
	out.Progress = rt.buildUpgradeProgress(out.Running, out.LastFinished)
	writeJSON(w, http.StatusOK, out)
}

// pickStatusAttempts takes rows newest first and returns the running attempt
// and the newest finished one.
func pickStatusAttempts(rows []store.SelfUpgradeAttempt) (running, last *selfUpgradeAttemptItem) {
	for i, row := range rows {
		item := toSelfUpgradeItem(row)
		item.newest = i == 0
		switch {
		case row.Outcome == selfupgrade.OutcomeRunning && running == nil:
			running = &item
		case row.Outcome != selfupgrade.OutcomeRunning && last == nil:
			last = &item
		}
	}
	return running, last
}

func stepPassed(steps []selfUpgradeStepItem, name string) bool {
	for _, s := range steps {
		if s.Name == name {
			return s.Status == "ok"
		}
	}
	return false
}

// runningSelfUpgradeID returns the id of an attempt the host journal says is
// still running: the single-upgrade lock.
func (rt *Router) runningSelfUpgradeID() (string, error) {
	running, err := selfupgrade.NewJournal(rt.dataDir).Running()
	if err != nil || len(running) == 0 {
		return "", err
	}
	return running[len(running)-1].ID, nil
}
