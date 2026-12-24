package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/maintenance"
	"github.com/glincker/levelrail/internal/store"
)

// ScheduledMaintenanceStore is the store surface for scheduled maintenance
// windows. *store.DB satisfies it.
type ScheduledMaintenanceStore interface {
	InsertMaintenanceWindow(ctx context.Context, w store.MaintenanceWindow) (store.MaintenanceWindow, error)
	ListMaintenanceWindows(ctx context.Context, since time.Time) ([]store.MaintenanceWindow, error)
	DeleteMaintenanceWindow(ctx context.Context, id string) error
	GetMaintenanceWindow(ctx context.Context, id string) (store.MaintenanceWindow, error)
	ChangeMaintenanceWindow(ctx context.Context, w store.MaintenanceWindow, readEnd, now time.Time) (bool, error)
	MaintenanceWindowDomains(ctx context.Context) (map[string]string, error)
	ListDesiredServices(ctx context.Context) ([]store.DesiredService, error)
}

// SetScheduledMaintenance enables the /api/v1/scheduled-maintenance routes.
func (rt *Router) SetScheduledMaintenance(s ScheduledMaintenanceStore) { rt.scheduledMaintenance = s }

// bannerLeadFloor is how early a window shows in the dashboard banner when
// its own announce lead time is shorter.
const bannerLeadFloor = 24 * time.Hour

