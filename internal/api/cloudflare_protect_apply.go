package api

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	protectRolloutListLimit = 50
	// protectRevertTick is how often expired rollouts are looked for; the confirm window itself is a runtime setting.
	protectRevertTick = 15 * time.Second
	// protectDefaultOriginPort is the dashboard port when the listen address does not name one.
	protectDefaultOriginPort = "8080"
	// protectWriteTimeout bounds apply, revert and save, which carry on after the client goes away.
	protectWriteTimeout  = 2 * time.Minute
	protectConfirmHeader = "Cf-Access-Jwt-Assertion"
)

// cloudflareAccessCertsBase overrides the Access key host; only tests set it.
var cloudflareAccessCertsBase string

// protectMu serializes apply, rollback and the expiry sweep so two of them never undo or redo the same step.
var protectMu sync.Mutex

type protectRolloutStore interface {
	GetHubProtectPlan(ctx context.Context, sc store.HubScope, id string, now time.Time) (store.HubProtectPlan, error)
	CreateHubProtectRollout(ctx context.Context, sc store.HubScope, r store.HubProtectRollout) error
	UpdateHubProtectRollout(ctx context.Context, sc store.HubScope, r store.HubProtectRollout) error
	GetHubProtectRollout(ctx context.Context, sc store.HubScope, id string) (store.HubProtectRollout, error)
	ListHubProtectRollouts(ctx context.Context, sc store.HubScope, states []string, limit int) ([]store.HubProtectRollout, error)
}

func (rt *Router) protectRollouts(w http.ResponseWriter) (protectRolloutStore, bool) {
	// ref: 864d9bc908a9
	s, ok := rt.cloudflareInventory.(protectRolloutStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "protect rollouts are not available on this control plane")
	}
	return s, ok
}

func decodeRolloutState(row store.HubProtectRollout) cloudflarehub.RolloutState {
	var st cloudflarehub.RolloutState
	_ = json.Unmarshal(row.Steps, &st)
	if st.Steps == nil {
		st.Steps = []cloudflarehub.StoredStep{}
	}
	return st
}

func protectRollout(row store.HubProtectRollout, st cloudflarehub.RolloutState) cloudflarehub.Rollout {
	out := cloudflarehub.Rollout{ID: row.ID, State: row.State, PlanID: row.PlanID, Hostname: row.Hostname, Steps: st.PublicSteps(), ConfirmHost: row.Hostname}
	if row.ExpiresAt != nil {
		s := row.ExpiresAt.UTC().Format(time.RFC3339)
		out.ExpiresAt = &s
	}
	return out
}

func saveRolloutState(ctx context.Context, rs protectRolloutStore, row *store.HubProtectRollout, st cloudflarehub.RolloutState, now time.Time) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	row.Steps, row.UpdatedAt = raw, now
	return rs.UpdateHubProtectRollout(ctx, cloudflareScope(), *row)
}

// protectOrigin is where the connector forwards the hostname, as seen from inside its container.
func (rt *Router) protectOrigin(target string) string {
	host, port := "host.docker.internal", protectDefaultOriginPort
	if target == cloudflarehub.ProtectTargetApp && rt.ingressBoundPorts != nil {
		if h, _ := rt.ingressBoundPorts(); h > 0 {
			port = strconv.Itoa(h)
		}
	} else if h, p, err := net.SplitHostPort(rt.dashboardListenAddr); err == nil && p != "" {
		port = p
		// A listener bound to one address is not reachable through the host gateway.
		if ip := net.ParseIP(h); target != cloudflarehub.ProtectTargetApp && ip != nil && !ip.IsLoopback() && !ip.IsUnspecified() {
			host = ip.String()
		}
	}
	return "http://" + net.JoinHostPort(host, port)
}

// connectorTunnelID reads which tunnel the stored connector token belongs to; the token stays here.
func (rt *Router) connectorTunnelID(ctx context.Context) (string, error) {
	if reader, ok := rt.cloudflareTunnelSecrets.(tunnelTokenReader); ok {
		token, err := reader.Resolve(ctx, store.CloudflareTunnelSecretsKey(), store.CloudflareTunnelTokenEnvKey)
		if err == nil && tunnelTokenID(token) != "" {
			return tunnelTokenID(token), nil
		}
	}
	return "", errors.New("the tunnel this server runs could not be identified, reconnect it and try again")
}

