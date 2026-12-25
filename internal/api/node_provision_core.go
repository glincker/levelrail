package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/version"
	"google.golang.org/grpc/codes"
)

// provisionInput is a shape-validated create request plus who asked and, for the build worker, the elastic marks.
type provisionInput struct {
	Req     createNodeProvisionRequest
	Role    string
	Actor   string
	Elastic bool
	Arch    string
	// Requester is the user and team the spend lock charges; empty for the build worker.
	Requester spendRequester
	// Notices collects warn mode budget marks for the response header when set.
	Notices *[]string
}

// provisionFailure is a create refusal a caller maps to its own response: an HTTP status for the handler, an error for the worker.
type provisionFailure struct {
	Status int
	Msg    string
	// LogMsg set means an internal error: it is logged with Err and answered as a 500.
	LogMsg string
	Err    error
	// ScopeCap set means a provider error that may be a missing write scope for this capability.
	ScopeCap string
	// Body, when set, is the typed refusal body written as is, such as a spend lock refusal.
	Body any
	// Code is the stable refusal code carried for audit.
	Code string
}

// Error returns the safe message, never provider detail.
func (f *provisionFailure) Error() string {
	if f.LogMsg != "" {
		return f.LogMsg
	}
	return f.Msg
}

func provisionInternal(logMsg string, err error) *provisionFailure {
	return &provisionFailure{Status: http.StatusInternalServerError, Msg: "internal error", LogMsg: logMsg, Err: err}
}

func provisionRefused(status int, msg string) *provisionFailure {
	return &provisionFailure{Status: status, Msg: msg}
}

// writeProvisionFailure answers a handler request from a core failure.
func (rt *Router) writeProvisionFailure(w http.ResponseWriter, provider string, f *provisionFailure) {
	if f.LogMsg != "" {
		rt.internalError(w, f.LogMsg, f.Err)
		return
	}
	if f.ScopeCap != "" && rt.writeProviderScopeMissing(w, provider, f.ScopeCap, f.Err) {
		return
	}
	if f.Body != nil {
		writeJSON(w, f.Status, f.Body)
		return
	}
	writeError(w, f.Status, f.Msg)
}

