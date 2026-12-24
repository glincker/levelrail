package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/glincker/levelrail/internal/plugin"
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
// and only after the provider reports the recorded address for it. 202 means
// the provider still lists the server, so the row stays destroying.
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
	var confirmed *confirmedServer
	var fail *provisionFailure
	if q := r.URL.Query(); q.Has("retire_node") {
		if force {
			writeError(w, http.StatusBadRequest, "force cannot be used when retiring a node")
			return
		}
		confirmed, fail = rt.refuseNodeRetire(r.Context(), p, q.Get("retire_node"), q.Get("server_id"))
	} else {
		confirmed, fail = rt.confirmDestroy(r.Context(), p, force)
	}
	done := p
	if fail == nil {
		done, fail = rt.destroyProvisionWith(r.Context(), p, force, confirmed)
	}
	if fail != nil {
		if fail.Status == http.StatusBadGateway {
			rt.auditNodeProvisionDestroy(r, p, http.StatusBadGateway)
		}
		rt.writeProvisionFailure(w, p.Provider, fail)
		return
	}
	status := http.StatusOK
	if done.Status != store.NodeProvisionStatusDestroyed {
		status = http.StatusAccepted
	}
	rt.auditNodeProvisionDestroy(r, done, status)
	writeJSON(w, status, toNodeProvisionResource(done))
}

// destroyProvision is the build worker's destroy: it identifies the server like every other path, then deletes it.
func (rt *Router) destroyProvision(ctx context.Context, p store.NodeProvision, force bool) (store.NodeProvision, *provisionFailure) {
	if p.ProviderServerID != "" && elasticWithoutAccount(p) {
		return p, provisionRefused(http.StatusConflict, runnerWithoutAccount)
	}
	confirmed, fail := rt.confirmDestroy(ctx, p, force)
	if fail != nil {
		return p, fail
	}
	return rt.destroyProvisionWith(ctx, p, force, confirmed)
}

