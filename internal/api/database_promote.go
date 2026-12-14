package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// AuditActionDatabasePromoteRequest is the audit action of a recorded replica promotion request.
const AuditActionDatabasePromoteRequest = "database.replica_promote_request"

// databasePromoteStore is what promotion needs beyond the copy store; a fake without it answers 501.
type databasePromoteStore interface {
	GetDatabaseFence(ctx context.Context, name string) (*store.DatabaseFence, error)
	OpenDatabasePromotion(ctx context.Context, name string) (*store.DatabasePromotion, error)
	CreateDatabasePromotion(ctx context.Context, p store.DatabasePromotion) error
}

type promoteReplicaRequest struct {
	// FenceProof states what is known about the current writer: holder-stopped or holder-lost.
	FenceProof string `json:"fence_proof"`
	// DryRun runs the preflight only and records nothing.
	DryRun bool `json:"dry_run,omitempty"`
}

type promoteCheck struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

type promoteReplicaResponse struct {
	// Error summarizes the failed checks on a refused request.
	Error         string         `json:"error,omitempty"`
	Database      string         `json:"database"`
	NodeID        string         `json:"node_id"`
	Zone          string         `json:"zone,omitempty"`
	Ready         bool           `json:"ready"`
	DryRun        bool           `json:"dry_run"`
	LagSeconds    *int64         `json:"lag_seconds,omitempty"`
	MaxLagSeconds int            `json:"max_lag_seconds"`
	FenceEpoch    uint64         `json:"fence_epoch,omitempty"`
	PromotionID   string         `json:"promotion_id,omitempty"`
	Checks        []promoteCheck `json:"checks"`
}

// promotePreflight judges one replica without touching anything.
func promotePreflight(d *store.DesiredDatabase, copies []store.DatabaseCopy, nodeID, proof string, maxLag int, open *store.DatabasePromotion, onNode func(store.DatabaseCopy) store.DatabaseCopy) (promoteReplicaResponse, []promoteCheck) {
	// ref: d6ff4df50e49
	out := promoteReplicaResponse{Database: d.Name, NodeID: nodeID, MaxLagSeconds: maxLag}
	var checks []promoteCheck
	add := func(name string, ok bool, detail string) {
		checks = append(checks, promoteCheck{Name: name, OK: ok, Detail: detail})
	}

	add("engine", d.Engine == store.EnginePostgres, "only PostgreSQL replicas can be promoted")
	at := slices.IndexFunc(copies, func(c store.DatabaseCopy) bool { return onNode(c).NodeID == nodeID })
	switch {
	case at < 0:
		add("replica", false, "the database has no copy on that node")
	case copies[at].Role != store.DatabaseCopyReplica:
		add("replica", false, "that copy is already the primary")
	default:
		c := copies[at]
		out.Zone, out.LagSeconds = c.Zone, c.LagSeconds
		add("replica", true, "")
		add("state", c.State == store.DatabaseCopyStreaming || c.State == store.DatabaseCopyLagging, "the replica is "+c.State+", only streaming or lagging replicas can be promoted")
		switch {
		case c.LagSeconds == nil:
			add("lag", false, "the replication lag is unknown")
		case *c.LagSeconds > int64(maxLag):
			add("lag", false, fmt.Sprintf("replication lag is %ds, above the limit of %ds", *c.LagSeconds, maxLag))
		default:
			add("lag", true, fmt.Sprintf("replication lag is %ds, within %ds", *c.LagSeconds, maxLag))
		}
	}
	add("fence_proof", proof == string(store.FenceHolderStopped) || proof == string(store.FenceHolderLost),
		"fence_proof must be holder-stopped or holder-lost, the writer must not be able to write")
	add("no_open_promotion", open == nil, "a promotion of this database is already requested")
	out.Ready = !slices.ContainsFunc(checks, func(c promoteCheck) bool { return !c.OK })
	return out, checks
}