// provisionNode runs every guard and creates one cloud server plus its row. The handler and the build worker both call it.
func (rt *Router) provisionNode(ctx context.Context, in provisionInput) (store.NodeProvision, *provisionFailure) {
	req := in.Req
	if taken, err := rt.nodeNameTaken(ctx, req.Name); err != nil {
		return store.NodeProvision{}, provisionInternal("api: node provision: check name collision failed", err)
	} else if taken {
		return store.NodeProvision{}, provisionRefused(http.StatusConflict, "a node or an in-progress provision already uses this name")
	}

	// Stamped before the credential is read, so a swap during the create counts as changed at confirm-gone.
	createdAt := time.Now()
	provisioner, ok, status, msg := rt.resolveNodeProvisionerForAccount(ctx, req.Provider, req.AccountID)
	if !ok {
		return store.NodeProvision{}, provisionRefused(status, msg)
	}

	if sa, isSession := provisioner.(interface{ SessionAuth() bool }); isSession && sa.SessionAuth() {
		return store.NodeProvision{}, provisionRefused(http.StatusBadRequest, "creating nodes needs an Oracle API key account; a browser session account can only read and manage instances")
	}

	if reason := rt.checkProvisionSizeRegion(ctx, provisioner, req.Region, req.Size); reason != "" {
		return store.NodeProvision{}, provisionRefused(http.StatusBadRequest, reason)
	}

	if reason, err := rt.checkProvisionPriceCap(ctx, provisioner, req.Provider, req.Region, req.Size); err != nil {
		return store.NodeProvision{}, provisionInternal("api: node provision: price check failed", err)
	} else if reason != "" {
		return store.NodeProvision{}, provisionRefused(http.StatusConflict, reason)
	}

	if status, msg := preflightEC2Create(ctx, provisioner, provision.CreateOpts{Region: req.Region, Size: req.Size, Name: req.Name}); status != 0 {
		return store.NodeProvision{}, provisionRefused(status, msg)
	}

	var bootstrapBody string
	if req.BootstrapScriptID != "" {
		if rt.bootstrapScripts == nil {
			return store.NodeProvision{}, provisionRefused(http.StatusNotImplemented, "bootstrap scripts are not configured on this control plane")
		}
		bs, err := rt.bootstrapScripts.GetBootstrapScript(ctx, req.BootstrapScriptID)
		if errors.Is(err, store.ErrBootstrapScriptNotFound) {
			return store.NodeProvision{}, provisionRefused(http.StatusBadRequest, "bootstrap_script_id does not match a saved bootstrap script")
		}
		if err != nil {
			return store.NodeProvision{}, provisionInternal("api: node provision: load bootstrap script failed", err)
		}
		bootstrapBody = bs.Body
	}

	token, err := rt.mintNodeJoinToken(ctx, rt.joinTokenTTLFor(ctx, true))
	if err != nil {
		return store.NodeProvision{}, provisionInternal("api: node provision: mint join token failed", err)
	}

	userData, err := provision.RenderCloudInit(provision.CloudInitParams{
		ControlPlaneAddr: req.ControlPlaneAddr,
		JoinToken:        token.plaintext,
		CAFingerprint:    rt.agentCAFingerprint,
		NodeName:         req.Name,
		AgentName:        rt.brand.AgentName(),
		DisplayName:      rt.brand.Name,
		AgentVersion:     version.Version,
		MeshEnabled:      rt.mesh != nil,

		RegistryMirrorPrefix: rt.registryMirrorPrefix(ctx),
		MirrorFallbacks:      rt.registryMirrorFallbacks(ctx),
	})
	if err != nil {
		return store.NodeProvision{}, provisionInternal("api: node provision: render cloud-init failed", err)
	}
	userData, err = provision.AppendBootstrapScript(userData, rt.brand.AgentName(), bootstrapBody)
	if err != nil {
		return store.NodeProvision{}, provisionInternal("api: node provision: append bootstrap script failed", err)
	}

	id, err := randomNodeProvisionID()
	if err != nil {
		return store.NodeProvision{}, provisionInternal("api: node provision: generate id failed", err)
	}
	// Live OCI counts are taken before the lock; only pending rows are rechecked under it.
	price := rt.lookupSizePrice(ctx, provisioner, req.Region, req.Size)
	oracleUsage := rt.prefetchOracleUsage(ctx, provisioner, req.Provider, req.Region, req.Size)
	nodeProvisionGuardMu.Lock()
	reason, err := rt.checkOracleAllowanceFor(ctx, provisioner, req.Provider, req.AccountID, req.Region, req.Size, oracleUsage)
	if err == nil && reason == "" {
		reason, err = rt.checkProvisionServerCap(ctx)
	}
	if err == nil && reason == "" {
		// Re-checked under the lock: the early check can race a concurrent create.
		var taken bool
		if taken, err = rt.nodeNameTaken(ctx, req.Name); err == nil && taken {
			reason = "a node or an in-progress provision already uses this name"
		}
	}
	if err != nil || reason != "" {
		nodeProvisionGuardMu.Unlock()
		if err != nil {
			return store.NodeProvision{}, provisionInternal("api: node provision: server cap check failed", err)
		}
		return store.NodeProvision{}, provisionRefused(http.StatusConflict, reason)
	}
	team, teamFail, err := rt.resolveChargedTeam(ctx, req.Provider, req.TeamID, in.Requester)
	if err != nil {
		nodeProvisionGuardMu.Unlock()
		return store.NodeProvision{}, provisionInternal("api: node provision: resolve team failed", err)
	}
	if teamFail != nil {
		nodeProvisionGuardMu.Unlock()
		return store.NodeProvision{}, teamFail
	}
	in.Requester.TeamID = team
	verdict, err := rt.checkSpendBudgets(ctx, req.Provider, price, in.Requester)
	if err != nil {
		nodeProvisionGuardMu.Unlock()
		return store.NodeProvision{}, provisionInternal("api: node provision: spend budget check failed", err)
	}
	if verdict.Refusal != nil {
		nodeProvisionGuardMu.Unlock()
		rt.auditSpendRefusal(ctx, in, verdict.Refusal)
		return store.NodeProvision{}, verdict.Refusal
	}
	actorType := in.Requester.ActorType
	if actorType == "" {
		actorType = "system"
	}
	now := time.Now()
	rec := store.NodeProvision{
		ID: id, Provider: req.Provider, Region: req.Region, Size: req.Size, Name: req.Name, Role: in.Role,
		Status: store.NodeProvisionStatusCreating, CreatedAt: createdAt, UpdatedAt: now,
		AccountID: req.AccountID, CreatedBy: in.Actor, ActorType: actorType, ActorID: in.Requester.ActorID, TeamID: in.Requester.TeamID,
	}
	if price.Known {
		rec.PriceMonthlyMicros, rec.PriceCurrency = price.Micros, price.Currency
	}
	rec.PluginVersion, rec.PluginDigest = pluginProvenance(provisioner)
	var saveErr error
	if in.Elastic {
		rec.Elastic, rec.Arch = true, in.Arch
		saveErr = rt.nodeProvisions.SaveElasticNodeProvision(ctx, rec)
	} else {
		saveErr = rt.nodeProvisions.SaveNodeProvision(ctx, rec)
	}
	nodeProvisionGuardMu.Unlock()
	if store.IsNodeProvisionPendingConflict(saveErr) {
		return store.NodeProvision{}, provisionRefused(http.StatusConflict, "an elastic runner is already being created for this architecture")
	}
	if saveErr != nil {
		return store.NodeProvision{}, provisionInternal("api: node provision: save failed", saveErr)
	}
	rt.auditSpendCreated(ctx, in, rec, verdict.Notices, verdict.Events)

	// Detached from the caller: a dropped client must never leave a billed
	// server with no recorded id.
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), envDurationOr(nodeProvisionCreateTimeoutEnv, defaultNodeProvisionCreateTimeout))
	defer cancel()
	fromCreating := func(p store.NodeProvision) bool { return p.Status == store.NodeProvisionStatusCreating }
	serverID, ipAddr, err := provisioner.CreateServer(cctx, provision.CreateOpts{
		Region: req.Region, Size: req.Size, Name: req.Name, UserData: userData, ProvisionID: id,
		AllowSSHInbound: req.AllowSSHInbound,
	})
	if err != nil {
		rt.logger.Error("api: node provision: create server failed", slog.String("provision_id", id), slog.Int("provider_status", providerErrorStatus(err)))
		failure := "could not create the server: " + providerErrorText(err)
		if serverID == "" {
			serverID, failure = rt.findTaggedServer(cctx, provisioner, req.Region, id, failure)
		}
		if serverID != "" {
			orphan := rec
			orphan.ProviderServerID = serverID
			failure = rt.deleteOrphanedServer(cctx, provisioner, orphan, failure)
		} else if createOutcomeUnknown(err) {
			// The call may have reached the provider: the row keeps counting as spend until a lookup or the orphan sweep settles it.
			failure += store.NodeProvisionOutcomeUnknownNote
		}
		if _, uerr := rt.transitionNodeProvision(cctx, id, fromCreating, store.NodeProvisionStatusFailed, serverID, "", "", failure); uerr != nil {
			rt.logger.Error("api: node provision: record failure failed", slog.String("provision_id", id), slog.String("error", uerr.Error()))
		}
		return store.NodeProvision{}, &provisionFailure{
			Status: http.StatusBadGateway, Msg: "could not create the server at the provider",
			Err: err, ScopeCap: "instances.create",
		}
	}
	// A created server is the only proof a write scope exists.
	rt.recordProviderCapabilityLearned(req.Provider, "instances.create", nil)
	rec.ProviderServerID = serverID
	rec.IPAddress = ipAddr
	rec.Status = store.NodeProvisionStatusBooting
	if cur, err := rt.transitionNodeProvision(cctx, id, fromCreating, rec.Status, rec.ProviderServerID, rec.IPAddress, "", ""); err != nil {
		// The id may be missing from the row, so the server is deleted here
		// while it is still in memory; the id is recorded on the failed row either way.
		rt.logger.Error("api: node provision: record booting failed, deleting the orphaned server", slog.String("provision_id", id), slog.String("provider_server_id", serverID), slog.String("error", err.Error()))
		failure := rt.deleteOrphanedServer(cctx, provisioner, rec, "created the server but could not record it")
		if uerr := rt.nodeProvisions.UpdateNodeProvisionStatus(cctx, id, store.NodeProvisionStatusFailed, serverID, "", "", failure, time.Now()); uerr != nil {
			rt.logger.Error("api: node provision: record failure failed", slog.String("provision_id", id), slog.String("error", uerr.Error()))
		}
		if errors.Is(err, errProvisionStatusChanged) && cur.Status == store.NodeProvisionStatusDestroyed {
			return store.NodeProvision{}, provisionRefused(http.StatusConflict, "the provision was destroyed while it was being created")
		}
		return store.NodeProvision{}, provisionRefused(http.StatusInternalServerError, "internal error")
	}

	rt.logger.Info("api: node provision created", slog.String("provision_id", id), slog.String("provider", req.Provider), slog.String("name", req.Name))
	return rec, nil
}

// createOutcomeUnknown is true unless the provider answered with a client error, the only proof that no server was made.
func createOutcomeUnknown(err error) bool {
	if errors.Is(err, plugin.ErrCreateOutcomeUnknown) {
		return true
	}
	var cerr *plugin.CloudCallError
	if errors.As(err, &cerr) {
		// A plugin answered with a refusal code that proves nothing was created.
		switch cerr.Code {
		case codes.InvalidArgument, codes.Unauthenticated, codes.PermissionDenied:
			return false
		}
		return true
	}
	var perr *provision.ProviderError
	return !errors.As(err, &perr) || perr.Status < 400 || perr.Status >= 500
}

// pluginProvenance names the plugin build behind a provider when it reports one, empty for built in providers.
func pluginProvenance(p NodeProvisioner) (version, digest string) {
	if pp, ok := p.(interface{ PluginProvenance() (string, string) }); ok {
		return pp.PluginProvenance()
	}
	return "", ""
}
