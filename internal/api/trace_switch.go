package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

type traceSwitchStore interface {
	GetTraceSwitch(ctx context.Context, app string) (*store.TraceSwitch, error)
	SaveTraceSwitch(ctx context.Context, s store.TraceSwitch) error
	DeleteTraceSwitch(ctx context.Context, app string) error
}

type traceSwitchRequest struct {
	Runtime  string `json:"runtime,omitempty"`
	Endpoint string `json:"endpoint,omitempty"`
	// Confirm is required when the app is in a protected environment.
	Confirm bool `json:"confirm,omitempty"`
}

const errCodeTraceSwitchBlocked = "trace_switch_blocked"

type traceSwitchCall struct {
	rt   *Router
	w    http.ResponseWriter
	r    *http.Request
	name string
	st   traceSwitchStore
	env  envApplyStore
}

func (rt *Router) newTraceSwitchCall(w http.ResponseWriter, r *http.Request) (*traceSwitchCall, *store.DesiredService, bool) {
	// ref: 285a56e174dc
	name := r.PathValue("name")
	st, okState := rt.apps.(traceSwitchStore)
	env, okEnv := rt.apps.(envApplyStore)
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return nil, nil, false
	}
	if err != nil {
		rt.internalError(w, "api: trace switch: load app", err, slog.String("name", name))
		return nil, nil, false
	}
	if rt.secrets == nil || rt.traces == nil || !okState || !okEnv {
		writeError(w, http.StatusNotImplemented, "tracing needs a master key and the telemetry store")
		return nil, nil, false
	}
	return &traceSwitchCall{rt: rt, w: w, r: r, name: name, st: st, env: env}, svc, true
}

func (c *traceSwitchCall) plan(svc store.DesiredService, runtime, endpoint string) (traceSwitchPlan, bool) {
	if runtime != "" && !slices.Contains(traceRuntimes, runtime) {
		writeError(c.w, http.StatusBadRequest, "runtime must be one of "+strings.Join(traceRuntimes, ", "))
		return traceSwitchPlan{}, false
	}
	if endpoint != "" {
		parsed, err := parseTraceEndpoint(endpoint)
		if err != nil {
			writeError(c.w, http.StatusBadRequest, err.Error())
			return traceSwitchPlan{}, false
		}
		endpoint = parsed
	}
	// The default comes from configuration, never from the request Host.
	fallback := ""
	base, err := c.rt.controlPlaneBaseURL(c.r.Context())
	switch {
	case err == nil:
		fallback = base + "/api/v1/otlp"
	case !errors.Is(err, errNoPrimaryDomain):
		c.rt.internalError(c.w, "api: trace switch: base url", err, slog.String("name", c.name))
		return traceSwitchPlan{}, false
	}
	p, err := c.rt.planTraceSwitch(c.r.Context(), c.st, svc, runtime, endpoint, fallback)
	if err != nil {
		c.rt.internalError(c.w, "api: trace switch: evaluate", err, slog.String("name", c.name))
		return traceSwitchPlan{}, false
	}
	return p, true
}

// handleGetTraceSwitch handles GET /api/v1/apps/{name}/tracing/switch: the
// preview before it is on, the state and span arrival after.
func (rt *Router) handleGetTraceSwitch(w http.ResponseWriter, r *http.Request) {
	c, svc, ok := rt.newTraceSwitchCall(w, r)
	if !ok {
		return
	}
	p, ok := c.plan(*svc, r.URL.Query().Get("runtime"), r.URL.Query().Get("endpoint"))
	if ok {
		writeJSON(w, http.StatusOK, p.res)
	}
}

// mayDeploy keeps the switch to callers who could do both halves by hand.
func (c *traceSwitchCall) mayDeploy() bool {
	// Resource scoped, like the deploys route, so a per app Deny on deploy holds.
	deny := notFoundAs(http.StatusForbidden, "the tracing switch redeploys the app and needs the deploy ability")
	if !c.rt.authorizeRefs(c.w, c.r, AbilityDeploy, deny, appRef(c.name)) {
		return false
	}
	return !c.rt.refuseIfProtected(c.w, c.r, c.name)
}