func (rt *Router) protectApplier(ctx context.Context, c *cloudflarehub.Console, target string) *cloudflarehub.Applier {
	a := &cloudflarehub.Applier{C: c, AccountID: rt.cloudflareAccountID(ctx), Origin: rt.protectOrigin(target)}
	// The ingress redirects plain HTTP to HTTPS, which loops behind a tunnel, so apps are reached over TLS.
	if target == cloudflarehub.ProtectTargetApp {
		a.Origin = rt.tunnelServiceURLs().Apps
		a.OriginTLS = func(ctx context.Context, hostname string) *cloudflarehub.OriginSettings {
			// Verification stays on when the certificates cannot be read.
			public, err := rt.hasPublicCert(ctx, hostname)
			return &cloudflarehub.OriginSettings{ServerName: hostname, HostHeader: hostname, NoTLSVerify: err == nil && !public}
		}
	}
	a.ResolveZone = func(ctx context.Context, zone string) (string, error) {
		z, err := rt.cloudflareZoneSource(ctx, c).Get(ctx, zone)
		return z.ID, err
	}
	if rt.cloudflareTunnelSecrets != nil && rt.cloudflareTunnel != nil {
		a.ConnectorTunnelID = rt.connectorTunnelID
		a.StartConnector = func(ctx context.Context, token string) error {
			if err := rt.cloudflareTunnelSecrets.SetValue(ctx, store.CloudflareTunnelSecretsKey(), store.CloudflareTunnelTokenEnvKey, token); err != nil {
				return errors.New("the connector token could not be stored")
			}
			return rt.cloudflareTunnel.UpdateCloudflareTunnelSettings(ctx, store.CloudflareTunnelSettings{Enabled: true})
		}
		a.StopConnector = func(ctx context.Context) error {
			if err := rt.cloudflareTunnel.UpdateCloudflareTunnelSettings(ctx, store.CloudflareTunnelSettings{Enabled: false}); err != nil {
				return err
			}
			return rt.cloudflareTunnelSecrets.DeleteAll(ctx, store.CloudflareTunnelSecretsKey())
		}
	}
	return a
}

func protectWriteContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), protectWriteTimeout)
}

type protectApplyRequest struct {
	PlanID string `json:"plan_id"`
	DryRun bool   `json:"dry_run"`
}

