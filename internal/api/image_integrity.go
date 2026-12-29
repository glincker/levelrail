package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/hostdiag"
	"github.com/glincker/levelrail/internal/rollbackref"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	imageGuardTick        = time.Minute
	imageLostRuleID       = "image-lost"
	imageLostRuleName     = "Image removed from the server"
	rollbackStateHeld     = "protected"
	rollbackStateOpen     = "unprotected"
	rollbackStateGone     = "gone"
	rollbackStateRegistry = "registry"
	rollbackStateUnknown  = "unknown"
	// rollbackInspectLimit bounds daemon calls for targets that have no pin.
	rollbackInspectLimit = 25
)

// SetImageGuard enables rollback image protection and the integrity routes.
func (rt *Router) SetImageGuard(g *rollbackref.Guard) { rt.imageGuard = g }

// ImageHoldersEnabled is the live holder setting.
func (rt *Router) ImageHoldersEnabled(ctx context.Context) bool {
	// ref: 6960655be3a9
	return rt.imageSettings().Bool(ctx, runtimesettings.KeyImagesRollbackHolders)
}

type imageGuardSchedule struct {
	last    time.Time
	holders *bool
}

// StartImageGuard runs the integrity check on its live interval and applies a holder toggle within a minute.
func (rt *Router) StartImageGuard(ctx context.Context) {
	if rt.imageGuard == nil {
		return
	}
	var st imageGuardSchedule
	footprint.Schedule(ctx, "image integrity", imageGuardTick, rt.logger, func(ctx context.Context) error {
		return rt.imageGuardPass(ctx, &st, time.Now())
	})
}

func (rt *Router) imageGuardPass(ctx context.Context, st *imageGuardSchedule, now time.Time) error {
	interval := rt.imageSettings().Duration(ctx, runtimesettings.KeyImagesIntegrityInterval)
	on := rt.ImageHoldersEnabled(ctx)
	if interval > 0 && now.Sub(st.last) >= interval {
		st.last, st.holders = now, &on
		_, err := rt.checkImages(ctx)
		return err
	}
	if st.holders != nil && *st.holders == on {
		return nil
	}
	if _, _, err := rt.imageGuard.SyncHolders(ctx); err != nil {
		return err
	}
	st.holders = &on
	return nil
}

// checkImages runs one pass with repair and reports new losses once.
func (rt *Router) checkImages(ctx context.Context) (rollbackref.Report, error) {
	rep, err := rt.imageGuard.Check(ctx, true)
	if nerr := rt.reportImageLosses(ctx, rep.NewLosses); nerr != nil {
		err = errors.Join(err, nerr)
	}
	return rep, err
}

