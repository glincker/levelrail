package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/store"
)

// AuditActionNodeProvisionDestroy is the audit action for a user-requested server destroy.
const AuditActionNodeProvisionDestroy = "node.provision.destroy"

// nodeProvisionSettled reports statuses the live refresh must not touch again.
func nodeProvisionSettled(status string) bool {
	switch status {
	case store.NodeProvisionStatusReady, store.NodeProvisionStatusFailed,
		store.NodeProvisionStatusDestroying, store.NodeProvisionStatusDestroyed:
		return true
	}
	return false
}

// handleDestroyNodeProvision handles DELETE /api/v1/node-provisions/{id}.
// It deletes only the server id this control plane recorded at create time,
// never one found by name or listing, so it cannot touch foreign machines.
func (rt *Router) handleDestroyNodeProvision(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p, err := rt.nodeProvisions.GetNodeProvision(r.Context(), id)
	if errors.Is(err, store.ErrNodeProvisionNotFound) {
		writeError(w, http.StatusNotFound, "node provision not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: destroy node provision: load failed", err, slog.String("provision_id", id))
		return
	}
	if p.Status == store.NodeProvisionStatusDestroyed {
		writeJSON(w, http.StatusOK, toNodeProvisionResource(p))
		return
	}

	force := r.URL.Query().Get("force") == "true"
	done, fail := rt.destroyProvision(r.Context(), p, force)
	if fail != nil {
		if fail.Status == http.StatusBadGateway {
			rt.auditNodeProvisionDestroy(r, p, http.StatusBadGateway)
		}
		rt.writeProvisionFailure(w, p.Provider, fail)
		return
	}
	rt.auditNodeProvisionDestroy(r, done, http.StatusOK)
	writeJSON(w, http.StatusOK, toNodeProvisionResource(done))
}

// destroyProvision deletes only the server id recorded at create and marks the row destroyed. The handler and the build worker both call it.
func (rt *Router) destroyProvision(ctx context.Context, p store.NodeProvision, force bool) (store.NodeProvision, *provisionFailure) {
	id := p.ID
	if p.Status == store.NodeProvisionStatusCreating && p.ProviderServerID == "" {
		return p, provisionRefused(http.StatusConflict, "the server is still being created, retry the destroy shortly")
	}
	// With no id there is nothing to delete, so only confirm-gone may release the held budget.
	if p.ProviderServerID == "" && outcomeUnknownRow(p) {
		return p, provisionRefused(http.StatusConflict, "the create outcome is unknown and no server id was recorded, so destroy cannot tell whether a server exists. Run nodes provisions confirm-gone "+p.ID+"; if it asks for a console check, repeat it with force_console_checked (CLI: --force-console-checked)")
	}

	if !force {
		// A node matched only by name gates the delete, but its record is never removed on that guess.
		if busy, err := rt.provisionHasWorkloads(ctx, p); err != nil {
			return p, &provisionFailure{Status: http.StatusInternalServerError, Msg: "internal error", LogMsg: "api: destroy node provision: workload check failed", Err: err}
		} else if busy {
			return p, provisionRefused(http.StatusConflict, "the node still runs workloads, drain it or pass force=true")
		}
	}

	if p.ProviderServerID != "" {
		provisioner, ok, status, msg := rt.resolveProvisionerForRow(ctx, p)
		if !ok {
			return p, provisionRefused(status, msg)
		}
		prev, err := rt.markProvisionDestroying(ctx, p)
		if errors.Is(err, errProvisionStatusChanged) {
			return p, provisionRefused(http.StatusConflict, "the provision changed while destroying, retry the destroy")
		} else if err != nil {
			return p, &provisionFailure{Status: http.StatusInternalServerError, Msg: "internal error", LogMsg: "api: destroy node provision: mark destroying failed", Err: err}
		}
		if err := deleteRecordedServer(ctx, provisioner, p.ProviderServerID); err != nil {
			// The provider error can echo request detail, so only its status code is logged.
			rt.logger.Error("api: destroy node provision: provider delete failed", slog.String("provision_id", id), slog.String("provider", p.Provider), slog.Int("provider_status", providerErrorStatus(err)))
			rt.restoreAfterFailedDestroy(ctx, prev)
			return p, &provisionFailure{Status: http.StatusBadGateway, Msg: "the provider could not delete the server, retry the destroy", Err: err, ScopeCap: "instances.delete"}
		}
		rt.recordProviderCapabilityLearned(p.Provider, "instances.delete", nil)
	}

	now := time.Now()
	notCreating := func(c store.NodeProvision) bool {
		return c.Status != store.NodeProvisionStatusCreating || c.ProviderServerID != ""
	}
	if _, err := rt.transitionNodeProvision(ctx, id, notCreating, store.NodeProvisionStatusDestroyed, "", p.IPAddress, p.NodeID, ""); errors.Is(err, errProvisionStatusChanged) {
		return p, provisionRefused(http.StatusConflict, "the server is still being created, retry the destroy shortly")
	} else if err != nil {
		return p, &provisionFailure{Status: http.StatusInternalServerError, Msg: "internal error", LogMsg: "api: destroy node provision: record destroyed failed", Err: err}
	}
	if p.NodeID != "" {
		del := rt.nodes.DeleteNode
		// The server is gone, so a pending cleanup on it can never run.
		if f, ok := rt.nodes.(interface {
			DeleteNodeForce(ctx context.Context, id string) error
		}); ok {
			del = f.DeleteNodeForce
		}
		if err := del(ctx, p.NodeID); err != nil {
			rt.logger.Warn("api: destroy node provision: remove node record failed", slog.String("provision_id", id), slog.String("node_id", p.NodeID), slog.String("error", err.Error()))
		}
	}
	p.Status, p.UpdatedAt, p.FailureReason = store.NodeProvisionStatusDestroyed, now, ""
	return p, nil
}

