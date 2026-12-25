package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/maintenance"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

var errWindowTargetUnknown = errors.New("the maintenance target was not found")

type planMaintenanceRequest struct {
	Scope    string    `json:"scope"`
	Target   string    `json:"target,omitempty"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
}

type plannedScheduleEntry struct {
	scheduleEntry
	// Command pauses this schedule; empty when there is no single command for it.
	Command string `json:"command,omitempty"`
}

type maintenancePlanResource struct {
	// Quiet are the alert kinds a silence on this window mutes.
	Quiet []maintenance.KindGroup `json:"quiet"`
	// SharedFiring watch the whole server, so they still fire unless the window covers everything.
	SharedFiring []maintenance.KindGroup `json:"shared_firing"`
	// StillFiring are never muted by a window.
	StillFiring []maintenance.KindGroup `json:"still_firing"`
	Apps        []string                `json:"apps"`
	// HiddenApps counts covered apps the caller may not read.
	HiddenApps int `json:"hidden_apps"`
	// SilenceAllowed says if the caller may mute alerts for this target.
	SilenceAllowed bool                   `json:"silence_allowed"`
	Scheduled      []plannedScheduleEntry `json:"scheduled"`
	// Truncated means a schedule has more runs in the window than were listed.
	Truncated bool `json:"truncated"`
}

type windowTarget struct {
	id string
	// label is the project name shown on schedules owned by the project.
	label string
	apps  []string
}

// resolveWindowTarget turns a project name into its id and lists the apps a window covers now.
func (rt *Router) resolveWindowTarget(ctx context.Context, scope, target string) (windowTarget, error) {
	// ref: 27e7415138cd
	out := windowTarget{id: target}
	if scope == store.MaintenanceScopeProject {
		if rt.projects == nil {
			return out, errWindowTargetUnknown
		}
		p, err := rt.lookupProjectRef(ctx, target)
		if errors.Is(err, store.ErrProjectNotFound) || errors.Is(err, errProjectAmbiguous) {
			return out, errWindowTargetUnknown
		}
		if err != nil {
			return out, fmt.Errorf("resolve project: %w", err)
		}
		out.id, out.label = p.ID, p.Name
	}
	svcs, err := rt.scheduledMaintenance.ListDesiredServices(ctx)
	if err != nil {
		return out, fmt.Errorf("list apps: %w", err)
	}
	out.apps = maintenance.WindowApps(scope, out.id, svcs)
	if scope == store.MaintenanceScopeApp && len(out.apps) == 0 {
		return out, errWindowTargetUnknown
	}
	return out, nil
}

// mayTouchWindowTarget is true when the caller may write to everything the window covers. Everything
// at once, and a target that no longer exists, need root. An agent is held to its own limits for each app.
func (rt *Router) mayTouchWindowTarget(r *http.Request, scope, target string) (bool, error) {
	agent, err := rt.requestAgent(r)
	if err != nil {
		return false, fmt.Errorf("maintenance target access: %w", err)
	}
	if agent == nil && rt.callerIsRoot(r) {
		return true, nil
	}
	if scope == store.MaintenanceScopeAll {
		return false, nil
	}
	resolved, err := rt.resolveWindowTarget(r.Context(), scope, target)
	if errors.Is(err, errWindowTargetUnknown) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	refs := appRefs(resolved.apps)
	if scope == store.MaintenanceScopeProject {
		refs = append(refs, projectRef(resolved.id))
	}
	for _, ability := range []string{AbilityWrite, AbilityWriteSensitive} {
		denied, err := rt.firstDeniedRef(r, ability, refs)
		if err != nil {
			return false, fmt.Errorf("maintenance target access: %w", err)
		}
		if denied != nil {
			return false, nil
		}
	}
	for _, app := range resolved.apps {
		why, err := rt.agentAppRefusal(r.Context(), agent, app)
		if err != nil {
			return false, fmt.Errorf("maintenance target access: %w", err)
		}
		if why != "" {
			return false, nil
		}
	}
	return true, nil
}

// handlePlanScheduledMaintenance previews what a maintenance window covers and which alerts it quiets.
func (rt *Router) handlePlanScheduledMaintenance(w http.ResponseWriter, r *http.Request) {
	if _, ok := rt.scheduledMaintenanceOrNotImplemented(w); !ok {
		return
	}
	req, ok := decodeJSON[planMaintenanceRequest](w, r, 1<<14)
	if !ok {
		return
	}
	now := time.Now().UTC()
	win, err := maintenance.Input{Title: "plan", Scope: req.Scope, Target: req.Target, StartsAt: req.StartsAt, EndsAt: req.EndsAt}.Validate(now)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	target, err := rt.resolveWindowTarget(r.Context(), win.Scope, win.Target)
	if errors.Is(err, errWindowTargetUnknown) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		rt.internalError(w, "api: maintenance plan: target", err)
		return
	}
	canApp, _, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: maintenance plan: app visibility", err)
		return
	}
	if win.Scope == store.MaintenanceScopeProject && !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusNotFound, errWindowTargetUnknown.Error()), projectRef(target.id)) {
		return
	}
	res := maintenancePlanResource{Apps: []string{}, Scheduled: []plannedScheduleEntry{}}
	for _, name := range target.apps {
		if canApp(name) {
			res.Apps = append(res.Apps, name)
		}
	}
	if win.Scope == store.MaintenanceScopeApp && len(res.Apps) == 0 {
		writeError(w, http.StatusNotFound, errWindowTargetUnknown.Error())
		return
	}
	res.HiddenApps = len(target.apps) - len(res.Apps)
	res.Quiet, res.SharedFiring, res.StillFiring = maintenance.WindowQuiet(win.Scope)
	if rt.alertNoise != nil {
		if res.SilenceAllowed, err = rt.mayTouchWindowTarget(r, win.Scope, target.id); err != nil {
			rt.internalError(w, "api: maintenance plan: silence access", err)
			return
		}
	}
	if !rt.addPlannedSchedules(w, r, &res, win, target, canApp, now) {
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (rt *Router) addPlannedSchedules(w http.ResponseWriter, r *http.Request, res *maintenancePlanResource, win store.MaintenanceWindow, target windowTarget, canApp func(string) bool, now time.Time) bool {
	st, ok := rt.databases.(scheduleOverviewStore)
	if !ok {
		return true
	}
	canDB, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: maintenance plan: database visibility", err)
		return false
	}
	// Runs are found strictly after now, so step back to include one at the first second.
	from := win.StartsAt.Add(-time.Second)
	if from.Before(now) {
		from = now
	}
	b := &scheduleBuilder{now: from, end: win.EndsAt, perItem: rt.scheduleSetting(r.Context(), runtimesettings.KeyScheduleOverviewPerItem, 25)}
	if err := errors.Join(
		rt.addBackupSchedules(r.Context(), b, st, canApp, canDB),
		rt.addAppSchedules(r.Context(), b, st, canApp),
		rt.addCallerPipelineSchedules(r, b, canApp),
		rt.addSQLSchedules(r, b),
	); err != nil {
		rt.internalError(w, "api: maintenance plan: schedules", err)
		return false
	}
	if !rt.addSleepSchedules(w, r, b) {
		return false
	}
	covered, err := rt.windowCovers(r.Context(), win.Scope, target)
	if err != nil {
		rt.internalError(w, "api: maintenance plan: databases", err)
		return false
	}
	compose, err := st.ListScheduledComposeServices(r.Context())
	if err != nil {
		rt.internalError(w, "api: maintenance plan: compose backups", err)
		return false
	}
	composeServices := map[string]bool{}
	for _, c := range compose {
		composeServices[c.App+"/"+c.Service] = true
	}
	for _, e := range b.items {
		if covered(e) {
			res.Scheduled = append(res.Scheduled, plannedScheduleEntry{scheduleEntry: e, Command: pauseCommand(e, composeServices)})
		}
	}
	slices.SortStableFunc(res.Scheduled, func(x, y plannedScheduleEntry) int { return x.at.Compare(y.at) })
	res.Truncated = b.truncated
	return true
}

// windowCovers matches a schedule to the window's apps, its project and the project's databases.
func (rt *Router) windowCovers(ctx context.Context, scope string, target windowTarget) (func(scheduleEntry) bool, error) {
	if scope == store.MaintenanceScopeAll {
		return func(scheduleEntry) bool { return true }, nil
	}
	databases := map[string]bool{}
	if scope == store.MaintenanceScopeProject {
		dbs, err := rt.databases.ListDesiredDatabases(ctx)
		if err != nil {
			return nil, fmt.Errorf("list databases: %w", err)
		}
		for i := range dbs {
			if dbs[i].ProjectID == target.id {
				databases[dbs[i].Name] = true
			}
		}
	}
	return func(e scheduleEntry) bool {
		return slices.ContainsFunc(e.Targets, func(name string) bool {
			switch e.ResourceType {
			case "app":
				return slices.Contains(target.apps, name)
			case "database":
				return databases[name]
			case store.PipelineScopeProject:
				return scope == store.MaintenanceScopeProject && name == target.label
			case "":
				// Sleep schedules mix apps and databases in one list.
				return slices.Contains(target.apps, name) || databases[name]
			default:
				return false
			}
		})
	}, nil
}

// pauseCommand is the command that pauses one listed schedule. Maintenance itself never pauses jobs or backups.
func pauseCommand(e scheduleEntry, composeServices map[string]bool) string {
	if len(e.Targets) == 0 {
		return ""
	}
	target := e.Targets[0]
	switch {
	case e.Kind == scheduleKindTask:
		return pauseLine("jobs", "pause", target, e.Label)
	case e.Kind == scheduleKindBackup && e.ResourceType == "database" && e.Label == "":
		return pauseLine("backups", "schedule", "pause", target)
	case e.Kind == scheduleKindBackup && e.ResourceType == "app" && composeServices[target+"/"+e.Label]:
		return pauseLine("apps", "backups", "schedule", "pause", target, e.Label)
	case e.Kind == scheduleKindBackup && e.ResourceType == "app":
		return pauseLine("app-volume-backups", "schedule", "pause", target, e.Label)
	default:
		return ""
	}
}

func pauseLine(args ...string) string {
	parts := []string{"levelrail-cli"}
	for _, a := range args {
		if strings.ContainsFunc(a, func(c rune) bool {
			return !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_.", c)
		}) {
			a = shellQuote(a)
		}
		parts = append(parts, a)
	}
	return strings.Join(parts, " ")
}
