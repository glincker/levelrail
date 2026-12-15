package api

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/incident"
)

const incidentTimelineDefaultWindow = "6h"

type incidentTimelineResponse struct {
	App           string                   `json:"app"`
	From          time.Time                `json:"from"`
	To            time.Time                `json:"to"`
	Entries       []incident.TimelineEntry `json:"entries"`
	ProbableCause *incident.TimelineEntry  `json:"probable_cause,omitempty"`
}

// handleGetIncidentTimeline handles GET /api/v1/apps/{name}/incident-timeline: alerts,
// deploys, app events and node status changes in one window, oldest first.
func (rt *Router) handleGetIncidentTimeline(w http.ResponseWriter, r *http.Request) {
	// ref: 0427c3ad6738
	name := r.PathValue("name")
	ctx := r.Context()
	now := time.Now().UTC()
	q := r.URL.Query()
	from, err := parseWindowTime(firstNonEmpty(q.Get("from"), incidentTimelineDefaultWindow), now)
	if err != nil {
		writeError(w, http.StatusBadRequest, "from "+err.Error())
		return
	}
	to := now
	if raw := q.Get("to"); raw != "" {
		if to, err = parseWindowTime(raw, now); err != nil {
			writeError(w, http.StatusBadRequest, "to "+err.Error())
			return
		}
	}
	if !to.After(from) {
		writeError(w, http.StatusBadRequest, "to must be after from")
		return
	}
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	var all []incident.TimelineEntry
	if s := rt.appEvents(); s != nil {
		if evs, err := s.ListAppEvents(ctx, name, nil, from, nil, 500); err == nil {
			for _, e := range evs {
				all = append(all, incident.TimelineEntry{At: e.CreatedAt.UTC(), Source: incident.TimelineEvent, Title: e.Title, Detail: e.Detail})
			}
		} else {
			rt.logger.Warn("api: incident timeline events failed", slog.String("app", name), slog.String("error", err.Error()))
		}
	}
	if attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, name); err == nil {
		for _, a := range attempts {
			all = append(all, incident.TimelineEntry{At: a.StartedAt.UTC(), Source: incident.TimelineDeploy, Title: "Deploy " + a.Status, Detail: a.Image})
		}
	}
	if rt.incidents != nil {
		if list, err := rt.incidents.ListAlertIncidents(ctx, from); err == nil {
			for _, i := range list {
				if _, app, _ := incident.ParseAlertRef(i.SourceRef); app == name {
					all = append(all, incident.TimelineEntry{At: i.StartsAt.UTC(), Source: incident.TimelineAlert, Title: i.Title, Detail: i.InternalState})
				}
			}
		}
	}
	if lister, ok := rt.nodes.(nodeStatusEventLister); ok && svc.NodeID != "" {
		if evs, err := lister.ListNodeStatusEvents(ctx, svc.NodeID, 200); err == nil {
			for _, e := range evs {
				all = append(all, incident.TimelineEntry{At: e.CreatedAt.UTC(), Source: incident.TimelineNode, Title: "Node " + string(e.ToStatus), Detail: svc.NodeID})
			}
		}
	}
	entries, probable := incident.BuildTimeline(all, from, to)
	if entries == nil {
		entries = []incident.TimelineEntry{}
	}
	writeJSON(w, http.StatusOK, incidentTimelineResponse{App: name, From: from, To: to, Entries: entries, ProbableCause: probable})
}
