package api

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// serverKeptRemoving is the one kept note that is not a failure: the delete is on its way.
	serverKeptRemoving = "the provider accepted the delete and has not confirmed that the server is gone yet"
	serverDeleteFailed = "deleting the server failed: "
)

// keptNote is why the server of a row is still there, empty when the row carries no such note.
func keptNote(reason string) string {
	// ref: d076f423be65
	_, note, _ := strings.Cut(reason, serverKeptMarker)
	return note
}

func withKeptNote(reason, why string) string {
	if base := withoutKeptNote(reason); base != "" {
		return base + "; " + serverKeptMarker + why
	}
	return serverKeptMarker + why
}

// serverDeleteStarted reports rows for which a delete was sent, so the provider may already have released the address.
func serverDeleteStarted(p store.NodeProvision) bool {
	return p.Status == store.NodeProvisionStatusDestroying || !p.DeleteAcceptedAt.IsZero()
}

// serverDeleteTried reports rows whose last automatic delete did not finish.
func serverDeleteTried(p store.NodeProvision) bool {
	return !p.DeleteAcceptedAt.IsZero() || keptNote(p.FailureReason) != ""
}

// sendServerDelete deletes an identified server. "Accepted" is not "gone": gone is only what the provider says
// afterwards, and the accepted delete is recorded so a restart picks up from there.
func (rt *Router) sendServerDelete(ctx context.Context, p store.NodeProvision, confirmed *confirmedServer, once bool) (gone bool, err error) {
	if confirmed.gone || confirmed.removing {
		return confirmed.gone, nil
	}
	if err := deleteRecordedServer(ctx, confirmed.provisioner, p.ProviderServerID); err != nil && !errors.Is(err, plugin.ErrDeleteNotConfirmed) {
		return false, err
	}
	rt.recordProviderCapabilityLearned(p.Provider, "instances.delete", nil)
	if err := rt.nodeProvisions.SetNodeProvisionDeleteAccepted(context.WithoutCancel(ctx), p.ID, confirmed.askedAt); err != nil {
		rt.logger.Error("api: node provision: record accepted delete failed", slog.String("provision_id", p.ID), slog.String("error", err.Error()))
	}
	return rt.waitServerGone(ctx, confirmed.provisioner, p, once), nil
}

// deleteOnce is one automatic delete try. kept says why the server still counts when it is not gone.
func (rt *Router) deleteOnce(ctx context.Context, p store.NodeProvision, confirmed *confirmedServer, fail *provisionFailure) (gone bool, kept string) {
	if fail != nil {
		return false, fail.Msg
	}
	gone, err := rt.sendServerDelete(ctx, p, confirmed, true)
	switch {
	case err != nil:
		rt.logger.Error("api: node provision: automatic delete failed", slog.String("provision_id", p.ID), slog.String("server_id", p.ProviderServerID), slog.Int("provider_status", providerErrorStatus(err)))
		return false, serverDeleteFailed + providerErrorText(err)
	case gone:
		return true, ""
	}
	return false, serverKeptRemoving
}

// deleteUnenrolledServer deletes the server of a create that is still open: it never enrolled, or the provider says it errored.
func (rt *Router) deleteUnenrolledServer(ctx context.Context, p store.NodeProvision) (gone bool, kept string) {
	confirmed, fail := rt.confirmUnenrolled(ctx, p)
	return rt.deleteOnce(ctx, p, confirmed, fail)
}

// refusalAfterAccept is the last word on a refusal to delete. Once a delete was accepted, a node that still reports in or
// holds apps proves nothing, so the provider is asked: gone lifts the refusal, still listed means still removing.
func (rt *Router) refusalAfterAccept(ctx context.Context, p store.NodeProvision, refusal string) string {
	if refusal == "" || p.DeleteAcceptedAt.IsZero() {
		return refusal
	}
	found, fail := rt.confirmDestroy(ctx, p, false)
	switch {
	case fail != nil:
		return fail.Msg
	case found != nil && found.gone:
		return ""
	}
	return serverKeptRemoving
}

// confirmUnenrolled accepts a name as id without a recorded address only when the provider finds that server by the
// provision id tag: a server somebody made again under the same name does not carry it.
func (rt *Router) confirmUnenrolled(ctx context.Context, p store.NodeProvision) (*confirmedServer, *provisionFailure) {
	if p.IPAddress == "" && serverIDIsName(p.Provider) && !rt.provisionCredentialChanged(ctx, p, p.CreatedAt) {
		askedAt := time.Now()
		provisioner, problem := rt.retireProvisioner(ctx, p)
		if problem != "" {
			return nil, serverUnproven(problem)
		}
		if id, answered := rt.lookupTaggedServerID(ctx, provisioner, p); answered && id == p.ProviderServerID {
			return &confirmedServer{provisioner: provisioner, askedAt: askedAt}, nil
		}
	}
	return rt.confirmDestroy(ctx, p, false)
}
