package api

import (
	"context"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// kernelStopWindow is how close a kernel fault must be to the exit to be linked to it.
const kernelStopWindow = 2 * time.Minute

// kernelFaultAt describes a fault of this server near finished that is the app's own or a disk
// fault. Other apps' names and devices are left out: the reader may not see them.
func (rt *Router) kernelFaultAt(ctx context.Context, app string, finished time.Time) string {
	// ref: a6b08901daf1
	if finished.IsZero() {
		return ""
	}
	for _, e := range rt.kernelEvents(ctx).Events {
		if e.At.Sub(finished).Abs() > kernelStopWindow {
			continue
		}
		if e.App == app || e.ContainerID == "" && e.Device != "" {
			return "The kernel logged " + strings.ReplaceAll(e.Kind, "_", " ") + " at " + e.At.UTC().Format(time.RFC3339) + "."
		}
	}
	return ""
}

// providerOutageNote names the connected providers that announce a problem, or "".
func (rt *Router) providerOutageNote(ctx context.Context) string {
	_, list := rt.providerStatuses(ctx)
	var parts []string
	for _, s := range list {
		if s.Degraded() {
			parts = append(parts, s.Provider+": "+s.Description)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "Announced provider problems: " + strings.Join(parts, "; ")
}

// incidentProviderNote is a read-time internal note on an open incident; nothing is stored.
func (rt *Router) incidentProviderNote(ctx context.Context, inc store.InternalStatusIncident) (incidentTimelineResource, bool) {
	if inc.InternalState == store.IncidentStateResolved {
		return incidentTimelineResource{}, false
	}
	note := rt.providerOutageNote(ctx)
	return incidentTimelineResource{Status: inc.Status, Body: note, Visibility: store.UpdateVisibilityInternal, Author: "provider status", CreatedAt: time.Now().UTC()}, note != ""
}
