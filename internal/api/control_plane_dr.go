package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// ControlPlaneDR is the surface the /system/control-plane-dr routes need.
type ControlPlaneDR interface {
	Status(ctx context.Context) (cpbackup.Status, error)
	UpdateConfig(ctx context.Context, u cpbackup.ConfigUpdate) error
	ListRemote(ctx context.Context) ([]cpbackup.Remote, error)
	StartBackup() error
	StartDrill() error
	BuildEscrow(ctx context.Context, in cpbackup.EscrowInput) (cpbackup.EscrowBundle, error)
	AckEscrow(ctx context.Context) error
}

// EscrowMaterialReader returns the master key and the other recovery files an
// escrow bundle protects. It is called only to build a bundle and its result
// is never logged.
type EscrowMaterialReader func() (cpbackup.EscrowMaterial, error)

// WithControlPlaneDR enables the /api/v1/system/control-plane-dr routes and
// the doctor's disaster recovery check. Without it the routes return 501.
func WithControlPlaneDR(dr ControlPlaneDR, material EscrowMaterialReader) Option {
	return func(rt *Router) {
		rt.cpDR = dr
		rt.cpDRMaterial = material
	}
}

// SetControlPlaneDR enables the disaster recovery routes after the router is
// built, for wiring that needs the router's own dependencies first.
func (rt *Router) SetControlPlaneDR(dr ControlPlaneDR, material EscrowMaterialReader) {
	rt.cpDR = dr
	rt.cpDRMaterial = material
}

func (rt *Router) cpDROrNotImplemented(w http.ResponseWriter) (ControlPlaneDR, bool) {
	if rt.cpDR == nil {
		writeError(w, http.StatusNotImplemented, "control plane disaster recovery is not configured")
		return nil, false
	}
	return rt.cpDR, true
}

func (rt *Router) writeCPDRError(w http.ResponseWriter, action string, err error) {
	switch {
	case errors.Is(err, cpbackup.ErrInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, cpbackup.ErrNotConfigured):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, cpbackup.ErrBusy):
		writeError(w, http.StatusConflict, "a run is already in progress")
	case errors.Is(err, cpbackup.ErrEscrowSameBucket):
		writeError(w, http.StatusConflict, err.Error())
	default:
		rt.internalError(w, "api: control plane disaster recovery failed", err, slog.String("action", action))
	}
}

func (rt *Router) handleGetControlPlaneDR(w http.ResponseWriter, r *http.Request) {
	dr, ok := rt.cpDROrNotImplemented(w)
	if !ok {
		return
	}
	st, err := dr.Status(r.Context())
	if err != nil {
		rt.writeCPDRError(w, "status", err)
		return
	}
	writeJSON(w, http.StatusOK, controlPlaneDRView{Status: st, GameDay: rt.latestGameDay(r.Context())})
}

type controlPlaneDRSettingsRequest struct {
	Enabled        bool     `json:"enabled"`
	TargetID       string   `json:"target_id"`
	Recipients     []string `json:"recipients"`
	Schedule       string   `json:"schedule"`
	DrillSchedule  string   `json:"drill_schedule"`
	RetainDaily    int      `json:"retain_daily"`
	RetainWeekly   int      `json:"retain_weekly"`
	RetainMonthly  int      `json:"retain_monthly"`
	EscrowTargetID string   `json:"escrow_target_id"`
	// CopyTargetID is a pointer so a client that does not know the field keeps the current value.
	CopyTargetID *string `json:"copy_target_id"`
	// IncludeCerts keeps the certificate store and ACME account in backups; nil keeps the current choice.
	IncludeCerts *bool `json:"include_certs"`
}

