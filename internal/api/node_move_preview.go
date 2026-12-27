package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/dbstats"
	"github.com/glincker/levelrail/internal/nodemove"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

type movePreviewResource struct {
	Kind          string   `json:"kind"`
	Resource      string   `json:"resource"`
	FromNodeID    string   `json:"from_node_id"`
	ToNodeID      string   `json:"to_node_id"`
	Stateful      bool     `json:"stateful"`
	Volumes       []string `json:"volumes"`
	Method        string   `json:"method,omitempty"`
	ImageTransfer string   `json:"image_transfer,omitempty"`
	Downtime      bool     `json:"downtime"`
	DataSizeBytes *int64   `json:"data_size_bytes,omitempty"`
	Allowed       bool     `json:"allowed"`
	Refusal       string   `json:"refusal,omitempty"`
	// Retryable marks a refusal the real move would keep retrying, such as an unreachable node.
	Retryable bool `json:"retryable,omitempty"`
	// Remedy is the next CLI command to run for a refusal.
	Remedy string `json:"remedy,omitempty"`
}

// moveRemedies pairs a phrase of a refusal with the command that gets past it; first match wins.
// <name> and <node> are filled in from the preview.
var moveRemedies = []struct{ phrase, command string }{
	{"unprotect it first", "apps unprotect <name>"},
	{"already being moved", "nodes moves"},
	{"already on that node", "nodes list"},
	{"is cordoned", "nodes uncordon <node>"},
	{"not reachable", "nodes doctor <node>"},
	{"offline", "nodes doctor <node>"},
	{"CPU type of the", "nodes doctor <node>"},
	{"is built for", "nodes list"},
	{"mesh networking", "nodes mesh"},
	{"read copies", "databases copies list <name>"},
	{"read copy was promoted", "backups trigger <name>"},
	{"objects a logical move would lose", "backups trigger <name>"},
	{"not portable between CPU", "backups trigger <name>"},
	{"point in time recovery", "pitr disable <name>"},
	{"public access", "databases public-access clear <name>"},
	{"it is stopped and a dump", "databases start <name>"},
	{"an upgrade is running", "databases get <name>"},
	{"not available yet", "databases branch show <name>"},
	{"last release", "apps deploy <name>"},
	{"host directories", "apps get <name>"},
	{"no longer exists", "<kind>s list"},
}

// moveRemedy is the next command for a refused move; an unknown refusal points at the servers.
func moveRemedy(kind, name, toNodeID, refusal string) string {
	if refusal == "" {
		return ""
	}
	command := "nodes list"
	for _, r := range moveRemedies {
		if strings.Contains(refusal, r.phrase) {
			command = r.command
			break
		}
	}
	if toNodeID == "" {
		// The local server has no id to name, so list the servers instead.
		if strings.Contains(command, "<node>") {
			command = "nodes list"
		}
	}
	return "levelrail-cli " + strings.NewReplacer("<kind>", kind, "<name>", name, "<node>", toNodeID).Replace(command)
}

// handlePreviewMove handles GET /apps/{name}/move/preview and the database twin: the checks of the
// real move and its preflight, without storing, stopping or reserving anything.
func (rt *Router) handlePreviewMove(kind string) http.HandlerFunc {
	// ref: 9fb243061c1a
	return func(w http.ResponseWriter, r *http.Request) {
		if !rt.requireMultiNode(w) {
			return
		}
		if rt.execRuntime == nil {
			writeError(w, http.StatusNotImplemented, "node moves need node runtimes, which this control plane does not have")
			return
		}
		name := r.PathValue("name")
		out, err := rt.previewMoveFor(w, r, kind, name, r.URL.Query().Get("node_id"))
		if err != nil {
			rt.writeMovePlanError(w, kind, name, "api: preview move failed", err)
			return
		}
		writeJSON(w, http.StatusOK, out)
	}
}

