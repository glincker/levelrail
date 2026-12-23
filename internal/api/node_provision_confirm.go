package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/store"
)

// AuditActionNodeProvisionConfirmGone is the audit action for an admin confirming an unknown create outcome.
const AuditActionNodeProvisionConfirmGone = "node.provision.confirm_gone"

const (
	confirmGoneNotUnknown = "not_unknown_outcome"
	confirmGoneUnanswered = "provider_unconfirmed"
	confirmGoneNeedsCheck = "console_check_required"
)

const (
	nodeProvisionSeenWindowEnv     = "APP_NODE_PROVISION_NODE_SEEN_WINDOW"
	defaultNodeProvisionSeenWindow = 10 * time.Minute
)

// releasedUncheckedNote starts the failure reason of a release that no provider answer backs.
const releasedUncheckedNote = "released without a provider check"

// confirmGoneRequest is the optional body; the flag only matters when the provider cannot give a trusted answer.
type confirmGoneRequest struct {
	ForceConsoleChecked bool `json:"force_console_checked"`
}

type confirmGoneError struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func outcomeUnknownRow(p store.NodeProvision) bool {
	// ref: 24c1c8501999
	return p.Status == store.NodeProvisionStatusFailed && p.ReleasedAt.IsZero() && strings.HasSuffix(p.FailureReason, store.NodeProvisionOutcomeUnknownNote)
}

// handleConfirmNodeProvisionGone handles POST /api/v1/node-provisions/{id}/confirm-gone.
// It asks the provider whether the server of an unknown create outcome exists. No answer changes nothing.
// Where the driver has no tag search, or the credential or account changed since the create, only an explicit console check releases the budget.
// With no account, credential or plugin left to ask, any held row takes the same explicit check.
func (rt *Router) handleConfirmNodeProvisionGone(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body confirmGoneRequest
	if !decodeOptionalJSON(w, r, &body) {
		return
	}
	p, err := rt.nodeProvisions.GetNodeProvision(r.Context(), id)
	if errors.Is(err, store.ErrNodeProvisionNotFound) {
		writeError(w, http.StatusNotFound, "node provision not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: confirm gone: load failed", err, slog.String("provision_id", id))
		return
	}
	accountGone := rt.provisionAccountDeleted(r.Context(), p)
	var cause, forced string
	if accountGone {
		cause, forced = "the cloud account "+p.AccountID+" was deleted", "forced_account_deleted"
	} else if p.Provider != "" {
		cause, forced = rt.providerUnaskable(r.Context(), p), "forced_provider_absent"
	}
	confirmable := outcomeUnknownRow(p) || (cause != "" && heldWithoutAccount(p))
	if !confirmable || p.Provider == "" {
		writeJSON(w, http.StatusConflict, confirmGoneError{Error: "only a failed provision with an unknown outcome and a recorded provider can be confirmed", Code: confirmGoneNotUnknown})
		return
	}
	var done store.NodeProvision
	var outcome string
	var fail *provisionFailure
	if cause != "" {
		done, outcome, fail = rt.releaseUnchecked(r.Context(), p, body.ForceConsoleChecked, cause, forced)
	} else {
		done, outcome, fail = rt.confirmProvisionGone(r.Context(), p, body.ForceConsoleChecked)
	}
	if fail != nil {
		rt.auditNodeProvisionConfirm(r, p, "unanswered")
		code := confirmGoneUnanswered
		if outcome == confirmGoneNeedsCheck {
			code = confirmGoneNeedsCheck
		}
		writeJSON(w, fail.Status, confirmGoneError{Error: fail.Msg, Code: code})
		return
	}
	rt.auditNodeProvisionConfirm(r, done, outcome)
	writeJSON(w, http.StatusOK, toNodeProvisionResource(done))
}

// provisionAccountDeleted reports a named account that no longer exists. A read error is not proof of deletion.
func (rt *Router) provisionAccountDeleted(ctx context.Context, p store.NodeProvision) bool {
	st, ok := rt.cloudAcctStore()
	if !ok || p.AccountID == "" {
		return false
	}
	_, err := st.GetCloudAccount(ctx, p.AccountID)
	return errors.Is(err, store.ErrCloudAccountNotFound)
}