// resolveProvisionerForRow uses the account that built the server, so a delete never goes to another account's credential.
// An elastic row without an account is refused rather than guessed.
func (rt *Router) resolveProvisionerForRow(ctx context.Context, p store.NodeProvision) (NodeProvisioner, bool, int, string) {
	if p.Elastic && p.AccountID == "" {
		return nil, false, http.StatusConflict, "the runner has no recorded cloud account, delete the server in the provider console"
	}
	return rt.resolveNodeProvisionerForAccount(ctx, p.Provider, p.AccountID)
}

// markProvisionDestroying returns the row as it was before the mark, so a failed delete can put it back.
func (rt *Router) markProvisionDestroying(ctx context.Context, p store.NodeProvision) (store.NodeProvision, error) {
	if p.Status == store.NodeProvisionStatusDestroying {
		return p, nil
	}
	prev := p
	notCreating := func(c store.NodeProvision) bool {
		prev = c
		return c.Status != store.NodeProvisionStatusDestroyed && (c.Status != store.NodeProvisionStatusCreating || c.ProviderServerID != "")
	}
	_, err := rt.transitionNodeProvision(ctx, p.ID, notCreating, store.NodeProvisionStatusDestroying, "", p.IPAddress, p.NodeID, "")
	return prev, err
}

// restoreAfterFailedDestroy puts back the status and reason from before the destroy: the server still bills, and only
// a failed row is retried by the leak sweep. It outlives the request, whose disconnect may be what failed the delete.
func (rt *Router) restoreAfterFailedDestroy(ctx context.Context, prev store.NodeProvision) {
	if prev.Status == store.NodeProvisionStatusDestroying {
		return
	}
	stillDestroying := func(c store.NodeProvision) bool { return c.Status == store.NodeProvisionStatusDestroying }
	_, err := rt.transitionNodeProvision(context.WithoutCancel(ctx), prev.ID, stillDestroying, prev.Status, "", prev.IPAddress, prev.NodeID, prev.FailureReason)
	if err != nil && !errors.Is(err, errProvisionStatusChanged) {
		rt.logger.Error("api: destroy node provision: restore status failed", slog.String("provision_id", prev.ID), slog.String("error", err.Error()))
	}
}

