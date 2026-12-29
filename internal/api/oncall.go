package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/oncall"
	"github.com/glincker/levelrail/internal/store"
)

type onCallStore interface {
	ListOnCallSchedules(ctx context.Context) ([]store.OnCallSchedule, error)
	GetOnCallSchedule(ctx context.Context, id string) (*store.OnCallSchedule, error)
	SaveOnCallSchedule(ctx context.Context, s store.OnCallSchedule) error
	DeleteOnCallSchedule(ctx context.Context, id string) error
	AddOnCallOverride(ctx context.Context, scheduleID string, o store.OnCallOverride) error
	DeleteOnCallOverride(ctx context.Context, scheduleID, id string) error
}

type onCallScheduleRequest struct {
	Name             string          `json:"name"`
	Timezone         string          `json:"timezone"`
	Handoff          string          `json:"handoff"`
	HandoffWeekday   int             `json:"handoff_weekday"`
	HandoffTime      string          `json:"handoff_time"`
	StartDate        string          `json:"start_date"`
	App              string          `json:"app"`
	DefaultChannelID string          `json:"default_channel_id"`
	Members          []oncall.Member `json:"members"`
	Steps            []oncall.Step   `json:"steps"`
	Enabled          *bool           `json:"enabled,omitempty"`
}

type onCallOverrideRequest struct {
	UserID    string    `json:"user_id"`
	ChannelID string    `json:"channel_id"`
	StartsAt  time.Time `json:"starts_at"`
	EndsAt    time.Time `json:"ends_at"`
}

// onCallNow is the answer for one schedule at the current time.
type onCallNow struct {
	ScheduleID string `json:"schedule_id"`
	Schedule   string `json:"schedule"`
	oncall.Who
}

func (rt *Router) onCall(w http.ResponseWriter) (onCallStore, bool) {
	// ref: d22fbc4acc56
	s, ok := rt.apps.(onCallStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "on-call schedules are not configured on this control plane")
		return nil, false
	}
	return s, true
}

func (rt *Router) buildOnCallSchedule(w http.ResponseWriter, r *http.Request, req onCallScheduleRequest) (store.OnCallSchedule, bool) {
	s := oncall.Schedule{Name: req.Name, Timezone: req.Timezone, Handoff: req.Handoff, HandoffWeekday: req.HandoffWeekday,
		HandoffTime: req.HandoffTime, StartDate: req.StartDate, App: req.App, DefaultChannelID: req.DefaultChannelID,
		Members: req.Members, Steps: req.Steps, Enabled: req.Enabled == nil || *req.Enabled}
	if s.Timezone == "" {
		s.Timezone = "UTC"
	}
	if s.Handoff == "" {
		s.Handoff = oncall.HandoffWeekly
	}
	if s.HandoffTime == "" {
		s.HandoffTime = "09:00"
	}
	if s.StartDate == "" {
		s.StartDate = time.Now().UTC().Format("2006-01-02")
	}
	if s.Members == nil {
		s.Members = []oncall.Member{}
	}
	if s.Steps == nil {
		s.Steps = []oncall.Step{}
	}
	if err := s.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return store.OnCallSchedule{}, false
	}
	for _, id := range append([]string{s.DefaultChannelID}, channelIDs(s)...) {
		if id == "" || rt.notificationChannels == nil {
			continue
		}
		if _, err := rt.notificationChannels.GetNotificationChannel(r.Context(), id); err != nil {
			writeError(w, http.StatusBadRequest, "unknown channel_id "+id)
			return store.OnCallSchedule{}, false
		}
	}
	return oncall.ToStore(s), true
}

func channelIDs(s oncall.Schedule) []string {
	var out []string
	for _, m := range s.Members {
		out = append(out, m.ChannelID)
	}
	for _, st := range s.Steps {
		out = append(out, st.ChannelID)
	}
	return out
}

func onCallID(prefix string) (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(b), nil
}