// preflightRedeploy runs the deploy gates before any env is written, so a
// refusal leaves the app untouched.
func (c *traceSwitchCall) preflightRedeploy(svc store.DesiredService, confirm bool) bool {
	if svc.Image == "" {
		return true
	}
	if refuseBuildOnly(c.w, svc) {
		return false
	}
	if _, ok := c.rt.freezeGate(c.w, c.r, c.name, freezeOverride{}); !ok {
		return false
	}
	if c.rt.hasRunningDeployAttempt(c.r.Context(), c.name) {
		writeError(c.w, http.StatusConflict, "a deploy for this app is already running")
		return false
	}
	if _, _, ok := c.rt.checkEnvironmentProtection(c.r.Context(), c.w, svc.EnvironmentID, confirm); !ok {
		return false
	}
	return !c.rt.refuseOfflineNode(c.r.Context(), c.w, svc, false)
}

// applyEnv writes req through the same policy, contract and transaction path
// as POST env/apply. record runs right before the write.
func (c *traceSwitchCall) applyEnv(svc store.DesiredService, req envApplyRequest, record func() error) bool {
	if msg := c.rt.validateEnvPlanRules(c.r.Context(), &svc, req); msg != "" {
		writeError(c.w, http.StatusBadRequest, msg)
		return false
	}
	plan, ok := c.rt.buildEnvPlan(c.w, c.r, c.name, &svc, req)
	if !ok {
		return false
	}
	target, pending := projectEnvPlan(&svc, req)
	done, ok := c.rt.envContractWriteGuardService(c.w, c.r, &svc, target, pending...)
	if !ok {
		return false
	}
	if err := record(); err != nil {
		c.rt.internalError(c.w, "api: trace switch: save state", err, slog.String("name", c.name))
		return false
	}
	res, err := c.env.ApplyEnvPlan(c.r.Context(), c.name, plan)
	if c.rt.writeEnvApplyError(c.w, c.name, req, err) {
		return false
	}
	done()
	if res.Changed {
		c.rt.afterEnvApply(c.r, c.name, req, res)
		c.rt.changes.Publish(changeApps, c.name)
	}
	return true
}

// redeploy sends the app's current image through the normal deploy path, so
// approvals, policies and snapshots apply. A refusal is returned for relay.
func (c *traceSwitchCall) redeploy(confirm bool) (*traceSwitchRedeploy, *bufferedResponse, error) {
	svc, err := c.rt.apps.GetDesiredService(c.r.Context(), c.name)
	if err != nil {
		return nil, nil, err
	}
	if svc.Image == "" {
		return &traceSwitchRedeploy{State: "not_deployed"}, nil, nil
	}
	buf := &bufferedResponse{header: http.Header{}, status: http.StatusOK}
	c.rt.applyDeploy(buf, c.r, *svc, deployTriggerRequest{Image: svc.Image, Confirm: confirm}, "")
	if buf.status >= http.StatusMultipleChoices {
		return nil, buf, nil
	}
	// deployTriggerResult cannot be decoded into: it embeds an unexported pointer.
	var out struct {
		DeployID        string `json:"deploy_id"`
		PendingApproval *struct {
			ID string `json:"id"`
		} `json:"pending_approval"`
	}
	if err := json.Unmarshal(buf.body.Bytes(), &out); err != nil {
		return nil, nil, err
	}
	if out.PendingApproval != nil {
		return &traceSwitchRedeploy{State: "pending_approval", ApprovalID: out.PendingApproval.ID}, nil, nil
	}
	return &traceSwitchRedeploy{State: "started", DeployID: out.DeployID}, nil, nil
}

// undoEnvRequest restores the keys req touches to what before held.
func undoEnvRequest(before store.DesiredService, req envApplyRequest, oldHeader string) envApplyRequest {
	undo := envApplyRequest{Set: map[string]string{}, SecretSet: map[string]string{}}
	keys := append([]string{}, req.Unset...)
	for k := range req.Set {
		keys = append(keys, k)
	}
	for _, k := range keys {
		if old, had := before.Env[k]; had {
			undo.Set[k] = old
		} else {
			undo.Unset = append(undo.Unset, k)
		}
	}
	if len(req.SecretSet) > 0 || len(req.SecretDelete) > 0 {
		if oldHeader != "" {
			undo.SecretSet[otelHeadersKey] = oldHeader
		} else {
			undo.SecretDelete = []string{otelHeadersKey}
		}
	}
	return undo
}