// retryStuckDestroy never forces: a live or loaded node keeps its server, and the row says why so the user can act.
// Writing the reason also moves UpdatedAt, which spaces out the next try.
func (rt *Router) retryStuckDestroy(ctx context.Context, p store.NodeProvision) {
	fail := rt.refuseLiveNode(ctx, p)
	if fail == nil {
		_, fail = rt.destroyProvision(ctx, p, false)
	}
	if fail == nil {
		rt.auditLeakedServerDelete(ctx, p)
		return
	}
	rt.logger.Warn("api: node provision: unfinished destroy not completed", slog.String("provision_id", p.ID), slog.String("reason", fail.Msg))
	stillDestroying := func(c store.NodeProvision) bool { return c.Status == store.NodeProvisionStatusDestroying }
	reason := "destroy did not finish: " + fail.Msg + ". Run destroy again, with force=true if the server should go anyway"
	_, err := rt.transitionNodeProvision(context.WithoutCancel(ctx), p.ID, stillDestroying, p.Status, "", p.IPAddress, p.NodeID, reason)
	if err != nil && !errors.Is(err, errProvisionStatusChanged) {
		rt.logger.Error("api: node provision: record unfinished destroy failed", slog.String("provision_id", p.ID), slog.String("error", err.Error()))
	}
}

// deleteRecordedServer treats a provider 404 as success so a retry after a
// half-finished destroy stays idempotent.
func deleteRecordedServer(ctx context.Context, p NodeProvisioner, serverID string) error {
	err := p.DeleteServer(ctx, serverID)
	var perr *provision.ProviderError
	if errors.As(err, &perr) && perr.Status == http.StatusNotFound {
		return nil
	}
	return err
}

func (rt *Router) provisionHasWorkloads(ctx context.Context, p store.NodeProvision) (bool, error) {
	nodeID, err := rt.provisionNodeID(ctx, p)
	if err != nil || nodeID == "" {
		return false, err
	}
	return rt.provisionedNodeHasWorkloads(ctx, nodeID)
}

func (rt *Router) provisionedNodeHasWorkloads(ctx context.Context, nodeID string) (bool, error) {
	svcs, err := rt.apps.ListDesiredServicesByNode(ctx, nodeID)
	if err != nil {
		return false, fmt.Errorf("list services: %w", err)
	}
	if len(svcs) > 0 {
		return true, nil
	}
	dbs, err := rt.databases.ListDesiredDatabasesByNode(ctx, nodeID)
	if err != nil {
		return false, fmt.Errorf("list databases: %w", err)
	}
	return len(dbs) > 0, nil
}

func (rt *Router) auditNodeProvisionDestroy(r *http.Request, p store.NodeProvision, status int) {
	if rt.auditLog == nil {
		return
	}
	a := rt.accessActor(r)
	entryID, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	entry := store.AuditEntry{
		ID: entryID, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityRoot, Method: http.MethodDelete, Path: "/api/v1/node-provisions/" + p.ID, StatusCode: status,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action:     AuditActionNodeProvisionDestroy, Detail: fmt.Sprintf(`{"provider":%q,"name":%q}`, p.Provider, p.Name),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: destroy node provision audit save failed", slog.String("error", err.Error()))
	}
}

// auditLeakedServerDelete records a delete the leak sweep made on its own, which no request audit covers.
func (rt *Router) auditLeakedServerDelete(ctx context.Context, p store.NodeProvision) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: leak sweep audit id failed", slog.String("error", err.Error()))
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: auditActorSystem, ActorID: "node-provision-sweep", ActorName: "leaked server sweep",
		Ability: AbilityRoot, Method: http.MethodDelete, Path: "/api/v1/node-provisions/" + p.ID, StatusCode: http.StatusOK,
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: "system",
		Action: AuditActionNodeProvisionDestroy, Detail: fmt.Sprintf(`{"provider":%q,"name":%q,"server_id":%q}`, p.Provider, p.Name, p.ProviderServerID),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(ctx), entry); err != nil {
		rt.logger.Warn("api: leak sweep audit save failed", slog.String("error", err.Error()))
	}
}