func (rt *Router) handleListOnCallSchedules(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.onCall(w)
	if !ok {
		return
	}
	list, err := s.ListOnCallSchedules(r.Context())
	if err != nil {
		rt.internalError(w, "api: list on-call schedules", err)
		return
	}
	if list == nil {
		list = []store.OnCallSchedule{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (rt *Router) handleCreateOnCallSchedule(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.onCall(w)
	if !ok {
		return
	}
	var req onCallScheduleRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.App != "" && (!rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusBadRequest, "unknown app"), appRef(req.App)) || !rt.authorizeAgentRefs(w, r, appRef(req.App))) {
		return
	}
	sched, ok := rt.buildOnCallSchedule(w, r, req)
	if !ok {
		return
	}
	id, err := onCallID("oc_")
	if err != nil {
		rt.internalError(w, "api: create on-call schedule: id", err)
		return
	}
	sched.ID, sched.CreatedBy = id, rt.pipelineActor(r)
	if err := s.SaveOnCallSchedule(r.Context(), sched); err != nil {
		rt.internalError(w, "api: create on-call schedule", err)
		return
	}
	saved, err := s.GetOnCallSchedule(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: create on-call schedule: reload", err)
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (rt *Router) handleGetOnCallSchedule(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.onCall(w)
	if !ok {
		return
	}
	got, err := s.GetOnCallSchedule(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrOnCallNotFound) {
		writeError(w, http.StatusNotFound, "unknown schedule")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get on-call schedule", err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func (rt *Router) handleUpdateOnCallSchedule(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.onCall(w)
	if !ok {
		return
	}
	existing, err := s.GetOnCallSchedule(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrOnCallNotFound) {
		writeError(w, http.StatusNotFound, "unknown schedule")
		return
	}
	if err != nil {
		rt.internalError(w, "api: update on-call schedule", err)
		return
	}
	var req onCallScheduleRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.App != "" && (!rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusBadRequest, "unknown app"), appRef(req.App)) || req.App != existing.App && !rt.authorizeAgentRefs(w, r, appRef(req.App))) {
		return
	}
	sched, ok := rt.buildOnCallSchedule(w, r, req)
	if !ok {
		return
	}
	sched.ID, sched.CreatedBy, sched.CreatedAt = existing.ID, existing.CreatedBy, existing.CreatedAt
	if err := s.SaveOnCallSchedule(r.Context(), sched); err != nil {
		rt.internalError(w, "api: update on-call schedule", err)
		return
	}
	saved, err := s.GetOnCallSchedule(r.Context(), existing.ID)
	if err != nil {
		rt.internalError(w, "api: update on-call schedule: reload", err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (rt *Router) handleDeleteOnCallSchedule(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.onCall(w)
	if !ok {
		return
	}
	err := s.DeleteOnCallSchedule(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrOnCallNotFound) {
		writeError(w, http.StatusNotFound, "unknown schedule")
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete on-call schedule", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (rt *Router) handleOnCallNow(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.onCall(w)
	if !ok {
		return
	}
	list, err := s.ListOnCallSchedules(r.Context())
	if err != nil {
		rt.internalError(w, "api: on-call now", err)
		return
	}
	want, now := r.URL.Query().Get("schedule"), time.Now().UTC()
	out := []onCallNow{}
	for _, sc := range list {
		if !sc.Enabled || (want != "" && want != sc.ID && want != sc.Name) {
			continue
		}
		who, err := oncall.FromStore(sc).WhoIsOn(now)
		if err != nil {
			continue
		}
		out = append(out, onCallNow{ScheduleID: sc.ID, Schedule: sc.Name, Who: who})
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleAddOnCallOverride(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.onCall(w)
	if !ok {
		return
	}
	var req onCallOverrideRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.UserID == "" || req.StartsAt.IsZero() || !req.EndsAt.After(req.StartsAt) {
		writeError(w, http.StatusBadRequest, "user_id, starts_at and a later ends_at are required")
		return
	}
	id, err := onCallID("ov_")
	if err != nil {
		rt.internalError(w, "api: add on-call override: id", err)
		return
	}
	o := store.OnCallOverride{ID: id, UserID: req.UserID, ChannelID: req.ChannelID, StartsAt: req.StartsAt.UTC(), EndsAt: req.EndsAt.UTC(), CreatedBy: rt.pipelineActor(r)}
	err = s.AddOnCallOverride(r.Context(), r.PathValue("id"), o)
	if errors.Is(err, store.ErrOnCallNotFound) {
		writeError(w, http.StatusNotFound, "unknown schedule")
		return
	}
	if err != nil {
		rt.internalError(w, "api: add on-call override", err)
		return
	}
	writeJSON(w, http.StatusCreated, o)
}

func (rt *Router) handleDeleteOnCallOverride(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.onCall(w)
	if !ok {
		return
	}
	err := s.DeleteOnCallOverride(r.Context(), r.PathValue("id"), r.PathValue("override_id"))
	if errors.Is(err, store.ErrOnCallNotFound) {
		writeError(w, http.StatusNotFound, "unknown override")
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete on-call override", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