// onlyUntouched drops undo steps for keys whose value is no longer what the
// switch wrote, so a rollback never reverts someone else's later edit.
func onlyUntouched(undo, wrote envApplyRequest, cur store.DesiredService, curHeader string) envApplyRequest {
	out := envApplyRequest{Set: map[string]string{}, SecretSet: map[string]string{}}
	untouched := func(k string) bool {
		now, set := cur.Env[k]
		if want, ok := wrote.Set[k]; ok {
			return set && now == want
		}
		return !set
	}
	for k, v := range undo.Set {
		if untouched(k) {
			out.Set[k] = v
		}
	}
	for _, k := range undo.Unset {
		if untouched(k) {
			out.Unset = append(out.Unset, k)
		}
	}
	if curHeader == wrote.SecretSet[otelHeadersKey] {
		out.SecretSet, out.SecretDelete = undo.SecretSet, undo.SecretDelete
	}
	return out
}

// rollback puts the env back after a refused redeploy. It runs past a client
// disconnect, since a half-applied switch is the worse outcome.
func (c *traceSwitchCall) rollback(before store.DesiredService, req envApplyRequest, oldHeader string, restore func(context.Context) error) {
	ctx := context.WithoutCancel(c.r.Context())
	defer lockAppName(c.name)()
	r := c.r.WithContext(ctx)
	buf := &bufferedResponse{header: http.Header{}, status: http.StatusOK}
	curHeader := ""
	var cur *store.DesiredService
	err := secrets.AppNamespace(c.name)
	if err == nil {
		cur, err = c.rt.apps.GetDesiredService(ctx, c.name)
	}
	if err == nil {
		if slices.Contains(store.SecretEnvNames(cur.SecretEnv), otelHeadersKey) {
			curHeader, err = c.rt.secrets.Resolve(ctx, c.name, otelHeadersKey)
		}
	}
	if err == nil {
		undo := onlyUntouched(undoEnvRequest(before, req, oldHeader), req, *cur, curHeader)
		plan, ok := c.rt.buildEnvPlan(buf, r, c.name, cur, undo)
		if !ok {
			err = errors.New(buf.body.String())
		} else {
			var res store.EnvApplyResult
			if res, err = c.env.ApplyEnvPlan(ctx, c.name, plan); err == nil && res.Changed {
				c.rt.afterEnvApply(r, c.name, undo, res)
			}
		}
	}
	if err == nil {
		err = restore(ctx)
	}
	if err != nil {
		c.rt.logger.Error("api: trace switch: roll back failed", slog.String("name", c.name), slog.String("error", err.Error()))
	}
}

func relayBuffered(w http.ResponseWriter, buf *bufferedResponse) {
	if ct := buf.header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.WriteHeader(buf.status)
	_, _ = w.Write(buf.body.Bytes())
}

func (c *traceSwitchCall) restoreState(prev *store.TraceSwitch) func(context.Context) error {
	return func(ctx context.Context) error {
		if prev == nil {
			return c.st.DeleteTraceSwitch(ctx, c.name)
		}
		return c.st.SaveTraceSwitch(ctx, *prev)
	}
}

func (c *traceSwitchCall) dropIngestKey(ctx context.Context) error {
	d, ok := c.rt.secrets.(interface {
		DeleteAll(ctx context.Context, serviceName string) error
	})
	if !ok {
		return nil
	}
	err := d.DeleteAll(ctx, traceIngestSecretsKey(c.name))
	c.rt.traceKeys.drop(c.name)
	return err
}

func (c *traceSwitchCall) finish(redeploy *traceSwitchRedeploy, removed, kept []string) {
	svc, err := c.rt.apps.GetDesiredService(c.r.Context(), c.name)
	if err != nil {
		c.rt.internalError(c.w, "api: trace switch: reload app", err, slog.String("name", c.name))
		return
	}
	p, ok := c.plan(*svc, "", "")
	if !ok {
		return
	}
	p.res.Redeploy, p.res.Removed, p.res.Kept = redeploy, removed, kept
	status := http.StatusOK
	if redeploy.State == "started" || redeploy.State == "pending_approval" {
		status = http.StatusAccepted
	}
	writeJSON(c.w, status, p.res)
}

