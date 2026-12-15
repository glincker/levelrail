package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// dockerEventResource is the whitelisted wire shape: no env, labels or ids that could carry secrets.
type dockerEventResource struct {
	Time     string `json:"time"`
	Type     string `json:"type"`
	Action   string `json:"action"`
	Name     string `json:"name"`
	App      string `json:"app,omitempty"`
	Node     string `json:"node,omitempty"`
	ExitCode *int   `json:"exit_code,omitempty"`
	// Dropped counts events skipped by the rate cap or a full buffer since the last one sent.
	Dropped int `json:"dropped,omitempty"`
}

const dockerEventTypeContainer = "container"

// dockerEventApp maps a container name to the app whose name prefixes it (longest wins), empty when none.
func dockerEventApp(name string, apps []string) string {
	// ref: 305f3a1d79b8
	best := ""
	for _, a := range apps {
		if strings.HasPrefix(name, a+"-") && len(a) > len(best) {
			best = a
		}
	}
	return best
}

func (rt *Router) dockerEventApps(ctx context.Context) []string {
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(services))
	for _, s := range services {
		out = append(out, s.Name)
	}
	return out
}

// handleDockerEvents handles GET /api/v1/system/docker/events as SSE. AbilityRoot: raw daemon activity is fleet wide.
// The node query picks a connected agent, empty is this control plane's own daemon.
func (rt *Router) handleDockerEvents(w http.ResponseWriter, r *http.Request) {
	if rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "docker events are not configured on this control plane")
		return
	}
	node := r.URL.Query().Get("node")
	appFilter := r.URL.Query().Get("app")
	runtime, err := rt.execRuntime(node)
	if err != nil {
		writeError(w, http.StatusBadGateway, "node is not reachable")
		return
	}
	ctx := r.Context()
	feed, feedErr := runtime.Events(ctx)
	settings := rt.changesSettings()
	perSecond := settings.Limit(ctx, runtimesettings.KeyDockerEventsMaxPerSecond)
	buffer := settings.Limit(ctx, runtimesettings.KeyDockerEventsBuffer)

	defer footprint.Stream(ctx, "stream:docker events")()
	flusher, ok := rt.startLiveSSE(w, r)
	if !ok {
		return
	}
	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	// A reader goroutine keeps the daemon channel drained so a slow client never stalls it.
	queue := make(chan docker.Event, buffer)
	var dropped int
	droppedCh := make(chan int, 1)
	go func() {
		defer close(queue)
		for ev := range feed {
			select {
			case queue <- ev:
			default:
				select {
				case droppedCh <- 1:
				default:
				}
			}
		}
	}()

	apps := rt.dockerEventApps(ctx)
	beat := time.NewTicker(rt.changesHeartbeat(ctx))
	defer beat.Stop()
	window, sent := time.Now(), 0
	for {
		select {
		case <-ctx.Done():
			return
		case err := <-feedErr:
			if err != nil {
				_, _ = fmt.Fprint(w, "event: error\ndata: {\"error\":\"docker event stream ended\"}\n\n")
				flusher.Flush()
			}
			return
		case n := <-droppedCh:
			dropped += n
		case <-beat.C:
			apps = rt.dockerEventApps(ctx)
			_, _ = fmt.Fprint(w, ": keep-alive\n\n")
			flusher.Flush()
		case ev, open := <-queue:
			if !open {
				return
			}
			app := dockerEventApp(ev.ContainerName, apps)
			if appFilter != "" && app != appFilter {
				continue
			}
			if now := time.Now(); now.Sub(window) >= time.Second {
				window, sent = now, 0
			}
			if sent >= perSecond {
				dropped++
				continue
			}
			sent++
			out := dockerEventResource{
				Time: ev.Time.UTC().Format(time.RFC3339Nano), Type: dockerEventTypeContainer, Action: string(ev.Action),
				Name: ev.ContainerName, App: app, Node: node, Dropped: dropped,
			}
			dropped = 0
			if ev.HasExitCode {
				code := ev.ExitCode
				out.ExitCode = &code
			}
			data, err := json.Marshal(out)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
		}
	}
}
