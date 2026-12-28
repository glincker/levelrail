package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/hostkernel"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const defaultKernelWindow = 24 * time.Hour

// readKernelLog is swapped in tests.
var readKernelLog = hostkernel.Read

type kernelEventResource struct {
	hostkernel.Event
	Container string `json:"container,omitempty"`
	App       string `json:"app,omitempty"`
}

type kernelEventsResource struct {
	Available bool                  `json:"available"`
	Reason    string                `json:"reason,omitempty"`
	Since     time.Time             `json:"since"`
	Events    []kernelEventResource `json:"events"`
}

func (rt *Router) registerKernelEventRoutes(mux *http.ServeMux) {
	// ref: f47452222dc8
	// Kernel faults of this server: OOM kills, disk errors and read-only remounts.
	mux.HandleFunc("GET /api/v1/system/kernel-events", rt.requireAbility(AbilityRoot, rt.handleGetSystemKernelEvents))
	// The same for one server.
	mux.HandleFunc("GET /api/v1/nodes/{id}/kernel-events", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleGetNodeKernelEvents))
}

func (rt *Router) kernelEvents(ctx context.Context) kernelEventsResource {
	window := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyHostKernelWindow)
	if window <= 0 {
		window = defaultKernelWindow
	}
	rep := readKernelLog(time.Now().Add(-window))
	out := kernelEventsResource{Available: rep.Available, Reason: rep.Reason, Since: rep.Since, Events: []kernelEventResource{}}
	for _, e := range rep.Events {
		out.Events = append(out.Events, kernelEventResource{Event: e})
	}
	rt.nameKernelContainers(ctx, out.Events)
	return out
}

// nameKernelContainers ties an OOM kill to a container and app while that
// container still exists. A removed container keeps only its process name.
func (rt *Router) nameKernelContainers(ctx context.Context, events []kernelEventResource) {
	if rt.containers == nil || rt.apps == nil || len(events) == 0 {
		return
	}
	containers, err := rt.containers.ListByPrefix(ctx, "")
	if err != nil {
		rt.logger.Warn("api: kernel events: list containers failed", slog.String("error", err.Error()))
		return
	}
	apps, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		rt.logger.Warn("api: kernel events: list apps failed", slog.String("error", err.Error()))
		return
	}
	for i := range events {
		id := events[i].ContainerID
		if id == "" {
			continue
		}
		for _, c := range containers {
			if !strings.HasPrefix(c.ID, id) {
				continue
			}
			events[i].Container = c.Name
			for _, a := range apps {
				if application.OwnsContainer(a.Name, c.Name) {
					events[i].App = a.Name
					break
				}
			}
			break
		}
	}
}

func (rt *Router) handleGetSystemKernelEvents(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, rt.kernelEvents(r.Context()))
}

func (rt *Router) handleGetNodeKernelEvents(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	n, err := rt.nodes.GetNode(r.Context(), id)
	if errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: kernel events: load node failed", err, slog.String("node_id", id))
		return
	}
	if !rt.isLocalNodeRecord(n) {
		writeJSON(w, http.StatusOK, kernelEventsResource{
			Reason: "the server agent does not report kernel faults yet", Events: []kernelEventResource{},
		})
		return
	}
	writeJSON(w, http.StatusOK, rt.kernelEvents(r.Context()))
}

// kernelAttentionItems is computed live, so an item clears once its event ages out of the window.
func (rt *Router) kernelAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	var items []attention.Item
	seen := map[string]bool{}
	for _, e := range rt.kernelEvents(r.Context()).Events {
		it := attention.HostKernelItem(attention.HostKernelFault{
			NodeID: rt.localNodeID, NodeName: "this server", Cause: e.Kind,
			App: e.App, Container: e.Container, Process: e.Process, Device: e.Device, Count: e.Count,
		})
		if !seen[it.ID] { // events are newest first
			seen[it.ID] = true
			items = append(items, it)
		}
	}
	return items
}