// providerUnaskable says why no credential can ever answer for a row with no account; "" when one might, or on any read error.
func (rt *Router) providerUnaskable(ctx context.Context, p store.NodeProvision) string {
	if p.AccountID != "" {
		return ""
	}
	if p.Elastic {
		return "the runner has no recorded cloud account"
	}
	if !isKnownNodeProvider(p.Provider) {
		if rt.cloudHost() == nil {
			return ""
		}
		if _, err := rt.pluginRecord(ctx, p.Provider); errors.Is(err, plugin.ErrNotFound) {
			return "the " + p.Provider + " provider plugin was removed"
		} else if err != nil {
			return ""
		}
	} else if st, ok := rt.cloudAcctStore(); ok {
		// A default account may hold its credential elsewhere (Vault, OAuth), so its row means askable.
		if _, err := st.GetCloudAccount(ctx, store.DefaultCloudAccountID(p.Provider)); !errors.Is(err, store.ErrCloudAccountNotFound) {
			return ""
		}
	}
	if rt.nodeProviderSecrets == nil {
		return ""
	}
	stored, err := rt.nodeProviderSecrets.Exists(ctx, store.NodeProviderSecretsKey(p.Provider), store.NodeProviderTokenEnvKey)
	if err != nil || stored {
		return ""
	}
	return "no credential is stored for " + p.Provider
}

// heldWithoutAccount excludes a create still in flight, which may yet record its server.
func heldWithoutAccount(p store.NodeProvision) bool {
	return spendHeld(p) && p.Status != store.NodeProvisionStatusCreating
}

// nodesForProvision lists the nodes that may belong to the row. With no recorded id it drops nodes another provision
// claims, because a retry may reuse the name of a failed create.
func (rt *Router) nodesForProvision(ctx context.Context, p store.NodeProvision) ([]store.Node, error) {
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}
	if p.NodeID != "" {
		return nodes, nil
	}
	rows, err := rt.nodeProvisions.ListNodeProvisions(ctx)
	if err != nil {
		return nil, fmt.Errorf("list node provisions: %w", err)
	}
	claimed := map[string]bool{}
	for _, r := range rows {
		if r.ID != p.ID && r.NodeID != "" {
			claimed[r.NodeID] = true
		}
	}
	mine := make([]store.Node, 0, len(nodes))
	for _, n := range nodes {
		if !claimed[n.ID] {
			mine = append(mine, n)
		}
	}
	return mine, nil
}

// provisionNodeID returns the recorded node id, or the id of the node that enrolled before a refresh could record it.
func (rt *Router) provisionNodeID(ctx context.Context, p store.NodeProvision) (string, error) {
	if p.NodeID != "" {
		return p.NodeID, nil
	}
	nodes, err := rt.nodesForProvision(ctx, p)
	if err != nil {
		return "", err
	}
	n, _ := findProvisionedNode(nodes, p.Name, p.CreatedAt)
	return n.ID, nil
}

// refuseLiveNode refuses while the server's node still reports in, since that proves the server exists.
func (rt *Router) refuseLiveNode(ctx context.Context, p store.NodeProvision) *provisionFailure {
	nodes, err := rt.nodesForProvision(ctx, p)
	if err != nil {
		return provisionInternal("api: confirm gone: list nodes failed", err)
	}
	window := envDurationOr(nodeProvisionSeenWindowEnv, defaultNodeProvisionSeenWindow)
	for _, n := range nodes {
		// A node may have enrolled before a refresh wrote its id on the row.
		mine := n.ID == p.NodeID || (p.NodeID == "" && n.Name == p.Name && !n.CreatedAt.Before(p.CreatedAt))
		if mine && (n.Status == store.NodeStatusOnline || (n.LastSeenAt != nil && time.Since(*n.LastSeenAt) < window)) {
			return provisionRefused(http.StatusConflict, fmt.Sprintf("node %s is online or was seen in the last %s, so its server may still be running. Delete the server, remove the node, then retry", n.Name, window))
		}
	}
	return nil
}

// releaseUnchecked releases on the caller's console check alone, and records that the provider was never asked.
func (rt *Router) releaseUnchecked(ctx context.Context, p store.NodeProvision, consoleChecked bool, cause, outcome string) (store.NodeProvision, string, *provisionFailure) {
	if fail := rt.refuseLiveNode(ctx, p); fail != nil {
		return p, "", fail
	}
	target := "named " + p.Name
	if p.ProviderServerID != "" {
		target += " (id " + p.ProviderServerID + ")"
	}
	if !consoleChecked {
		return p, confirmGoneNeedsCheck, provisionRefused(http.StatusConflict, fmt.Sprintf("%s, so the provider cannot be asked. Check the provider console for a server %s, delete it if it exists, then repeat with force_console_checked (CLI: --force-console-checked)", cause, target))
	}
	if p.ProviderServerID == "" {
		if fail := createStillSettling(p); fail != nil {
			return p, "", fail
		}
	}
	unchanged := func(c store.NodeProvision) bool {
		return heldWithoutAccount(c) && c.ProviderServerID == p.ProviderServerID
	}
	note := fmt.Sprintf("%s: %s, an admin reported no server %s in the provider console", releasedUncheckedNote, cause, target)
	done, fail := rt.releaseProvision(ctx, p, unchanged, note)
	if fail != nil {
		return done, "", fail
	}
	return done, outcome, nil
}

