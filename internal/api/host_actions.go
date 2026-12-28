package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/hostactions"
	"github.com/glincker/levelrail/internal/hostdiag"
)

const (
	hostActionsStepUpApp = "host-actions"

	confirmReboot   = "REBOOT"
	confirmShutdown = "SHUTDOWN"
	confirmHarden   = "HARDEN"
	confirmKeep     = "KEEP"
	confirmApply    = "APPLY"
	confirmRevert   = "REVERT"
)

// WithHostActions lets the router change the server it runs on. Without it every change is refused.
func WithHostActions(h hostactions.Host) Option {
	return func(rt *Router) { rt.sec.actions = h }
}

// StartSSHUndoWatch undoes an unconfirmed SSH change whose timer was lost, with nobody signed in.
func (rt *Router) StartSSHUndoWatch(ctx context.Context) {
	go hostactions.WatchSSH(ctx, rt.sec.actions, func(err error) {
		rt.logger.Error("api: undo of an unconfirmed ssh change failed", slog.String("error", err.Error()))
	})
}

// hostGate is the typed confirmation and step-up every change carries. DryRun defaults to true.
type hostGate struct {
	DryRun  *bool        `json:"dry_run,omitempty"`
	Confirm string       `json:"confirm,omitempty"`
	StepUp  *stepUpProof `json:"step_up,omitempty"`
}

func (g hostGate) dryRun() bool { return g.DryRun == nil || *g.DryRun }

type hostPowerRequest struct {
	hostGate
	Action       string `json:"action"`
	DelayMinutes int    `json:"delay_minutes"`
	// SkipBackup restarts without the backups patch safety asks for.
	SkipBackup bool `json:"skip_backup,omitempty"`
}

type hostDockerRequest struct {
	hostGate
	hostactions.DockerChange
}

type hostActionResult struct {
	DryRun  bool                    `json:"dry_run"`
	Applied bool                    `json:"applied"`
	Power   *hostactions.PowerPlan  `json:"power,omitempty"`
	SSH     *hostactions.SSHPlan    `json:"ssh,omitempty"`
	Docker  *hostactions.DockerPlan `json:"docker,omitempty"`
}

type hostActionsStatus struct {
	Available bool                     `json:"available"`
	Reason    string                   `json:"reason,omitempty"`
	Power     *hostactions.Scheduled   `json:"scheduled_power,omitempty"`
	SSH       hostactions.SSHStatus    `json:"ssh"`
	Docker    hostactions.DockerStatus `json:"docker"`
}

func (rt *Router) hostReport() hostdiag.HardeningReport {
	if rt.sec.hardening == nil {
		return hostdiag.HardeningReport{}
	}
	return rt.sec.hardening()
}

func (rt *Router) writeHostActionError(w http.ResponseWriter, err error) {
	if errors.Is(err, hostactions.ErrRefused) {
		writeCodedError(w, http.StatusConflict, "host_action_refused", err.Error())
		return
	}
	rt.logger.Error("api: host action failed", slog.String("error", err.Error()))
	writeError(w, http.StatusBadGateway, err.Error())
}

// hostProven checks the typed word and a fresh proof of identity before a real change.
func (rt *Router) hostProven(w http.ResponseWriter, r *http.Request, g hostGate, word, doing string) bool {
	if g.Confirm != word {
		writeError(w, http.StatusBadRequest, "confirm must be "+word)
		return false
	}
	_, ok := rt.stepUpOwner(w, r, g.StepUp, hostActionsStepUpApp, doing, "changing the server")
	return ok
}

func (rt *Router) hostWorkBusy(ctx context.Context) bool {
	p := rt.patcher()
	p.mu.Lock()
	patching := len(p.busy) > 0
	p.mu.Unlock()
	return patching || rt.patchDeployBusy(ctx)
}

// handleGetHostActions reports host changes and undoes only an unconfirmed SSH change.
func (rt *Router) handleGetHostActions(w http.ResponseWriter, r *http.Request) {
	h := rt.sec.actions
	res := hostActionsStatus{}
	if h == nil {
		res.Reason = "server changes are not set up on this install"
		writeJSON(w, http.StatusOK, res)
		return
	}
	res.Reason = h.Unavailable()
	res.Available = res.Reason == ""
	res.Power = hostactions.PendingPower(h)
	var err error
	if res.SSH, err = hostactions.StatusSSH(r.Context(), h); err != nil {
		rt.logger.Warn("api: host actions: ssh status failed", slog.String("error", err.Error()))
	}
	if res.Docker, err = hostactions.StatusDocker(h); err != nil {
		rt.logger.Warn("api: host actions: docker status failed", slog.String("error", err.Error()))
	}
	writeJSON(w, http.StatusOK, res)
}