// previewMoveFor is one dry run. A refusal is part of the result, not an error.
func (rt *Router) previewMoveFor(w http.ResponseWriter, r *http.Request, kind, name, nodeID string) (movePreviewResource, error) {
	plan, err := rt.planMove(w, r, kind, name, nodeID, true)
	var refused *moveRefusal
	if err != nil && !errors.As(err, &refused) {
		return movePreviewResource{}, err
	}
	volumes := plan.volumes
	if volumes == nil {
		volumes = []string{}
	}
	out := movePreviewResource{
		Kind: kind, Resource: name, FromNodeID: plan.from, ToNodeID: plan.to, Volumes: volumes,
		Stateful: kind == store.NodeMoveKindDatabase || len(volumes) > 0,
	}
	if refused != nil {
		out.Refusal = refused.msg
	} else if err := rt.previewPreflight(r.Context(), &out, plan); err != nil {
		return out, err
	}
	out.Allowed = out.Refusal == ""
	out.Remedy = moveRemedy(kind, name, out.ToNodeID, out.Refusal)
	if out.Stateful {
		out.DataSizeBytes = rt.knownDataSize(r.Context(), kind, name, volumes)
	}
	return out, nil
}

// previewPreflight fills in the refusal the started move would hit, and how it would run.
func (rt *Router) previewPreflight(ctx context.Context, out *movePreviewResource, plan movePlan) error {
	running, err := rt.multiNode.store.ListNodeMoves(ctx, store.NodeMoveFilter{Kind: out.Kind, Resource: out.Resource, Status: store.NodeMoveStatusRunning, Limit: 1})
	if err != nil {
		return fmt.Errorf("list running moves: %w", err)
	}
	if len(running) > 0 {
		out.Refusal = out.Kind + " is already being moved"
		return nil
	}
	exec := &moveExecutor{rt: rt, dry: true}
	if err := exec.Preflight(ctx, store.NodeMove{
		Kind: out.Kind, Resource: out.Resource, FromNodeID: plan.from, ToNodeID: plan.to, Stateful: out.Stateful, Volumes: plan.volumes,
	}); err != nil {
		out.Refusal, out.Retryable = err.Error(), !nodemove.IsPermanent(err)
		return nil
	}
	facts := core.MovePreviewFacts{
		Stateful: out.Stateful, DataMethod: plan.method, HasImage: true,
		TargetRemote: !exec.sameNode(plan.to, rt.localNodeID),
	}
	if out.Kind == store.NodeMoveKindApp {
		svc, err := rt.apps.GetDesiredService(ctx, out.Resource)
		if err != nil {
			return err
		}
		facts.HasImage, facts.BuiltHere = svc.Image != "", svc.LocalImageID() != ""
	}
	p := core.MovePreviews().DecideMovePreview(facts)
	out.Method, out.ImageTransfer, out.Downtime = p.Method, p.ImageTransfer, p.Downtime
	return nil
}

// knownDataSize sums the latest sampled sizes, nil unless every part has a sample.
func (rt *Router) knownDataSize(ctx context.Context, kind, name string, volumes []string) *int64 {
	if rt.telemetry == nil {
		return nil
	}
	now := time.Now().UTC()
	from := now.Add(-dbAlertTrendWindow)
	latest := func(samples []telemetry.Sample, err error) (int64, bool) {
		if err != nil || len(samples) == 0 {
			return 0, false
		}
		return int64(samples[len(samples)-1].Value), true
	}
	if kind == store.NodeMoveKindDatabase {
		if n, ok := latest(rt.telemetry.QueryMetrics(ctx, dbstats.ResourceID(name), telemetry.MetricDBSizePrefix+name, from, now)); ok {
			return &n
		}
		return nil
	}
	var total int64
	for _, v := range volumes {
		n, ok := latest(alerting.VolumeSizeHistory(ctx, rt.telemetry, name+"/"+v, from, now))
		if !ok {
			return nil
		}
		total += n
	}
	return &total
}