type scheduledMaintenanceResource struct {
	ID               string     `json:"id"`
	Title            string     `json:"title"`
	Message          string     `json:"message"`
	Scope            string     `json:"scope"`
	Target           string     `json:"target,omitempty"`
	StartsAt         time.Time  `json:"starts_at"`
	EndsAt           time.Time  `json:"ends_at"`
	Freeze           bool       `json:"freeze"`
	AnnounceLeadMins int        `json:"announce_lead_minutes"`
	AnnouncedAt      *time.Time `json:"announced_at,omitempty"`
	State            string     `json:"state"`
	CreatedBy        string     `json:"created_by,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	// SilenceAlerts says if this window mutes alerts; absent when it could not be read.
	SilenceAlerts *bool `json:"silence_alerts,omitempty"`
	// LinkedDomain is the domain whose maintenance owns this window; change it there.
	LinkedDomain string `json:"linked_domain,omitempty"`
	Ongoing      bool   `json:"ongoing,omitempty"`
}

type scheduledMaintenanceRequest struct {
	Title            string    `json:"title"`
	Message          string    `json:"message"`
	Scope            string    `json:"scope"`
	Target           string    `json:"target"`
	StartsAt         time.Time `json:"starts_at"`
	EndsAt           time.Time `json:"ends_at"`
	Freeze           bool      `json:"freeze"`
	AnnounceLeadMins int       `json:"announce_lead_minutes"`
	SilenceAlerts    bool      `json:"silence_alerts"`
}

func toScheduledMaintenanceResource(w store.MaintenanceWindow, now time.Time) scheduledMaintenanceResource {
	return scheduledMaintenanceResource{ID: w.ID, Title: w.Title, Message: w.Message, Scope: w.Scope, Target: w.Target,
		StartsAt: w.StartsAt, EndsAt: w.EndsAt, Freeze: w.Freeze, AnnounceLeadMins: w.AnnounceLeadMins,
		AnnouncedAt: w.AnnouncedAt, State: maintenance.StateAt(w, now), CreatedBy: w.CreatedBy, CreatedAt: w.CreatedAt, Ongoing: w.Ongoing}
}

func (rt *Router) scheduledMaintenanceOrNotImplemented(w http.ResponseWriter) (ScheduledMaintenanceStore, bool) {
	if rt.scheduledMaintenance == nil {
		writeError(w, http.StatusNotImplemented, "maintenance windows are not configured on this control plane")
		return nil, false
	}
	return rt.scheduledMaintenance, true
}

// handleListScheduledMaintenance handles GET /api/v1/scheduled-maintenance.
// With current=true it returns only what the dashboard banner shows: windows
// that have not ended and are active or inside their announce lead time.
func (rt *Router) handleListScheduledMaintenance(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.scheduledMaintenanceOrNotImplemented(w)
	if !ok {
		return
	}
	now := time.Now().UTC()
	since := now.Add(-7 * 24 * time.Hour)
	current := r.URL.Query().Get("current") == "true"
	if current {
		since = now
	}
	windows, err := st.ListMaintenanceWindows(r.Context(), since)
	if err != nil {
		rt.internalError(w, "list maintenance windows", err)
		return
	}
	out := make([]scheduledMaintenanceResource, 0, len(windows))
	for _, win := range windows {
		if current {
			lead := time.Duration(win.AnnounceLeadMins) * time.Minute
			if lead < bannerLeadFloor {
				lead = bannerLeadFloor
			}
			if now.Before(win.StartsAt.Add(-lead)) {
				continue
			}
		}
		out = append(out, toScheduledMaintenanceResource(win, now))
	}
	rt.decorateWindows(r.Context(), out, now)
	writeJSON(w, http.StatusOK, out)
}

// handleCreateScheduledMaintenance handles POST /api/v1/scheduled-maintenance.
func (rt *Router) handleCreateScheduledMaintenance(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.scheduledMaintenanceOrNotImplemented(w)
	if !ok {
		return
	}
	var req scheduledMaintenanceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	now := time.Now().UTC()
	win, err := maintenance.Input{Title: req.Title, Message: req.Message, Scope: req.Scope, Target: req.Target,
		StartsAt: req.StartsAt, EndsAt: req.EndsAt, Freeze: req.Freeze, AnnounceLeadMins: req.AnnounceLeadMins}.Validate(now)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	_, _, actor, _ := rt.currentActor(r)
	win.CreatedBy = actor
	if win.ID, err = store.NewMaintenanceWindowID(); err != nil {
		rt.internalError(w, "create maintenance window: mint id", err)
		return
	}
	// The silence is saved first: a crash in between leaves one with no window, which the tick lifts.
	if req.SilenceAlerts && !rt.openWindowSilence(w, r, &win, now) {
		return
	}
	created, err := st.InsertMaintenanceWindow(r.Context(), win)
	if err != nil {
		if req.SilenceAlerts {
			rt.liftWindowSilence(r.Context(), win.ID, now)
		}
		rt.internalError(w, "create maintenance window", err)
		return
	}
	rt.invalidateStatusPage()
	res := toScheduledMaintenanceResource(created, now)
	res.SilenceAlerts = &req.SilenceAlerts
	writeJSON(w, http.StatusCreated, res)
}

// handleDeleteScheduledMaintenance handles DELETE /api/v1/scheduled-maintenance/{id}.
func (rt *Router) handleDeleteScheduledMaintenance(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.scheduledMaintenanceOrNotImplemented(w)
	if !ok {
		return
	}
	now := time.Now().UTC()
	win, ok := rt.touchableWindow(w, r, now)
	if !ok {
		return
	}
	err := st.DeleteMaintenanceWindow(r.Context(), win.ID)
	if errors.Is(err, store.ErrMaintenanceWindowNotFound) {
		writeError(w, http.StatusNotFound, "maintenance window not found")
		return
	}
	if err != nil {
		rt.internalError(w, "delete maintenance window", err)
		return
	}
	rt.liftWindowSilence(r.Context(), win.ID, now)
	rt.invalidateStatusPage()
	w.WriteHeader(http.StatusNoContent)
}

// MaintenanceBroadcaster sends one notice about a window to the notification channels.
type MaintenanceBroadcaster interface {
	Broadcast(ctx context.Context, windowID, text string) (sent, enabled int, err error)
}

// SetMaintenanceBroadcaster enables the optional notice on a changed or ended window.
func (rt *Router) SetMaintenanceBroadcaster(b MaintenanceBroadcaster) { rt.maintenanceBroadcaster = b }

const (
	maintenanceNoticeSent       = "sent"
	maintenanceNoticeFailed     = "failed"
	maintenanceNoticeNoChannels = "no_channels"
)

type changeScheduledMaintenanceRequest struct {
	Title   *string    `json:"title,omitempty"`
	Message *string    `json:"message,omitempty"`
	EndsAt  *time.Time `json:"ends_at,omitempty"`
	// Notify tells the notification channels about the change.
	Notify bool `json:"notify,omitempty"`
}

type endScheduledMaintenanceRequest struct {
	// Notify tells the notification channels that maintenance is over.
	Notify bool `json:"notify,omitempty"`
}

type changedMaintenanceResource struct {
	scheduledMaintenanceResource
	// Notice is sent, failed or no_channels when a notice was asked for.
	Notice string `json:"notice,omitempty"`
}

// handleChangeScheduledMaintenance changes a planned maintenance window that has not ended.
func (rt *Router) handleChangeScheduledMaintenance(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[changeScheduledMaintenanceRequest](w, r, 1<<16)
	if !ok {
		return
	}
	now := time.Now().UTC()
	win, ok := rt.changeableWindow(w, r, now)
	if !ok {
		return
	}
	next, err := maintenance.Change{Title: req.Title, Message: req.Message, EndsAt: req.EndsAt}.Apply(win, now)
	if errors.Is(err, maintenance.ErrWindowOver) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !rt.saveWindowChange(w, r, next, win.EndsAt, now) {
		return
	}
	if sl := rt.windowSilencer(); sl != nil {
		if err := sl.Apply(r.Context(), next, now); err != nil {
			rt.logger.Warn("api: window silence not updated, the next maintenance tick retries", slog.String("window_id", next.ID), slog.String("error", err.Error()))
		}
	}
	rt.writeChangedWindow(w, r, next, now, req.Notify, maintenance.ChangedNoticeText(next))
}

// handleEndScheduledMaintenance ends a maintenance window now.
func (rt *Router) handleEndScheduledMaintenance(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[endScheduledMaintenanceRequest](w, r, 1<<12, decodeAllowEmpty())
	if !ok {
		return
	}
	now := time.Now().UTC()
	win, ok := rt.changeableWindow(w, r, now)
	if !ok {
		return
	}
	if maintenance.StateAt(win, now) != maintenance.StateActive {
		writeError(w, http.StatusConflict, "this maintenance window has not started, delete it instead")
		return
	}
	readEnd := win.EndsAt
	win.EndsAt = now
	if !rt.saveWindowChange(w, r, win, readEnd, now) {
		return
	}
	rt.liftWindowSilence(r.Context(), win.ID, now)
	rt.writeChangedWindow(w, r, win, now, req.Notify, maintenance.FinishedNoticeText(win))
}

// touchableWindow loads the window in the path and refuses one the caller may not touch.
func (rt *Router) touchableWindow(w http.ResponseWriter, r *http.Request, now time.Time) (store.MaintenanceWindow, bool) {
	st, ok := rt.scheduledMaintenanceOrNotImplemented(w)
	if !ok {
		return store.MaintenanceWindow{}, false
	}
	win, err := st.GetMaintenanceWindow(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrMaintenanceWindowNotFound) {
		writeError(w, http.StatusNotFound, "maintenance window not found")
		return win, false
	}
	if err != nil {
		rt.internalError(w, "get maintenance window", err)
		return win, false
	}
	silenced := map[string]bool{}
	if sl := rt.windowSilencer(); sl != nil {
		if silenced, err = sl.Silenced(r.Context(), now); err != nil {
			rt.internalError(w, "maintenance window silences", err)
			return win, false
		}
	}
	if win.Scope != store.MaintenanceScopeAll || silenced[win.ID] {
		allowed, err := rt.mayTouchWindowTarget(r, win.Scope, win.Target)
		if err != nil {
			rt.internalError(w, "maintenance window access", err)
			return win, false
		}
		if !allowed {
			writeError(w, http.StatusForbidden, "you may not change maintenance for this target")
			return win, false
		}
	}
	return win, true
}

// changeableWindow is touchableWindow that also refuses a window that is over and one that domain
// maintenance owns.
func (rt *Router) changeableWindow(w http.ResponseWriter, r *http.Request, now time.Time) (store.MaintenanceWindow, bool) {
	win, ok := rt.touchableWindow(w, r, now)
	if !ok {
		return win, false
	}
	domains, err := rt.scheduledMaintenance.MaintenanceWindowDomains(r.Context())
	if err != nil {
		rt.internalError(w, "maintenance window domains", err)
		return win, false
	}
	if domain, linked := domains[win.ID]; linked || win.Ongoing {
		msg := "this window belongs to domain maintenance, change it there"
		if domain != "" {
			msg = "this window belongs to maintenance on " + domain + ", change it on that domain"
		}
		writeError(w, http.StatusConflict, msg)
		return win, false
	}
	if maintenance.StateAt(win, now) == maintenance.StateEnded {
		writeError(w, http.StatusConflict, maintenance.ErrWindowOver.Error())
		return win, false
	}
	return win, true
}

// saveWindowChange stores win unless its end moved since it was read as readEnd, so a late change
// never brings back a window that somebody ended.
func (rt *Router) saveWindowChange(w http.ResponseWriter, r *http.Request, win store.MaintenanceWindow, readEnd, now time.Time) bool {
	saved, err := rt.scheduledMaintenance.ChangeMaintenanceWindow(r.Context(), win, readEnd, now)
	if err != nil {
		rt.internalError(w, "change maintenance window", err)
		return false
	}
	if !saved {
		writeError(w, http.StatusConflict, "this maintenance window was changed, ended or removed in the meantime, reload and try again")
		return false
	}
	rt.invalidateStatusPage()
	return true
}

func (rt *Router) writeChangedWindow(w http.ResponseWriter, r *http.Request, win store.MaintenanceWindow, now time.Time, notify bool, text string) {
	list := []scheduledMaintenanceResource{toScheduledMaintenanceResource(win, now)}
	rt.decorateWindows(r.Context(), list, now)
	out := changedMaintenanceResource{scheduledMaintenanceResource: list[0]}
	if notify {
		out.Notice = rt.broadcastWindow(r.Context(), win.ID, text)
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) broadcastWindow(ctx context.Context, windowID, text string) string {
	if rt.maintenanceBroadcaster == nil {
		return maintenanceNoticeNoChannels
	}
	sent, enabled, err := rt.maintenanceBroadcaster.Broadcast(ctx, windowID, text)
	switch {
	case err != nil:
		rt.logger.Warn("api: maintenance notice failed", slog.String("window_id", windowID), slog.String("error", err.Error()))
		return maintenanceNoticeFailed
	case enabled == 0:
		return maintenanceNoticeNoChannels
	case sent == 0:
		return maintenanceNoticeFailed
	default:
		return maintenanceNoticeSent
	}
}

// windowSilencer is nil when alerting or maintenance windows are not configured.
func (rt *Router) windowSilencer() *maintenance.WindowSilencer {
	if rt.alertNoise == nil || rt.scheduledMaintenance == nil {
		return nil
	}
	return &maintenance.WindowSilencer{Silences: rt.alertNoise, Windows: rt.scheduledMaintenance}
}

// openWindowSilence checks that the caller may mute win's target, pins a project target to its id
// and saves the silence. It writes the error itself.
func (rt *Router) openWindowSilence(w http.ResponseWriter, r *http.Request, win *store.MaintenanceWindow, now time.Time) bool {
	if !rt.alertNoiseReady(w) {
		return false
	}
	target, err := rt.resolveWindowTarget(r.Context(), win.Scope, win.Target)
	if errors.Is(err, errWindowTargetUnknown) {
		writeError(w, http.StatusNotFound, err.Error())
		return false
	}
	if err != nil {
		rt.internalError(w, "resolve maintenance target", err)
		return false
	}
	allowed, err := rt.mayTouchWindowTarget(r, win.Scope, target.id)
	if err != nil {
		rt.internalError(w, "maintenance silence access", err)
		return false
	}
	if !allowed {
		msg := errWindowTargetUnknown.Error()
		status := http.StatusNotFound
		if win.Scope == store.MaintenanceScopeAll {
			status, msg = http.StatusForbidden, "muting alerts for everything needs the root ability"
		}
		writeError(w, status, msg)
		return false
	}
	win.Target = target.id
	if err := rt.windowSilencer().Open(r.Context(), *win, now); err != nil {
		rt.internalError(w, "silence alerts for maintenance window", err)
		return false
	}
	return true
}

// liftWindowSilence is best effort: the maintenance tick lifts what is left.
func (rt *Router) liftWindowSilence(ctx context.Context, windowID string, now time.Time) {
	sl := rt.windowSilencer()
	if sl == nil {
		return
	}
	if err := sl.Lift(context.WithoutCancel(ctx), windowID, now); err != nil {
		rt.logger.Warn("api: window silence not lifted, the next maintenance tick retries", slog.String("window_id", windowID), slog.String("error", err.Error()))
	}
}

// decorateWindows adds who owns each window and whether it mutes alerts. A failed read leaves the
// fields out instead of failing the list.
func (rt *Router) decorateWindows(ctx context.Context, list []scheduledMaintenanceResource, now time.Time) {
	if len(list) == 0 {
		return
	}
	domains, err := rt.scheduledMaintenance.MaintenanceWindowDomains(ctx)
	if err != nil {
		rt.logger.Warn("api: maintenance window domains", slog.String("error", err.Error()))
	}
	var silenced map[string]bool
	if sl := rt.windowSilencer(); sl != nil {
		if silenced, err = sl.Silenced(ctx, now); err != nil {
			rt.logger.Warn("api: maintenance window silences", slog.String("error", err.Error()))
		}
	}
	for i := range list {
		list[i].LinkedDomain = domains[list[i].ID]
		if silenced != nil && list[i].State != maintenance.StateEnded {
			list[i].SilenceAlerts = ptrTo(silenced[list[i].ID])
		}
	}
}

func (rt *Router) invalidateStatusPage() {
	if rt.statusView != nil {
		rt.statusView.Invalidate()
	}
}