// handlePromoteDatabaseReplica checks that a read replica can take over as writer and records the audited promotion request.
func (rt *Router) handlePromoteDatabaseReplica(w http.ResponseWriter, r *http.Request) {
	var req promoteReplicaRequest
	if !decodeReq(w, r, &req) {
		return
	}
	d, copies, ok := rt.databaseForCopies(w, r)
	if !ok {
		return
	}
	ps, ok := rt.databases.(databasePromoteStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "replica promotion is not available on this control plane")
		return
	}
	nodeID := r.PathValue("node")
	rows, err := copies.ListDatabaseCopies(r.Context(), d.Name)
	if err != nil {
		rt.internalError(w, "api: promote replica: list copies failed", err, slog.String("name", d.Name))
		return
	}
	open, err := ps.OpenDatabasePromotion(r.Context(), d.Name)
	if err != nil {
		rt.internalError(w, "api: promote replica: read open request failed", err, slog.String("name", d.Name))
		return
	}
	maxLag := rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyDatabasePromoteMaxLagSeconds)
	res, checks := promotePreflight(d, rows, nodeID, req.FenceProof, maxLag, open, rt.onNode)
	res.Checks, res.DryRun = checks, req.DryRun
	if req.DryRun {
		writeJSON(w, http.StatusOK, res)
		return
	}
	if !res.Ready {
		res.Error = failedPromoteChecks(checks)
		writeJSON(w, http.StatusConflict, res)
		return
	}
	fence, err := ps.GetDatabaseFence(r.Context(), d.Name)
	if err == nil && fence == nil {
		err = errors.New("the database has no fence record")
	}
	if err != nil {
		rt.internalError(w, "api: promote replica: read fence failed", err, slog.String("name", d.Name))
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.internalError(w, "api: promote replica: id failed", err, slog.String("name", d.Name))
		return
	}
	actor := rt.accessActor(r)
	p := store.DatabasePromotion{ID: id, Database: d.Name, NodeID: nodeID, Zone: res.Zone, FenceProof: req.FenceProof,
		FenceEpoch: fence.Epoch, LagSeconds: res.LagSeconds, RequestedBy: actor.id}
	if err := ps.CreateDatabasePromotion(r.Context(), p); errors.Is(err, store.ErrDatabasePromotionOpen) {
		res.Ready = false
		res.Checks = append(res.Checks[:len(res.Checks)-1], promoteCheck{Name: "no_open_promotion", Detail: "a promotion of this database is already requested"})
		writeJSON(w, http.StatusConflict, res)
		return
	} else if err != nil {
		rt.internalError(w, "api: promote replica: record failed", err, slog.String("name", d.Name))
		return
	}
	res.PromotionID, res.FenceEpoch = id, fence.Epoch
	rt.auditOperatorEvent(r, AbilityRoot, AuditActionDatabasePromoteRequest, map[string]any{
		"database": d.Name, "node_id": nodeID, "zone": res.Zone, "fence_proof": req.FenceProof, "lag_seconds": res.LagSeconds, "promotion_id": id,
	})
	writeJSON(w, http.StatusAccepted, res)
}

// auditOperatorEvent saves one named audit row for an operator action that changes state.
func (rt *Router) auditOperatorEvent(r *http.Request, ability, action string, detail map[string]any) { //nolint:unparam // root only callers today, non-root operator actions will pass their own ability
	if rt.auditLog == nil {
		return
	}
	a := rt.accessActor(r)
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: operator audit id failed", slog.String("action", action), slog.String("error", err.Error()))
		return
	}
	raw, _ := json.Marshal(detail)
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: ability, Method: r.Method, Path: r.URL.Path, StatusCode: http.StatusOK,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action:     action, Detail: string(raw),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: operator audit failed", slog.String("action", action), slog.String("error", err.Error()))
	}
}

func failedPromoteChecks(checks []promoteCheck) string {
	var msg []string
	for _, c := range checks {
		if !c.OK {
			msg = append(msg, c.Name+": "+c.Detail)
		}
	}
	return "promotion refused: " + strings.Join(msg, "; ")
}