// reportImageLosses writes one inbox alert and timeline event per app, then marks the rows told.
func (rt *Router) reportImageLosses(ctx context.Context, losses []store.ImageIntegrity) error {
	byApp := map[string][]store.ImageIntegrity{}
	for _, l := range losses {
		byApp[l.App] = append(byApp[l.App], l)
	}
	var errs []error
	for app, rows := range byApp {
		detail := imageLossDetail(rows)
		if h, ok := rt.inbox.(dnsWatchHistory); ok {
			if err := h.RecordHistory(ctx, alerting.HistoryEntry{
				RuleID: imageLostRuleID, RuleName: imageLostRuleName, RuleKind: imageLostRuleID,
				ResourceID: fmt.Sprintf("images:%s@%d", app, rows[0].FirstMissingAt.UnixNano()),
				App:        app, Severity: alerting.SeverityWarning, Event: alerting.EventFired, Outcome: alerting.OutcomeSent, Detail: detail,
			}); err != nil {
				errs = append(errs, fmt.Errorf("api: record image loss alert for %q: %w", app, err))
				continue
			}
		}
		if events := rt.appEvents(); events != nil {
			if err := events.AddAppEvent(ctx, store.AppEvent{AppName: app, Kind: store.AppEventImageLost, Actor: appEventActorSystem, Title: imageLostRuleName, Detail: detail}); err != nil {
				rt.logger.Warn("api: image integrity: record event failed", slog.String("name", app), slog.String("error", err.Error()))
			}
		}
		if err := rt.imageGuard.MarkNotified(ctx, rows); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func imageLossDetail(rows []store.ImageIntegrity) string {
	parts := make([]string, 0, len(rows))
	for _, r := range rows {
		if r.DeployID != "" {
			parts = append(parts, "rollback image of deploy "+r.DeployID)
			continue
		}
		parts = append(parts, "app image "+r.Ref)
	}
	sort.Strings(parts)
	return "No longer on the server, removed by something outside the control plane: " + strings.Join(parts, ", ") +
		". Rebuild from the commit or redeploy, and check the server for a scheduled prune."
}

type imageIntegrityRow struct {
	App            string     `json:"app"`
	NodeID         string     `json:"node_id,omitempty"`
	Image          string     `json:"image"`
	ImageID        string     `json:"image_id,omitempty"`
	DeployID       string     `json:"deploy_id,omitempty"`
	Present        bool       `json:"present"`
	Held           bool       `json:"held"`
	FirstMissingAt *time.Time `json:"first_missing_at,omitempty"`
	CheckedAt      *time.Time `json:"checked_at,omitempty"`
}

type hostScanResource struct {
	Enabled bool `json:"enabled"`
	hostdiag.PruneScan
}

type imageIntegrityResource struct {
	HoldersEnabled bool                `json:"holders_enabled"`
	Interval       string              `json:"interval"`
	Missing        int                 `json:"missing"`
	Images         []imageIntegrityRow `json:"images"`
	HostScan       hostScanResource    `json:"host_scan"`
	Repaired       int                 `json:"repaired"`
	Unchecked      int                 `json:"unchecked"`
	HoldersCreated int                 `json:"holders_created"`
	HoldersRemoved int                 `json:"holders_removed"`
}

func (rt *Router) hostPruneScan(ctx context.Context) hostScanResource {
	if !rt.imageSettings().Bool(ctx, runtimesettings.KeyImagesOutsideCleanupScan) {
		return hostScanResource{PruneScan: hostdiag.PruneScan{Status: rollbackStateUnknown, Findings: []hostdiag.PruneFinding{}, Reason: "turned off by setting " + runtimesettings.KeyImagesOutsideCleanupScan}}
	}
	scan := rt.pruneScan
	if scan == nil {
		scan = func() hostdiag.PruneScan {
			return hostdiag.ScanPruneSchedules(hostdiag.PruneScanConfig{GOOS: runtime.GOOS})
		}
	}
	return hostScanResource{Enabled: true, PruneScan: scan()}
}

func optionalTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func (rt *Router) imageIntegrity(ctx context.Context) (imageIntegrityResource, error) {
	out := imageIntegrityResource{
		HoldersEnabled: rt.ImageHoldersEnabled(ctx),
		Interval:       rt.imageSettings().Duration(ctx, runtimesettings.KeyImagesIntegrityInterval).String(),
		Images:         []imageIntegrityRow{}, HostScan: rt.hostPruneScan(ctx),
	}
	rows, err := rt.imageGuard.Store.ListImageIntegrity(ctx)
	if err != nil {
		return out, err
	}
	held, err := rt.imageGuard.Held(ctx)
	if err != nil {
		rt.logger.Warn("api: image integrity: list holders failed", slog.String("error", err.Error()))
	}
	for _, r := range rows {
		present := r.State == store.ImageStatePresent
		if !present {
			out.Missing++
		}
		out.Images = append(out.Images, imageIntegrityRow{
			App: r.App, NodeID: r.NodeID, Image: r.Ref, ImageID: r.ImageID, DeployID: r.DeployID, Present: present,
			Held:           r.DeployID != "" && held[rollbackref.HolderKey{App: r.App, DeployID: r.DeployID}],
			FirstMissingAt: optionalTime(r.FirstMissingAt), CheckedAt: optionalTime(r.CheckedAt),
		})
	}
	return out, nil
}

func (rt *Router) imageGuardOr501(w http.ResponseWriter) bool {
	if rt.imageGuard == nil {
		writeError(w, http.StatusNotImplemented, "image integrity is not configured on this control plane")
		return false
	}
	return true
}

// handleGetImageIntegrity handles GET /api/v1/system/images/integrity: the last stored result.
func (rt *Router) handleGetImageIntegrity(w http.ResponseWriter, r *http.Request) {
	if !rt.imageGuardOr501(w) {
		return
	}
	out, err := rt.imageIntegrity(r.Context())
	if err != nil {
		rt.internalError(w, "api: image integrity: read failed", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleCheckImageIntegrity handles POST /api/v1/system/images/integrity: check and repair now.
func (rt *Router) handleCheckImageIntegrity(w http.ResponseWriter, r *http.Request) {
	if !rt.imageGuardOr501(w) {
		return
	}
	rep, err := rt.checkImages(r.Context())
	if err != nil {
		rt.internalError(w, "api: image integrity: check failed", err)
		return
	}
	out, err := rt.imageIntegrity(r.Context())
	if err != nil {
		rt.internalError(w, "api: image integrity: read failed", err)
		return
	}
	out.Repaired, out.Unchecked, out.HoldersCreated, out.HoldersRemoved = len(rep.Repaired), rep.Unchecked, rep.HoldersCreated, rep.HoldersRemoved
	writeJSON(w, http.StatusOK, out)
}

// releaseKeys maps an image to its release, so a rollback's pin tag counts as the release it restored.
func releaseKeys(targets []rollbackTargetResource) func(string) string {
	pinned := map[string]string{}
	for _, t := range targets {
		if from, to := unpinnedRef(t.PinRef), unpinnedRef(t.Image); from != "" && from != to {
			pinned[from] = to
		}
	}
	return func(ref string) string {
		key := unpinnedRef(ref)
		// Bounded: a pin of a pin resolves, a cycle cannot loop.
		for range len(pinned) {
			next, ok := pinned[key]
			if !ok {
				break
			}
			key = next
		}
		return key
	}
}

// annotateRollbackTargets says for each target whether its image can still be used and what protects it.
func (rt *Router) annotateRollbackTargets(ctx context.Context, svc store.DesiredService, targets []rollbackTargetResource, attempts []store.DeployAttempt) {
	byID := make(map[string]store.DeployAttempt, len(attempts))
	firstDeployed, lastDeployed := map[string]time.Time{}, map[string]time.Time{}
	release := releaseKeys(targets)
	for _, a := range attempts {
		byID[a.ID] = a
		if a.Status != store.DeployAttemptStatusSucceeded || a.Image == "" || a.StartedAt.IsZero() {
			continue
		}
		key := release(a.Image)
		if at, ok := lastDeployed[key]; !ok || a.StartedAt.After(at) {
			lastDeployed[key] = a.StartedAt
		}
		if at, ok := firstDeployed[key]; !ok || a.StartedAt.Before(at) {
			firstDeployed[key] = a.StartedAt
		}
	}
	var held map[rollbackref.HolderKey]bool
	if rt.imageGuard != nil {
		var err error
		if held, err = rt.imageGuard.Held(ctx); err != nil {
			rt.logger.Warn("api: rollback targets: list holders failed", slog.String("error", err.Error()))
		}
	}
	inspector, _ := rt.imageResolver.(docker.ImageInspector)
	inspected := 0
	for i := range targets {
		t := &targets[i]
		a := byID[t.DeployID]
		t.CommitSHA, t.State = a.CommitSHA, rollbackStateUnknown
		if at, ok := firstDeployed[release(t.Image)]; ok {
			t.DeployedAt = &at
		}
		if at, ok := lastDeployed[release(t.Image)]; ok {
			t.LastLiveAt = &at
		}
		t.Held = t.PinRef != "" && held[rollbackref.HolderKey{App: svc.Name, DeployID: t.DeployID}]
		var pin *store.RollbackPin
		if t.PinRef != "" {
			pin = &store.RollbackPin{PinRef: t.PinRef, ImageID: t.ImageID}
		}
		ref, safe := deploy.RollbackRef(a, pin)
		if safe && !deploy.LocalOnlyRef(pin, ref) {
			t.State, t.Reason = rollbackStateRegistry, "pulled from the registry by digest"
			continue
		}
		if inspector == nil || (pin == nil && (a.ImageDigest == "" || !rt.isLocalNode(svc.NodeID) || inspected >= rollbackInspectLimit)) {
			continue
		}
		lookups := []string{t.PinRef, t.ImageID}
		want := t.ImageID
		if pin == nil {
			inspected++
			lookups, want = []string{a.Image}, a.ImageDigest
		}
		rt.judgeRollbackImage(ctx, inspector, t, a, lookups, want)
	}
}

// judgeRollbackImage reads lookups in order: the reference a rollback uses, then content that can restore it.
func (rt *Router) judgeRollbackImage(ctx context.Context, inspector docker.ImageInspector, t *rollbackTargetResource, a store.DeployAttempt, lookups []string, want string) {
	for i, ref := range slices.DeleteFunc(lookups, func(s string) bool { return s == "" }) {
		id, err := inspector.InspectImageID(ctx, ref)
		if err != nil {
			rt.logger.Warn("api: rollback targets: inspect failed", slog.String("image", ref), slog.String("error", err.Error()))
			return
		}
		if id == "" || (want != "" && id != want) {
			continue
		}
		present := true
		t.Present = &present
		switch {
		case i > 0:
			t.State, t.Reason = rollbackStateOpen, "its tag was removed; a rollback restores it"
		case t.Held:
			t.State = rollbackStateHeld
		default:
			t.State, t.Reason = rollbackStateOpen, "no holder container protects it, so an image prune can remove it"
		}
		return
	}
	present := false
	t.Present, t.State, t.Reason = &present, rollbackStateGone, rollbackref.GoneReason(a)
}