// handleHostPower plans or schedules a restart or shutdown of the control plane server.
func (rt *Router) handleHostPower(w http.ResponseWriter, r *http.Request) {
	var req hostPowerRequest
	if !decodeReq(w, r, &req) {
		return
	}
	plan, err := hostactions.PlanPower(rt.sec.actions, req.Action, req.DelayMinutes)
	if err != nil {
		rt.writeHostActionError(w, err)
		return
	}
	if req.dryRun() {
		writeJSON(w, http.StatusOK, hostActionResult{DryRun: true, Power: &plan})
		return
	}
	word := confirmReboot
	if plan.Action == hostactions.PowerShutdown {
		word = confirmShutdown
	}
	if !rt.hostProven(w, r, req.hostGate, word, plan.Action+" the server") {
		return
	}
	if rt.hostWorkBusy(r.Context()) {
		writeCodedError(w, http.StatusConflict, "host_busy", "a deploy or an OS update is running; try again when it finishes")
		return
	}
	if plan.Action == hostactions.PowerReboot && !req.SkipBackup && !rt.rebootSafetyBackup(w, r) {
		return
	}
	if err := hostactions.RunPower(context.WithoutCancel(r.Context()), rt.sec.actions, plan); err != nil {
		rt.writeHostActionError(w, err)
		return
	}
	rt.logger.Warn("api: host power scheduled", slog.String("action", plan.Action), slog.Int("delay_minutes", plan.DelayMinutes))
	writeJSON(w, http.StatusAccepted, hostActionResult{Applied: true, Power: &plan})
}

// handleHostPowerCancel drops a scheduled restart or shutdown. It only makes things safer.
func (rt *Router) handleHostPowerCancel(w http.ResponseWriter, r *http.Request) {
	if err := hostactions.CancelPower(r.Context(), rt.sec.actions); err != nil {
		rt.writeHostActionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, hostActionResult{Applied: true})
}

// handleHostSSHApply plans or applies SSH hardening with a timed automatic undo.
func (rt *Router) handleHostSSHApply(w http.ResponseWriter, r *http.Request) {
	var req hostGate
	if !decodeReq(w, r, &req) {
		return
	}
	plan, err := hostactions.PlanSSH(r.Context(), rt.sec.actions, rt.hostReport())
	if err != nil {
		rt.writeHostActionError(w, err)
		return
	}
	if req.dryRun() {
		writeJSON(w, http.StatusOK, hostActionResult{DryRun: true, SSH: &plan})
		return
	}
	if !rt.hostProven(w, r, req, confirmHarden, "change SSH settings") {
		return
	}
	plan, err = hostactions.ApplySSH(context.WithoutCancel(r.Context()), rt.sec.actions, rt.hostReport())
	if err != nil {
		rt.writeHostActionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, hostActionResult{Applied: true, SSH: &plan})
}

// handleHostSSHConfirm keeps the SSH change after the operator proved a new login.
func (rt *Router) handleHostSSHConfirm(w http.ResponseWriter, r *http.Request) {
	var req hostGate
	if !decodeReq(w, r, &req) {
		return
	}
	if !rt.hostProven(w, r, req, confirmKeep, "keep the SSH change") {
		return
	}
	if err := hostactions.ConfirmSSH(context.WithoutCancel(r.Context()), rt.sec.actions); err != nil {
		rt.writeHostActionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, hostActionResult{Applied: true})
}

// handleHostSSHRollback removes the SSH change now. No step-up, so undo is never blocked.
func (rt *Router) handleHostSSHRollback(w http.ResponseWriter, r *http.Request) {
	if err := hostactions.RollbackSSH(context.WithoutCancel(r.Context()), rt.sec.actions); err != nil {
		rt.writeHostActionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, hostActionResult{Applied: true})
}

// handleHostDocker plans or applies the two daemon settings Levelrail may write.
func (rt *Router) handleHostDocker(w http.ResponseWriter, r *http.Request) {
	var req hostDockerRequest
	if !decodeReq(w, r, &req) {
		return
	}
	plan, err := hostactions.PlanDocker(r.Context(), rt.sec.actions, req.DockerChange)
	if err != nil {
		rt.writeHostActionError(w, err)
		return
	}
	if req.dryRun() {
		writeJSON(w, http.StatusOK, hostActionResult{DryRun: true, Docker: &plan})
		return
	}
	if !rt.hostProven(w, r, req.hostGate, confirmApply, "change Docker settings") {
		return
	}
	if rt.hostWorkBusy(r.Context()) {
		writeCodedError(w, http.StatusConflict, "host_busy", "a deploy or an OS update is running; try again when it finishes")
		return
	}
	plan, err = hostactions.ApplyDocker(context.WithoutCancel(r.Context()), rt.sec.actions, req.DockerChange)
	if err != nil {
		rt.writeHostActionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, hostActionResult{Applied: true, Docker: &plan})
}

// handleHostDockerRevert puts back the daemon file from before the last apply.
func (rt *Router) handleHostDockerRevert(w http.ResponseWriter, r *http.Request) {
	var req hostGate
	if !decodeReq(w, r, &req) {
		return
	}
	if !rt.hostProven(w, r, req, confirmRevert, "restore Docker settings") {
		return
	}
	if err := hostactions.RevertDocker(context.WithoutCancel(r.Context()), rt.sec.actions); err != nil {
		rt.writeHostActionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, hostActionResult{Applied: true})
}