// handleEnableTraceSwitch handles POST /api/v1/apps/{name}/tracing/switch.
func (rt *Router) handleEnableTraceSwitch(w http.ResponseWriter, r *http.Request) {
	c, _, ok := rt.newTraceSwitchCall(w, r)
	if !ok {
		return
	}
	var body traceSwitchRequest
	if r.ContentLength != 0 && !decodeReq(w, r, &body) {
		return
	}
	if !c.mayDeploy() {
		return
	}
	var before store.DesiredService
	var req envApplyRequest
	var prev *store.TraceSwitch
	var oldHeader string
	createdKey, changed := false, false
	ok = func() bool {
		defer lockAppName(c.name)()
		svc, ok := rt.loadRevealApp(w, r, c.name)
		if !ok {
			return false
		}
		p, ok := c.plan(*svc, body.Runtime, body.Endpoint)
		if !ok {
			return false
		}
		if len(p.res.Blockers) > 0 {
			msgs := make([]string, 0, len(p.res.Blockers))
			for _, b := range p.res.Blockers {
				msgs = append(msgs, b.Message)
			}
			writeCodedError(w, http.StatusConflict, errCodeTraceSwitchBlocked, strings.Join(msgs, "; "))
			return false
		}
		before, prev = *svc, p.state
		next := store.TraceSwitch{AppName: c.name, Env: map[string]string{}, EnabledAt: time.Now().UTC()}
		if prev != nil {
			next = *prev
			next.Env = map[string]string{}
			for k, v := range prev.Env {
				next.Env[k] = v
			}
		}
		next.Runtime, next.Endpoint = p.res.Runtime, p.res.Endpoint
		if next.Runtime == "unknown" {
			next.Runtime = ""
		}
		req = envApplyRequest{Set: map[string]string{}, SecretSet: map[string]string{}}
		header := false
		for _, v := range p.res.Vars {
			switch {
			case v.State != traceVarWillAdd:
			case v.Sensitive:
				header = true
			default:
				req.Set[v.Name] = v.Value
				next.Env[v.Name] = v.Value
			}
		}
		if len(req.Set) == 0 && !header {
			return true
		}
		if !c.preflightRedeploy(*svc, body.Confirm) {
			return false
		}
		key := p.key
		if header {
			if p.header {
				cur, err := rt.secrets.Resolve(r.Context(), c.name, otelHeadersKey)
				if err != nil {
					rt.internalError(w, "api: trace switch: read header", err, slog.String("name", c.name))
					return false
				}
				oldHeader = cur
			}
			if key == "" {
				tok, err := newTraceToken(c.name)
				if err != nil {
					rt.internalError(w, "api: trace switch: generate key", err)
					return false
				}
				if err := rt.secrets.SetValueGuarded(r.Context(), traceIngestSecretsKey(c.name), traceIngestKeyName, tok, true); err != nil {
					rt.internalError(w, "api: trace switch: store key", err, slog.String("name", c.name))
					return false
				}
				rt.traceKeys.drop(c.name)
				key, createdKey = tok, true
				next.KeySum = valueSum(tok)
			}
			req.SecretSet[otelHeadersKey] = traceHeaderValue(key)
			next.HeaderSum = valueSum(traceHeaderValue(key))
		}
		if !c.applyEnv(*svc, req, func() error { return c.st.SaveTraceSwitch(r.Context(), next) }) {
			c.abandon(prev, createdKey)
			return false
		}
		changed = true
		return true
	}()
	if !ok {
		return
	}
	if !changed {
		c.finish(&traceSwitchRedeploy{State: "unchanged"}, nil, nil)
		return
	}
	redeploy, refused, err := c.redeploy(body.Confirm)
	if err != nil || refused != nil {
		c.rollback(before, req, oldHeader, c.restoreState(prev))
		if createdKey {
			if derr := c.dropIngestKey(context.WithoutCancel(r.Context())); derr != nil {
				rt.logger.Warn("api: trace switch: remove unused key", slog.String("name", c.name), slog.String("error", derr.Error()))
			}
		}
		if refused != nil {
			relayBuffered(w, refused)
			return
		}
		rt.internalError(w, "api: trace switch: redeploy", err, slog.String("name", c.name))
		return
	}
	c.finish(redeploy, nil, nil)
}