func (rt *Router) activeProtectRollout(ctx context.Context, rs protectRolloutStore) (*store.HubProtectRollout, error) {
	list, err := rs.ListHubProtectRollouts(ctx, cloudflareScope(), store.HubProtectActiveStates, 1)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

func (rt *Router) handleCloudflareProtectApply(w http.ResponseWriter, r *http.Request) {
	rs, ok := rt.protectRollouts(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[protectApplyRequest](w, r, 1<<12)
	if !ok {
		return
	}
	sc, now := cloudflareScope(), time.Now()
	plan, err := rs.GetHubProtectPlan(r.Context(), sc, strings.TrimSpace(req.PlanID), now)
	if errors.Is(err, store.ErrHubProtectPlanNotFound) {
		writeError(w, http.StatusNotFound, "plan not found or expired, build a new plan")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get cloudflare protect plan", err)
		return
	}
	in, err := cloudflarehub.ParsePlan(plan)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	minutes := rt.settingInt(r.Context(), runtimesettings.KeyCloudflareProtectConfirmMinutes, defaultProtectConfirmMinutes)
	exp := now.Add(time.Duration(minutes) * time.Minute)
	row := store.HubProtectRollout{ID: store.NewHubID(), PlanID: plan.ID, State: cloudflarehub.RolloutPendingVerify, Hostname: plan.Hostname, ExpiresAt: &exp, CreatedAt: now, UpdatedAt: now}
	st := cloudflarehub.NewRolloutState(plan, in)
	if req.DryRun {
		writeJSON(w, http.StatusOK, protectRollout(row, st))
		return
	}
	if !rt.requireHubStepUp(w, r, hubProviderCloudflare, true, "Protect "+plan.Hostname+" with a tunnel and Access") {
		return
	}
	protectMu.Lock()
	defer protectMu.Unlock()
	active, err := rt.activeProtectRollout(r.Context(), rs)
	if err != nil {
		rt.internalError(w, "api: list cloudflare protect rollouts", err)
		return
	}
	if active != nil {
		writeError(w, http.StatusConflict, "rollout_active")
		return
	}
	c, ok := rt.cloudflareConsole(w, r, cloudflarehub.FeatureTunnels)
	if !ok {
		return
	}
	ap := rt.protectApplier(r.Context(), c, plan.Target)
	if ap.AccountID == "" {
		writeError(w, http.StatusNotFound, "the connected Cloudflare token does not name an account")
		return
	}
	raw, _ := json.Marshal(st)
	row.Steps = raw
	if err := rs.CreateHubProtectRollout(r.Context(), sc, row); err != nil {
		rt.internalError(w, "api: create cloudflare protect rollout", err)
		return
	}
	// Tunnel routes are replaced whole, so no publish may write between our read and write.
	unlock := lockTunnelWrites()
	defer unlock()
	// A dropped request must not leave a half applied rollout nobody records or undoes.
	applyCtx, cancelApply := protectWriteContext(r.Context())
	defer cancelApply()
	secret, applyErr := ap.Apply(applyCtx, in, &st)
	if applyErr != nil {
		revertCtx, cancelRevert := protectWriteContext(r.Context())
		defer cancelRevert()
		ap.Revert(revertCtx, &st)
		row.State, row.ExpiresAt = cloudflarehub.RolloutFailed, nil
		secret = ""
	}
	unlock()
	saveCtx, cancelSave := protectWriteContext(r.Context())
	defer cancelSave()
	if err := saveRolloutState(saveCtx, rs, &row, st, time.Now()); err != nil {
		rt.internalError(w, "api: save cloudflare protect rollout", err)
		return
	}
	out := protectRollout(row, st)
	out.ServiceTokenSecret = secret
	writeJSON(w, http.StatusOK, out)
}

type protectRolloutRequest struct {
	RolloutID string `json:"rollout_id"`
	DryRun    bool   `json:"dry_run"`
}

func (rt *Router) loadProtectRollout(w http.ResponseWriter, r *http.Request, rs protectRolloutStore, id string, fallbackActive bool) (store.HubProtectRollout, bool) {
	id = strings.TrimSpace(id)
	if id == "" && fallbackActive {
		a, err := rt.activeProtectRollout(r.Context(), rs)
		if err != nil {
			rt.internalError(w, "api: list cloudflare protect rollouts", err)
			return store.HubProtectRollout{}, false
		}
		if a == nil {
			writeError(w, http.StatusNotFound, "no active rollout")
			return store.HubProtectRollout{}, false
		}
		return *a, true
	}
	row, err := rs.GetHubProtectRollout(r.Context(), cloudflareScope(), id)
	if errors.Is(err, store.ErrHubProtectRolloutNotFound) || id == "" {
		writeError(w, http.StatusNotFound, "rollout not found")
		return store.HubProtectRollout{}, false
	}
	if err != nil {
		rt.internalError(w, "api: get cloudflare protect rollout", err)
		return store.HubProtectRollout{}, false
	}
	return row, true
}

// requestHostOnly lowers the Host header and drops its port.
func requestHostOnly(r *http.Request) string {
	h := strings.ToLower(r.Host)
	if host, _, err := net.SplitHostPort(h); err == nil {
		return host
	}
	return h
}

func (rt *Router) handleCloudflareProtectConfirm(w http.ResponseWriter, r *http.Request) {
	rs, ok := rt.protectRollouts(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[protectRolloutRequest](w, r, 1<<12)
	if !ok {
		return
	}
	protectMu.Lock()
	defer protectMu.Unlock()
	row, ok := rt.loadProtectRollout(w, r, rs, req.RolloutID, false)
	if !ok {
		return
	}
	now := time.Now()
	if row.State != cloudflarehub.RolloutPendingVerify || (row.ExpiresAt != nil && !row.ExpiresAt.After(now)) {
		writeError(w, http.StatusConflict, "rollout is not waiting for confirmation")
		return
	}
	st := decodeRolloutState(row)
	// Only a request that passed through Access proves the new path works.
	if requestHostOnly(r) != strings.ToLower(row.Hostname) {
		writeError(w, http.StatusConflict, "confirm_wrong_path")
		return
	}
	v := cloudflarehub.AccessVerifier{CertsBase: cloudflareAccessCertsBase}
	if err := v.Verify(r.Context(), r.Header.Get(protectConfirmHeader), st.AuthDomain, st.AUD); err != nil {
		if errors.Is(err, cloudflarehub.ErrUnreachable) {
			writeError(w, http.StatusBadGateway, "the Access keys could not be fetched, try again")
			return
		}
		writeError(w, http.StatusConflict, "confirm_wrong_path")
		return
	}
	if s := st.Step(cloudflarehub.StepVerify); s != nil {
		s.Status = cloudflarehub.StepStatusApplied
	}
	row.State, row.ExpiresAt, row.ConfirmedAt = cloudflarehub.RolloutConfirmed, nil, &now
	if err := saveRolloutState(r.Context(), rs, &row, st, now); err != nil {
		rt.internalError(w, "api: save cloudflare protect rollout", err)
		return
	}
	writeJSON(w, http.StatusOK, protectRollout(row, st))
}

// protectClosePortsResult is the close-ports answer: the rollout plus whether the operator must finish it on the host.
type protectClosePortsResult struct {
	cloudflarehub.Rollout
	DryRun   bool     `json:"dry_run"`
	Manual   bool     `json:"manual"`
	Commands []string `json:"commands"`
}

func (rt *Router) handleCloudflareProtectClosePorts(w http.ResponseWriter, r *http.Request) {
	rs, ok := rt.protectRollouts(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[protectRolloutRequest](w, r, 1<<12)
	if !ok {
		return
	}
	protectMu.Lock()
	defer protectMu.Unlock()
	row, ok := rt.loadProtectRollout(w, r, rs, req.RolloutID, false)
	if !ok {
		return
	}
	if row.State != cloudflarehub.RolloutConfirmed && row.State != cloudflarehub.RolloutClosing {
		writeError(w, http.StatusConflict, "ports can only be closed after the rollout is confirmed")
		return
	}
	if !req.DryRun && !rt.requireHubStepUp(w, r, hubProviderCloudflare, true, "Close the open ports of "+row.Hostname) {
		return
	}
	st := decodeRolloutState(row)
	ports, err := rt.rolloutOpenPorts(r.Context(), st)
	if err != nil {
		rt.internalError(w, "api: cloudflare protect ports", err)
		return
	}
	step := st.Step(cloudflarehub.StepClosePorts)
	res := protectClosePortsResult{DryRun: req.DryRun}
	if len(ports) > 0 {
		// The listener address is fixed at boot, so closing means a restart on loopback or a host firewall rule.
		res.Manual = true
		res.Commands = append([]string{cloudflarehub.ClosePortsBindHint(ports[0])}, cloudflarehub.ClosePortsCommands(ports)...)
	}
	if step != nil {
		step.Manual, step.Commands = res.Manual, res.Commands
	}
	now := time.Now()
	if !req.DryRun {
		if len(ports) == 0 {
			row.State = cloudflarehub.RolloutClosed
			if step != nil {
				step.Status = cloudflarehub.StepStatusApplied
			}
		} else {
			row.State = cloudflarehub.RolloutClosing
		}
		if err := saveRolloutState(r.Context(), rs, &row, st, now); err != nil {
			rt.internalError(w, "api: save cloudflare protect rollout", err)
			return
		}
	}
	res.Rollout = protectRollout(row, st)
	if res.Commands == nil {
		res.Commands = []string{}
	}
	writeJSON(w, http.StatusOK, res)
}

// rolloutOpenPorts reads which ports of the protected target still listen beyond the machine.
func (rt *Router) rolloutOpenPorts(ctx context.Context, st cloudflarehub.RolloutState) ([]int, error) {
	_, ports, err := rt.protectTarget(ctx, st.Target, st.App)
	return ports, err
}

func (rt *Router) handleCloudflareProtectRollback(w http.ResponseWriter, r *http.Request) {
	rs, ok := rt.protectRollouts(w)
	if !ok {
		return
	}
	// An empty body means the active rollout; the safety path must not fail on a missing body.
	var req protectRolloutRequest
	if r.ContentLength != 0 {
		var ok bool
		if req, ok = decodeJSON[protectRolloutRequest](w, r, 1<<12); !ok {
			return
		}
	}
	protectMu.Lock()
	defer protectMu.Unlock()
	row, ok := rt.loadProtectRollout(w, r, rs, req.RolloutID, true)
	if !ok {
		return
	}
	if row.State == cloudflarehub.RolloutReverting || row.State == cloudflarehub.RolloutReverted {
		writeError(w, http.StatusConflict, "rollout is already reverted")
		return
	}
	c, ok := rt.cloudflareConsole(w, r, cloudflarehub.FeatureTunnels)
	if !ok {
		return
	}
	ctx, cancel := protectWriteContext(r.Context())
	defer cancel()
	out, err := rt.rollbackRollout(ctx, rs, c, row)
	if err != nil {
		rt.internalError(w, "api: rollback cloudflare protect rollout", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// rollbackRollout reverts a rollout step by step and records the outcome. Callers hold protectMu.
func (rt *Router) rollbackRollout(ctx context.Context, rs protectRolloutStore, c *cloudflarehub.Console, row store.HubProtectRollout) (cloudflarehub.Rollout, error) {
	st := decodeRolloutState(row)
	row.State, row.ExpiresAt = cloudflarehub.RolloutReverting, nil
	if err := saveRolloutState(ctx, rs, &row, st, time.Now()); err != nil {
		return cloudflarehub.Rollout{}, err
	}
	ap := rt.protectApplier(ctx, c, st.Target)
	ap.AccountID = st.AccountID
	unlock := lockTunnelWrites()
	failed := ap.Revert(ctx, &st)
	unlock()
	if s := st.Step(cloudflarehub.StepClosePorts); s != nil && s.Status != cloudflarehub.StepStatusReverted {
		// The listener was closed by the operator on the host, so only they can reopen it.
		s.Status, s.Manual = cloudflarehub.StepStatusReverted, true
		s.Commands = []string{"remove the loopback bind or firewall rule you added for the closed ports, then restart the control plane"}
	}
	row.State = cloudflarehub.RolloutReverted
	if failed > 0 {
		row.State = cloudflarehub.RolloutFailed
	}
	if err := saveRolloutState(ctx, rs, &row, st, time.Now()); err != nil {
		return cloudflarehub.Rollout{}, err
	}
	return protectRollout(row, st), nil
}

type protectRolloutsResponse struct {
	Items []cloudflarehub.Rollout `json:"items"`
}

func (rt *Router) handleCloudflareProtectRollouts(w http.ResponseWriter, r *http.Request) {
	rs, ok := rt.protectRollouts(w)
	if !ok {
		return
	}
	rows, err := rs.ListHubProtectRollouts(r.Context(), cloudflareScope(), nil, protectRolloutListLimit)
	if err != nil {
		rt.internalError(w, "api: list cloudflare protect rollouts", err)
		return
	}
	out := protectRolloutsResponse{Items: make([]cloudflarehub.Rollout, 0, len(rows))}
	for _, row := range rows {
		st := decodeRolloutState(row)
		if row.State == cloudflarehub.RolloutClosing {
			// A restart on loopback is the only change the API can see, so it settles the state here.
			if ports, err := rt.rolloutOpenPorts(r.Context(), st); err == nil && len(ports) == 0 {
				if s := st.Step(cloudflarehub.StepClosePorts); s != nil {
					s.Status = cloudflarehub.StepStatusApplied
				}
				row.State = cloudflarehub.RolloutClosed
				_ = saveRolloutState(r.Context(), rs, &row, st, time.Now())
			}
		}
		out.Items = append(out.Items, protectRollout(row, st))
	}
	writeJSON(w, http.StatusOK, out)
}

// StartCloudflareProtectRevert rolls back rollouts nobody confirmed in time. State lives in the table, so a restart loses nothing.
func (rt *Router) StartCloudflareProtectRevert(ctx context.Context) {
	footprint.Schedule(ctx, "cloudflare protect auto revert", protectRevertTick, rt.logger, func(ctx context.Context) error {
		return rt.tickProtectExpiry(ctx, time.Now())
	})
}

// tickProtectExpiry reverts every pending_verify rollout whose confirm window ended before now.
func (rt *Router) tickProtectExpiry(ctx context.Context, now time.Time) error {
	rs, ok := rt.cloudflareInventory.(protectRolloutStore)
	if !ok || rt.cloudflareHub == nil {
		return nil
	}
	protectMu.Lock()
	defer protectMu.Unlock()
	rows, err := rs.ListHubProtectRollouts(ctx, cloudflareScope(), []string{cloudflarehub.RolloutPendingVerify}, protectRolloutListLimit)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.ExpiresAt == nil || row.ExpiresAt.After(now) {
			continue
		}
		tok, err := rt.cloudflareHub.TokenFor(ctx, cloudflarehub.FeatureTunnels)
		if err != nil || tok == "" {
			continue
		}
		c := cloudflarehub.NewConsole(tok)
		if cloudflareConsoleBase != "" {
			c = c.WithBase(cloudflareConsoleBase)
		}
		if _, err := rt.rollbackRollout(ctx, rs, c, row); err != nil {
			rt.logger.Warn("api: auto revert of a protect rollout failed", "rollout", row.ID)
		}
		// A revert deletes records and apps, so cached lists are stale even on a partial failure.
		cloudflareHubLayer.reset()
	}
	return nil
}