// destroyProvisionWith deletes through confirmed, which identified the server and is nil only when no server id was recorded.
// The row is destroyed only once the provider no longer has the server, and is returned as destroying until that.
func (rt *Router) destroyProvisionWith(ctx context.Context, p store.NodeProvision, force bool, confirmed *confirmedServer) (store.NodeProvision, *provisionFailure) {
	id := p.ID
	if p.Status == store.NodeProvisionStatusCreating && p.ProviderServerID == "" {
		return p, provisionRefused(http.StatusConflict, "the server is still being created, retry the destroy shortly")
	}
	// With no id there is nothing to delete, so only confirm-gone may release the held budget.
	if p.ProviderServerID == "" && outcomeUnknownRow(p) {
		return p, provisionRefused(http.StatusConflict, "the create outcome is unknown and no server id was recorded, so destroy cannot tell whether a server exists. Run nodes provisions confirm-gone "+p.ID+"; if it asks for a console check, repeat it with force_console_checked (CLI: --force-console-checked)")
	}

	// Nothing is left to protect on a server whose delete was started and that the provider no longer has.
	finished := serverDeleteStarted(p) && confirmed != nil && confirmed.gone
	if !force && !finished {
		// A node matched only by name gates the delete, but its record is never removed on that guess.
		if busy, err := rt.provisionHasWorkloads(ctx, p); err != nil {
			return p, &provisionFailure{Status: http.StatusInternalServerError, Msg: "internal error", LogMsg: "api: destroy node provision: workload check failed", Err: err}
		} else if busy {
			return p, provisionRefused(http.StatusConflict, "the node still runs workloads, drain it or pass force=true")
		}
	}

	if confirmed != nil && !confirmed.gone {
		prev, err := rt.markProvisionDestroying(ctx, p)
		if errors.Is(err, errProvisionStatusChanged) {
			return p, provisionRefused(http.StatusConflict, "the provision changed while destroying, retry the destroy")
		} else if err != nil {
			return p, &provisionFailure{Status: http.StatusInternalServerError, Msg: "internal error", LogMsg: "api: destroy node provision: mark destroying failed", Err: err}
		}
		// After the mark, since an uncordon is refused from then on.
		cordoned := rt.cordonForDestroy(ctx, p)
		gone, err := rt.sendServerDelete(ctx, p, confirmed, p.Status == store.NodeProvisionStatusDestroying)
		if err != nil {
			// The provider error can echo request detail, so only its status code is logged.
			rt.logger.Error("api: destroy node provision: provider delete failed", slog.String("provision_id", id), slog.String("provider", p.Provider), slog.Int("provider_status", providerErrorStatus(err)))
			rt.restoreAfterFailedDestroy(ctx, prev)
			msg := "the provider could not delete the server, retry the destroy"
			// A plugin's precondition names what is left over at the provider, so it has to reach the user.
			var ce *plugin.CloudCallError
			if errors.As(err, &ce) && ce.Code == codes.FailedPrecondition {
				msg = ce.Message
				rt.noteServerKept(ctx, prev, msg)
			} else if prev.Status != store.NodeProvisionStatusFailed {
				// A failed row already says why its server is still there.
				rt.noteServerKept(ctx, prev, serverDeleteFailed+providerErrorText(err))
			}
			if cordoned != "" {
				// The delete may still take effect, so the node stays closed and the user is told.
				msg += ". Node " + cordoned + " takes no new apps until you run nodes uncordon " + cordoned
			}
			return p, &provisionFailure{Status: http.StatusBadGateway, Msg: msg, Err: err, ScopeCap: "instances.delete"}
		}
		if !gone {
			return rt.recordStillRemoving(ctx, p), nil
		}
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

// cordonForDestroy keeps new apps off a server that is about to go. It returns the node it closed, empty when none was open.
func (rt *Router) cordonForDestroy(ctx context.Context, p store.NodeProvision) string {
	nodeID, err := rt.provisionNodeID(ctx, p)
	if err == nil && nodeID != "" {
		var n *store.Node
		if n, err = rt.nodes.GetNode(ctx, nodeID); err == nil && n.Schedulable {
			if err = rt.nodes.SetNodeSchedulable(ctx, nodeID, false); err == nil {
				rt.changes.Publish(changeNodes, nodeID)
				return nodeID
			}
		}
	}
	if err != nil && !errors.Is(err, store.ErrNodeNotFound) {
		rt.logger.Warn("api: destroy node provision: cordon failed", slog.String("provision_id", p.ID), slog.String("error", err.Error()))
	}
	return ""
}

const runnerWithoutAccount = "the runner has no recorded cloud account, delete the server in the provider console"

func elasticWithoutAccount(p store.NodeProvision) bool { return p.Elastic && p.AccountID == "" }

// resolveProvisionerForRow uses the account that built the server, so a delete never goes to another account's credential.
// An elastic row without an account is refused rather than guessed.
func (rt *Router) resolveProvisionerForRow(ctx context.Context, p store.NodeProvision) (NodeProvisioner, bool, int, string) {
	if elasticWithoutAccount(p) {
		return nil, false, http.StatusConflict, runnerWithoutAccount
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
	var confirmed *confirmedServer
	var fail *provisionFailure
	done, kept := p, ""
	if p.DeleteAcceptedAt.IsZero() {
		fail = rt.refuseLiveNode(ctx, p)
	} else if kept = rt.refusalAfterAccept(ctx, p, rt.serverDeleteRefusal(ctx, p)); kept != "" {
		fail = provisionRefused(http.StatusConflict, kept)
	}
	if fail == nil {
		confirmed, fail = rt.confirmDestroy(ctx, p, false)
	}
	if fail == nil {
		done, fail = rt.destroyProvisionWith(ctx, p, false, confirmed)
	}
	if fail == nil {
		if done.Status == store.NodeProvisionStatusDestroyed {
			rt.auditLeakedServerDelete(ctx, p)
		}
		return
	}
	rt.logger.Warn("api: node provision: unfinished destroy not completed", slog.String("provision_id", p.ID), slog.String("reason", fail.Msg))
	stillDestroying := func(c store.NodeProvision) bool { return c.Status == store.NodeProvisionStatusDestroying }
	reason := serverKeptMarker + "destroy did not finish: " + fail.Msg + ". Run destroy again, with force=true if the server should go anyway"
	if kept == serverKeptRemoving {
		reason = serverKeptMarker + kept
	}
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
	if len(dbs) > 0 {
		return true, nil
	}
	if held, err := rt.nodeHoldsCopyOrModel(ctx, nodeID); err != nil || held {
		return held, err
	}
	// Replica placement does not set node_id, so spread apps need their own look.
	all, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return false, fmt.Errorf("list all services: %w", err)
	}
	return slices.ContainsFunc(all, func(s store.DesiredService) bool { return slices.Contains(s.ReplicaNodes, nodeID) }), nil
}

// nodeHoldsCopyOrModel covers data and GPU placements that the service and database node_id reads miss.
func (rt *Router) nodeHoldsCopyOrModel(ctx context.Context, nodeID string) (bool, error) {
	if copies, ok := rt.databases.(interface {
		NodeHasDatabaseCopy(ctx context.Context, nodeID string) (bool, error)
	}); ok {
		held, err := copies.NodeHasDatabaseCopy(ctx, nodeID)
		if err != nil {
			return false, fmt.Errorf("list database copies: %w", err)
		}
		if held {
			return true, nil
		}
	}
	lister, ok := rt.databases.(interface {
		ListModels(ctx context.Context) ([]store.Model, error)
	})
	if !ok {
		return false, nil
	}
	models, err := lister.ListModels(ctx)
	if err != nil {
		return false, fmt.Errorf("list models: %w", err)
	}
	return slices.ContainsFunc(models, func(m store.Model) bool { return m.NodeID == nodeID }), nil
}

// serverDeleteRefusal says why an automatic delete must keep the server, empty when nothing speaks against it.
// It also matches by name, since a node that enrolled again has a new id the row does not know.
func (rt *Router) serverDeleteRefusal(ctx context.Context, p store.NodeProvision) string {
	byName := p
	byName.NodeID = ""
	for _, q := range []store.NodeProvision{p, byName} {
		if fail := rt.refuseLiveNode(ctx, q); fail != nil {
			return fail.Msg
		}
		busy, err := rt.provisionHasWorkloads(ctx, q)
		if err != nil {
			return serverKeptUnchecked
		}
		if busy {
			return serverKeptWorkloads
		}
	}
	return ""
}

const (
	serverKeptMarker    = "kept: "
	serverKeptUnchecked = "its workloads could not be checked"
	serverKeptWorkloads = "the node still runs apps or databases, move them or destroy the server yourself"
)

func withoutKeptNote(reason string) string {
	if i := strings.Index(reason, serverKeptMarker); i >= 0 {
		return strings.TrimSuffix(reason[:i], "; ")
	}
	return reason
}

// noteServerKept writes why the server is still billing onto the row and reports whether that is news.
func (rt *Router) noteServerKept(ctx context.Context, p store.NodeProvision, why string) bool {
	next := withKeptNote(p.FailureReason, why)
	if next == p.FailureReason {
		return false
	}
	same := func(c store.NodeProvision) bool { return c.Status == p.Status }
	_, err := rt.transitionNodeProvision(context.WithoutCancel(ctx), p.ID, same, p.Status, "", p.IPAddress, p.NodeID, next)
	if err != nil && !errors.Is(err, errProvisionStatusChanged) {
		rt.logger.Error("api: node provision: record kept server failed", slog.String("provision_id", p.ID), slog.String("error", err.Error()))
	}
	return err == nil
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
	rt.auditSystemServerDelete(ctx, p, "node-provision-sweep", "leaked server sweep")
}

func (rt *Router) auditSystemServerDelete(ctx context.Context, p store.NodeProvision, actorID, actorName string) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: leak sweep audit id failed", slog.String("error", err.Error()))
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: auditActorSystem, ActorID: actorID, ActorName: actorName,
		Ability: AbilityRoot, Method: http.MethodDelete, Path: "/api/v1/node-provisions/" + p.ID, StatusCode: http.StatusOK,
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: "system",
		Action: AuditActionNodeProvisionDestroy, Detail: fmt.Sprintf(`{"provider":%q,"name":%q,"server_id":%q}`, p.Provider, p.Name, p.ProviderServerID),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(ctx), entry); err != nil {
		rt.logger.Warn("api: leak sweep audit save failed", slog.String("error", err.Error()))
	}
}