// confirmProvisionGone returns the outcome gone, forced, adopted or live; a failure leaves the row unchanged.
func (rt *Router) confirmProvisionGone(ctx context.Context, p store.NodeProvision, consoleChecked bool) (store.NodeProvision, string, *provisionFailure) {
	provisioner, ok, status, msg := rt.resolveProvisionerForRow(ctx, p)
	if !ok {
		return p, "", provisionRefused(status, msg)
	}
	unanswered := provisionRefused(http.StatusBadGateway, "the provider could not confirm whether the server exists, check the provider console")
	switch {
	case p.ProviderServerID != "":
		_, _, err := provisioner.GetServer(ctx, p.ProviderServerID)
		var perr *provision.ProviderError
		switch {
		case err == nil:
			return p, "live", nil
		case errors.As(err, &perr) && perr.Status == http.StatusNotFound:
			return rt.releaseOnProviderAnswer(ctx, p, consoleChecked)
		}
		return p, "", unanswered
	case !searchableByTag(provisioner):
		if !consoleChecked {
			return p, confirmGoneNeedsCheck, provisionRefused(http.StatusConflict, fmt.Sprintf("this provider cannot be searched for the server, check the provider console for a server named %s; if none exists, repeat with force_console_checked (CLI: --force-console-checked)", p.Name))
		}
		if fail := createStillSettling(p); fail != nil {
			return p, "", fail
		}
		return rt.releaseForced(ctx, p)
	default:
		serverID, answered := rt.lookupTaggedServerID(ctx, provisioner, p)
		if !answered {
			return p, "", unanswered
		}
		if serverID == "" {
			if fail := createStillSettling(p); fail != nil {
				return p, "", fail
			}
			return rt.releaseOnProviderAnswer(ctx, p, consoleChecked)
		}
		// Recording the id hands the server to the leak sweep, so a node that still reports in must block it.
		if fail := rt.refuseLiveNode(ctx, p); fail != nil {
			return p, "", fail
		}
		nodeID, err := rt.provisionNodeID(ctx, p)
		if err != nil {
			return p, "", provisionInternal("api: confirm gone: match node failed", err)
		}
		if err := rt.nodeProvisions.UpdateNodeProvisionStatus(ctx, p.ID, store.NodeProvisionStatusFailed, serverID, p.IPAddress, nodeID, p.FailureReason, time.Now()); err != nil {
			return p, "", provisionInternal("api: confirm gone: adopt server failed", err)
		}
		p.ProviderServerID, p.NodeID = serverID, nodeID
		return p, "adopted", nil
	}
}

// createStillSettling refuses while a slow create may still land after the provider reported no server.
func createStillSettling(p store.NodeProvision) *provisionFailure {
	left := envDurationOr(nodeProvisionCreateTimeoutEnv, defaultNodeProvisionCreateTimeout) - time.Since(p.UpdatedAt)
	if left <= 0 {
		return nil
	}
	return provisionRefused(http.StatusConflict, fmt.Sprintf("the create may still finish at the provider, try again in %s", (left+time.Second).Truncate(time.Second)))
}

// releaseOnProviderAnswer releases on "no such server", unless that answer may come from another account.
func (rt *Router) releaseOnProviderAnswer(ctx context.Context, p store.NodeProvision, consoleChecked bool) (store.NodeProvision, string, *provisionFailure) {
	if !rt.provisionCredentialChanged(ctx, p) {
		return rt.releaseConfirmedGone(ctx, p)
	}
	if !consoleChecked {
		return p, confirmGoneNeedsCheck, provisionRefused(http.StatusConflict, fmt.Sprintf("the provider credential or account may have changed since this server was requested, check the console of the original account for a server named %s; if none exists, repeat with force_console_checked (CLI: --force-console-checked)", p.Name))
	}
	return rt.releaseForced(ctx, p)
}