func (rt *Router) handleUpdateControlPlaneDR(w http.ResponseWriter, r *http.Request) {
	dr, ok := rt.cpDROrNotImplemented(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[controlPlaneDRSettingsRequest](w, r, 1<<16)
	if !ok {
		return
	}
	copyTarget := ""
	if req.CopyTargetID != nil {
		copyTarget = *req.CopyTargetID
	} else if cur, serr := dr.Status(r.Context()); serr == nil && cur.Copy != nil {
		copyTarget = cur.Copy.TargetID
	}
	excludeCerts := false
	if req.IncludeCerts != nil {
		excludeCerts = !*req.IncludeCerts
	} else if cur, serr := dr.Status(r.Context()); serr == nil {
		excludeCerts = !cur.IncludeCerts
	}
	for _, id := range []string{req.TargetID, req.EscrowTargetID, copyTarget} {
		if rt.refuseAzureTarget(w, r, id, "control plane disaster recovery") {
			return
		}
	}
	if rt.rejectHiddenTargets(w, r, req.TargetID, req.EscrowTargetID, copyTarget) {
		return
	}
	err := dr.UpdateConfig(r.Context(), cpbackup.ConfigUpdate{
		Enabled: req.Enabled, TargetID: req.TargetID, Recipients: req.Recipients, Schedule: req.Schedule,
		DrillSchedule: req.DrillSchedule, EscrowTargetID: req.EscrowTargetID, CopyTargetID: copyTarget, ExcludeCerts: excludeCerts,
		Retention: cpbackup.Retention{Daily: req.RetainDaily, Weekly: req.RetainWeekly, Monthly: req.RetainMonthly},
	})
	if err != nil {
		rt.writeCPDRError(w, "update settings", err)
		return
	}
	rt.handleGetControlPlaneDR(w, r)
}

func (rt *Router) handleListControlPlaneDRBackups(w http.ResponseWriter, r *http.Request) {
	dr, ok := rt.cpDROrNotImplemented(w)
	if !ok {
		return
	}
	list, err := dr.ListRemote(r.Context())
	if err != nil {
		rt.writeCPDRError(w, "list", err)
		return
	}
	if list == nil {
		list = []cpbackup.Remote{}
	}
	writeJSON(w, http.StatusOK, list)
}

// handleRunControlPlaneDRBackup takes a control plane backup now.
func (rt *Router) handleRunControlPlaneDRBackup(w http.ResponseWriter, _ *http.Request) {
	dr, ok := rt.cpDROrNotImplemented(w)
	if !ok {
		return
	}
	if err := dr.StartBackup(); err != nil {
		rt.writeCPDRError(w, "run backup", err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"started": true})
}

func (rt *Router) handleRunControlPlaneDRDrill(w http.ResponseWriter, _ *http.Request) {
	dr, ok := rt.cpDROrNotImplemented(w)
	if !ok {
		return
	}
	if err := dr.StartDrill(); err != nil {
		rt.writeCPDRError(w, "run drill", err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"started": true})
}

type controlPlaneDREscrowRequest struct {
	Recipients []string `json:"recipients"`
	Upload     bool     `json:"upload"`
}

// handleControlPlaneDREscrow returns an age-encrypted escrow bundle. The master
// key is encrypted server-side to public recipients, so no plaintext key ever
// crosses the wire or reaches a log.
func (rt *Router) handleControlPlaneDREscrow(w http.ResponseWriter, r *http.Request) {
	dr, ok := rt.cpDROrNotImplemented(w)
	if !ok {
		return
	}
	if rt.cpDRMaterial == nil {
		writeError(w, http.StatusNotImplemented, "no master key is available to escrow")
		return
	}
	req, ok := decodeJSON[controlPlaneDREscrowRequest](w, r, 1<<16)
	if !ok {
		return
	}
	material, err := rt.cpDRMaterial()
	if err != nil {
		rt.logger.Error("api: read master key for escrow failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "the master key could not be read")
		return
	}
	bundle, err := dr.BuildEscrow(r.Context(), cpbackup.EscrowInput{EscrowMaterial: material, Recipients: req.Recipients, Upload: req.Upload})
	if err != nil {
		rt.writeCPDRError(w, "escrow", err)
		return
	}
	writeJSON(w, http.StatusOK, bundle)
}

func (rt *Router) handleAckControlPlaneDREscrow(w http.ResponseWriter, r *http.Request) {
	dr, ok := rt.cpDROrNotImplemented(w)
	if !ok {
		return
	}
	if err := dr.AckEscrow(r.Context()); err != nil {
		rt.logger.Warn("api: acknowledge escrow failed", slog.String("error", err.Error()))
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	rt.handleGetControlPlaneDR(w, r)
}

const drConfirmEnable = "enable"

// drDisabledMessage says what is missing, so the row is not a bare "off".
func drDisabledMessage(st cpbackup.Status) string {
	const tail = ", so losing this machine loses the control plane"
	var missing []string
	if st.TargetID == "" {
		missing = append(missing, "no off-box destination is defined")
	}
	if len(st.Recipients) == 0 {
		missing = append(missing, "no encryption recipient is defined")
	}
	msg := "off-box encrypted backups are set up but switched off"
	if len(missing) > 0 {
		msg = "off-box encrypted backups are not enabled: " + strings.Join(missing, " and ")
	}
	if st.EscrowTargetID == "" {
		msg += "; no escrow destination is chosen for the recovery key"
	}
	return msg + tail
}

// controlPlaneDRFix: choosing a destination is the user's decision (guided), while enabling a saved one
// is auto only once the click sends confirm=enable, so it never starts uploads on its own.
func (rt *Router) controlPlaneDRFix() fixit.Fix {
	return fixit.Fix{
		ID: "control_plane.dr.enable", CheckID: "control_plane_dr", Subject: "backup", Kind: fixit.KindAuto,
		Title: "Turn on off-box control plane backups",
		Why:   "Without an encrypted off-box copy, losing this machine loses the control plane.",
		Risk:  fixit.RiskSafe, Reversible: true, Needs: "root", NoStanding: true,
		Detect: func(ctx context.Context) (fixit.Applicability, error) {
			if rt.cpDR == nil {
				return fixit.Applicability{Detail: "off-box disaster recovery is not available on this instance", Changes: []fixit.Change{}}, nil
			}
			st, err := rt.cpDR.Status(ctx)
			if err != nil {
				return fixit.Applicability{}, err
			}
			if st.Enabled {
				return fixit.Applicability{Detail: "off-box encrypted backups are enabled", Changes: []fixit.Change{}}, nil
			}
			a := fixit.Applicability{
				Failing: true, Detail: drDisabledMessage(st), Kind: fixit.KindGuided,
				Command: rt.cliName() + " control-plane-backups schedule set", Changes: []fixit.Change{},
				Reason: "Choose an off-box destination and an encryption recipient in Settings, Control plane backups, or run the command, then re-check.",
			}
			if st.Configured {
				a.Kind, a.Command = "", ""
				a.Reason = "A destination and encryption recipient are already saved. Apply to switch the schedule on."
				a.Changes = []fixit.Change{{Label: "Enable the saved schedule", Detail: st.Schedule}}
				a.Param = &fixit.Param{Name: "confirm", Default: drConfirmEnable, Options: []fixit.Option{{Value: drConfirmEnable, Label: "Switch the saved schedule on"}}}
			}
			return a, nil
		},
		Run: func(ctx context.Context, in fixit.Input) error {
			if rt.cpDR == nil {
				return fixit.ErrCannotFixHere
			}
			if in.Params["confirm"] != drConfirmEnable {
				return errors.New("confirm enabling the saved schedule to continue")
			}
			st, err := rt.cpDR.Status(ctx)
			if err != nil {
				return err
			}
			if !st.Configured {
				return fixit.ErrCannotFixHere
			}
			return rt.cpDR.UpdateConfig(ctx, enableSavedDRConfig(st))
		},
	}
}

// enableSavedDRConfig turns the saved schedule on while keeping every other saved choice.
func enableSavedDRConfig(st cpbackup.Status) cpbackup.ConfigUpdate {
	u := cpbackup.ConfigUpdate{
		Enabled: true, TargetID: st.TargetID, Recipients: st.Recipients, Schedule: st.Schedule,
		DrillSchedule: st.DrillSchedule, EscrowTargetID: st.EscrowTargetID, ExcludeCerts: !st.IncludeCerts,
		Retention: cpbackup.Retention{Daily: st.RetainDaily, Weekly: st.RetainWeekly, Monthly: st.RetainMonthly},
	}
	if st.Copy != nil {
		u.CopyTargetID = st.Copy.TargetID
	}
	return u
}

func (rt *Router) doctorCheckControlPlaneDR(ctx context.Context) doctorCheckResource {
	const code, name = "control_plane_dr", "Control plane disaster recovery"
	if rt.cpDR == nil {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: "off-box disaster recovery is not available on this instance"}
	}
	st, err := rt.cpDR.Status(ctx)
	if err != nil {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: "could not read disaster recovery status"}
	}
	fix := rt.cliName() + " control-plane-backups schedule show"
	docs := "/disaster-recovery"
	for _, w := range st.Warnings {
		if w.Code == cpbackup.WarningMasterKeyMissing {
			return doctorCheckResource{Code: code, Name: name, Status: doctorStatusWarn, Message: w.Message, DocsPath: "/master-key-rotation"}
		}
	}
	if !st.Enabled {
		return doctorCheckResource{
			Code: code, Name: name, Status: doctorStatusWarn,
			Message: drDisabledMessage(st),
			Fix:     rt.cliName() + " control-plane-backups schedule set", DocsPath: docs,
		}
	}
	if len(st.Warnings) > 0 {
		return doctorCheckResource{
			Code: code, Name: name, Status: doctorStatusWarn, Message: st.Warnings[0].Message,
			Fix: fix, DocsPath: docs,
		}
	}
	if target := rt.cpDRDrillTarget(ctx); target > 0 && st.LastDrill.DurationMs > target.Milliseconds() {
		return doctorCheckResource{
			Code: code, Name: name, Status: doctorStatusWarn,
			Message: "the last restore drill took " + (time.Duration(st.LastDrill.DurationMs) * time.Millisecond).Round(time.Second).String() + ", over the " + target.String() + " target (cp_dr.drill_target_minutes)",
			Fix:     fix, DocsPath: docs,
		}
	}
	msg := "encrypted off-box backups are running and the last restore drill passed"
	if st.LastBackupAt != nil {
		msg += " (newest backup " + time.Since(*st.LastBackupAt).Round(time.Minute).String() + " ago)"
	}
	return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: msg}
}

func (rt *Router) cpDRDrillTarget(ctx context.Context) time.Duration {
	rs := rt.RuntimeSettings()
	if rs == nil {
		return 0
	}
	return time.Duration(rs.Int(ctx, runtimesettings.KeyCPDRDrillTarget)) * time.Minute
}
