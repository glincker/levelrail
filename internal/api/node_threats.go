package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/threat"
)

const (
	threatActionStop    = "stop"
	threatActionIsolate = "isolate"
)

// WithThreatScan enables hijacked process detection on this host.
func WithThreatScan(svc *threat.Service) Option {
	// ref: 8d9700382d23
	return func(rt *Router) { rt.threats = svc }
}

// ThreatRules reads the threat.* settings on every scan.
func ThreatRules(s *runtimesettings.Service) func(context.Context) (threat.Rules, bool) {
	list := func(v string) []string {
		return strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' })
	}
	return func(ctx context.Context) (threat.Rules, bool) {
		r := threat.Rules{
			CPUPercent: float64(s.Int(ctx, runtimesettings.KeyThreatCPUPercent)),
			MinRuntime: s.Duration(ctx, runtimesettings.KeyThreatMinRuntime),
			MinerNames: list(s.String(ctx, runtimesettings.KeyThreatMinerNames)),
		}
		for _, p := range list(s.String(ctx, runtimesettings.KeyThreatPoolPorts)) {
			if n, err := strconv.Atoi(p); err == nil {
				r.PoolPorts = append(r.PoolPorts, n)
			}
		}
		return r, s.Bool(ctx, runtimesettings.KeyThreatEnabled)
	}
}

type threatResource struct {
	PID         int      `json:"pid"`
	Name        string   `json:"name"`
	Path        string   `json:"path,omitempty"`
	CPUPercent  float64  `json:"cpu_percent"`
	Reasons     []string `json:"reasons"`
	ContainerID string   `json:"container_id,omitempty"`
	Container   string   `json:"container,omitempty"`
}

type threatsResource struct {
	Supported bool             `json:"supported"`
	Threats   []threatResource `json:"threats"`
}

type threatActionRequest struct {
	ContainerID string `json:"container_id"`
	Action      string `json:"action"`
}

func (rt *Router) registerThreatRoutes(mux *http.ServeMux) {
	// Processes on the server that look hijacked; command lines are never returned.
	mux.HandleFunc("GET /api/v1/nodes/{id}/threats", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleListNodeThreats))
	// Stops or cuts the network of a container the current scan flags.
	mux.HandleFunc("POST /api/v1/nodes/{id}/threats/actions", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleNodeThreatAction))
}

// threatNode reports whether the node is this host, the only one that can be scanned.
func (rt *Router) threatNode(w http.ResponseWriter, r *http.Request) (local, ok bool) {
	id := r.PathValue("id")
	if _, err := rt.nodes.GetNode(r.Context(), id); errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return false, false
	} else if err != nil {
		rt.internalError(w, "api: threats: load node failed", err, slog.String("node_id", id))
		return false, false
	}
	return rt.threats != nil && rt.isLocalNode(id), true
}

func (rt *Router) handleListNodeThreats(w http.ResponseWriter, r *http.Request) {
	local, ok := rt.threatNode(w, r)
	if !ok {
		return
	}
	res := threatsResource{Supported: local, Threats: []threatResource{}}
	if local {
		items, err := rt.threats.Findings(r.Context())
		if err != nil {
			rt.internalError(w, "api: threats: scan failed", err)
			return
		}
		for _, i := range items {
			res.Threats = append(res.Threats, threatResource{PID: i.PID, Name: i.Name, Path: i.Path, CPUPercent: i.CPUPercent, Reasons: i.Reasons, ContainerID: i.ContainerID, Container: i.Container})
		}
	}
	writeJSON(w, http.StatusOK, res)
}

func (rt *Router) handleNodeThreatAction(w http.ResponseWriter, r *http.Request) {
	local, ok := rt.threatNode(w, r)
	if !ok {
		return
	}
	if !local {
		writeError(w, http.StatusNotImplemented, "threat actions work on the control plane server only")
		return
	}
	req, ok := decodeJSON[threatActionRequest](w, r, 1<<10)
	if !ok {
		return
	}
	var err error
	switch req.Action {
	case threatActionStop:
		err = rt.threats.Stop(r.Context(), req.ContainerID)
	case threatActionIsolate:
		err = rt.threats.Isolate(r.Context(), req.ContainerID)
	default:
		writeError(w, http.StatusBadRequest, "action must be stop or isolate")
		return
	}
	if errors.Is(err, threat.ErrNotFlagged) {
		writeError(w, http.StatusConflict, "that container is not flagged by the current scan")
		return
	}
	if err != nil {
		rt.internalError(w, "api: threats: action failed", err, slog.String("action", req.Action))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "done"})
}

// threatAttentionItems raises flagged processes for instance admins.
func (rt *Router) threatAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if rt.threats == nil || !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	found, err := rt.threats.Findings(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: threat scan failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, f := range found {
		subject := f.Container
		if subject == "" {
			subject = f.Name
		}
		items = append(items, feedItem(attention.Warning, attention.KindThreat, subject,
			"Process "+f.Name+" looks like a crypto miner.", map[string]string{"pid": strconv.Itoa(f.PID)}))
	}
	return items
}