// provisionCredentialChanged reports whether the credential or account was written after the provision was created.
// Anything it cannot read counts as changed, so a doubt never releases budget on its own.
func (rt *Router) provisionCredentialChanged(ctx context.Context, p store.NodeProvision) bool {
	// Secret times are stored in milliseconds, so compare at that precision.
	created := p.CreatedAt.Truncate(time.Millisecond)
	acct := store.CloudAccount{Provider: p.Provider}
	if st, ok := rt.cloudAcctStore(); ok {
		id := p.AccountID
		if id == "" {
			id = store.DefaultCloudAccountID(p.Provider)
		}
		got, err := st.GetCloudAccount(ctx, id)
		switch {
		case err == nil:
			if !got.CreatedAt.Before(created) || !got.UpdatedAt.Before(created) {
				return true
			}
			acct = got
		case p.AccountID != "" || !errors.Is(err, store.ErrCloudAccountNotFound):
			return true
		}
	}
	lister, ok := rt.nodeProviderSecrets.(interface {
		ListKeys(ctx context.Context, serviceName string) ([]store.SecretKeyInfo, error)
	})
	if !ok {
		return true
	}
	keys, err := lister.ListKeys(ctx, cloudAccountSecretRef(acct))
	if err != nil {
		return true
	}
	for _, k := range keys {
		if k.Key == store.NodeProviderTokenEnvKey {
			return !k.UpdatedAt.Before(created)
		}
	}
	return true
}

// releaseForced releases on the caller's console check.
func (rt *Router) releaseForced(ctx context.Context, p store.NodeProvision) (store.NodeProvision, string, *provisionFailure) {
	done, outcome, fail := rt.releaseConfirmedGone(ctx, p)
	if fail == nil {
		outcome = "forced"
	}
	return done, outcome, fail
}

func (rt *Router) releaseConfirmedGone(ctx context.Context, p store.NodeProvision) (store.NodeProvision, string, *provisionFailure) {
	// A provider answer or a console check cannot outweigh a node that still reports in.
	if fail := rt.refuseLiveNode(ctx, p); fail != nil {
		return p, "", fail
	}
	done, fail := rt.releaseProvision(ctx, p, outcomeUnknownRow, "")
	if fail != nil {
		return done, "", fail
	}
	return done, "gone", nil
}

// releaseProvision marks the row destroyed, which releases its budget, only while allow still holds.
func (rt *Router) releaseProvision(ctx context.Context, p store.NodeProvision, allow func(store.NodeProvision) bool, reason string) (store.NodeProvision, *provisionFailure) {
	cur, err := rt.transitionNodeProvision(ctx, p.ID, allow, store.NodeProvisionStatusDestroyed, "", p.IPAddress, p.NodeID, reason)
	if errors.Is(err, errProvisionStatusChanged) {
		return cur, provisionRefused(http.StatusConflict, "the provision changed while it was being confirmed")
	}
	if err != nil {
		return p, provisionInternal("api: confirm gone: record destroyed failed", err)
	}
	return cur, nil
}

// searchableByTag reports whether the driver can find a server without a recorded id.
func searchableByTag(p NodeProvisioner) bool {
	switch p.(type) {
	case tagLookup, regionTagLookup:
		return true
	}
	return false
}

// lookupTaggedServerID asks the provider for a server tagged with the provision id; answered is false when it cannot say.
func (rt *Router) lookupTaggedServerID(ctx context.Context, p NodeProvisioner, row store.NodeProvision) (id string, answered bool) {
	switch l := p.(type) {
	case tagLookup:
		refs, err := l.ListServersByTag(ctx, row.ID)
		if err != nil {
			return "", false
		}
		if len(refs) > 0 {
			return refs[0].ID, true
		}
		return "", true
	case regionTagLookup:
		sid, err := l.FindServerByTag(ctx, row.Region, row.ID)
		return sid, err == nil
	}
	return "", false
}

func (rt *Router) auditNodeProvisionConfirm(r *http.Request, p store.NodeProvision, outcome string) {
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
		Ability: AbilityRoot, Method: http.MethodPost, Path: "/api/v1/node-provisions/" + p.ID + "/confirm-gone", StatusCode: http.StatusOK,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action:     AuditActionNodeProvisionConfirmGone, Detail: fmt.Sprintf(`{"provider":%q,"name":%q,"outcome":%q}`, p.Provider, p.Name, outcome),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: confirm gone audit save failed", slog.String("error", err.Error()))
	}
}