// abandon cleans up after an env write that never happened.
func (c *traceSwitchCall) abandon(prev *store.TraceSwitch, createdKey bool) {
	ctx := context.WithoutCancel(c.r.Context())
	if err := c.restoreState(prev)(ctx); err != nil {
		c.rt.logger.Warn("api: trace switch: restore state", slog.String("name", c.name), slog.String("error", err.Error()))
	}
	if createdKey {
		if err := c.dropIngestKey(ctx); err != nil {
			c.rt.logger.Warn("api: trace switch: remove unused key", slog.String("name", c.name), slog.String("error", err.Error()))
		}
	}
}

// handleDisableTraceSwitch handles DELETE /api/v1/apps/{name}/tracing/switch:
// removes only what the switch wrote and that nobody changed since.
func (rt *Router) handleDisableTraceSwitch(w http.ResponseWriter, r *http.Request) {
	c, _, ok := rt.newTraceSwitchCall(w, r)
	if !ok {
		return
	}
	confirm := r.URL.Query().Get("confirm") == "true"
	if !c.mayDeploy() {
		return
	}
	var before store.DesiredService
	var req envApplyRequest
	var prev *store.TraceSwitch
	var oldHeader string
	var removed, kept []string
	dropKey := false
	ok = func() bool {
		defer lockAppName(c.name)()
		svc, ok := rt.loadRevealApp(w, r, c.name)
		if !ok {
			return false
		}
		p, ok := c.plan(*svc, "", "")
		if !ok {
			return false
		}
		before, prev = *svc, p.state
		if prev == nil {
			return true
		}
		for k, wrote := range prev.Env {
			cur, set := svc.Env[k]
			switch {
			case set && cur == wrote:
				req.Unset = append(req.Unset, k)
				removed = append(removed, k)
			case set:
				kept = append(kept, k)
			}
		}
		if p.header {
			cur, err := rt.secrets.Resolve(r.Context(), c.name, otelHeadersKey)
			if err != nil {
				rt.internalError(w, "api: trace switch: read header", err, slog.String("name", c.name))
				return false
			}
			oldHeader = cur
			req.SecretDelete = []string{otelHeadersKey}
			removed = append(removed, otelHeadersKey)
		} else if prev.HeaderSum != "" && slices.Contains(store.SecretEnvNames(svc.SecretEnv), otelHeadersKey) {
			kept = append(kept, otelHeadersKey)
		}
		slices.Sort(req.Unset)
		slices.Sort(removed)
		slices.Sort(kept)
		dropKey = prev.KeySum != "" && p.key != "" && valueSum(p.key) == prev.KeySum
		if len(removed) == 0 {
			if err := c.st.DeleteTraceSwitch(r.Context(), c.name); err != nil {
				rt.internalError(w, "api: trace switch: delete state", err, slog.String("name", c.name))
				return false
			}
			return true
		}
		if !c.preflightRedeploy(*svc, confirm) {
			return false
		}
		return c.applyEnv(*svc, req, func() error { return c.st.DeleteTraceSwitch(r.Context(), c.name) }) || c.keepState(prev)
	}()
	if !ok {
		return
	}
	redeploy := &traceSwitchRedeploy{State: "unchanged"}
	if len(removed) > 0 {
		out, refused, err := c.redeploy(confirm)
		if err != nil || refused != nil {
			c.rollback(before, req, oldHeader, c.restoreState(prev))
			if refused != nil {
				relayBuffered(w, refused)
				return
			}
			rt.internalError(w, "api: trace switch: redeploy", err, slog.String("name", c.name))
			return
		}
		redeploy = out
	}
	if dropKey {
		if err := c.dropIngestKey(r.Context()); err != nil {
			rt.internalError(w, "api: trace switch: remove ingest key", err, slog.String("name", c.name))
			return
		}
	}
	c.finish(redeploy, removed, kept)
}

// keepState puts the record back when the env removal failed; always false.
func (c *traceSwitchCall) keepState(prev *store.TraceSwitch) bool {
	if err := c.restoreState(prev)(context.WithoutCancel(c.r.Context())); err != nil {
		c.rt.logger.Warn("api: trace switch: restore state", slog.String("name", c.name), slog.String("error", err.Error()))
	}
	return false
}
