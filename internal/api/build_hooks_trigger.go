package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/safego"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envBuildHookRate      = "APP_BUILD_HOOK_TRIGGERS_PER_MINUTE" // seeds runtimesettings.KeyBuildHookTriggersPerMinute
	envBuildHookFailures  = "APP_BUILD_HOOK_AUTH_FAILURES_PER_MINUTE"
	envBuildHookFieldMax  = "APP_BUILD_HOOK_FIELD_MAX_BYTES"
	envBuildHookBodyMax   = "APP_BUILD_HOOK_BODY_MAX_BYTES"
	envBuildHookTimeout   = "APP_BUILD_HOOK_TIMEOUT_SECONDS"
	envBuildHookSave      = "APP_BUILD_HOOK_SAVE_TIMEOUT_SECONDS"
	defaultBuildHookRate  = 6
	defaultBuildHookFails = 30
	defaultBuildHookField = 1024
	defaultBuildHookBody  = 64 * 1024
	defaultBuildHookTO    = 30 * 60
	defaultBuildHookSave  = 10
)

// Build args a hook trigger passes to the build; a Dockerfile reads them through ARG.
const (
	buildHookArgTitle  = "TRIGGER_TITLE"
	buildHookArgBody   = "TRIGGER_BODY"
	buildHookArgBranch = "TRIGGER_BRANCH"
	buildHookArgHook   = "TRIGGER_HOOK"
)

type buildArgsCtxKey struct{}

func withExtraBuildArgs(ctx context.Context, args map[string]string) context.Context {
	return context.WithValue(ctx, buildArgsCtxKey{}, args)
}

func extraBuildArgsFrom(ctx context.Context) map[string]string {
	args, _ := ctx.Value(buildArgsCtxKey{}).(map[string]string)
	return args
}

type buildHookLimiters struct {
	once     sync.Once
	perHook  *apiRateLimiter
	failures *apiRateLimiter
	// refused is a separate per-hook bucket so blocked sources never drain the allowed budget.
	refused *apiRateLimiter
	// refusalLog lets one refusal per hook per window reach the audit log and the store.
	refusalLog *apiRateLimiter
	// pagesInflight holds sites with a Pages hook deploy under way, so a second call answers 409.
	pagesInflight sync.Map
}

func (rt *Router) buildHookLimits() *buildHookLimiters {
	l := &rt.buildHookLimiters
	l.once.Do(func() {
		l.perHook = newWindowRateLimiter(envInt(envBuildHookRate, defaultBuildHookRate), time.Minute)
		l.failures = newWindowRateLimiter(envInt(envBuildHookFailures, defaultBuildHookFails), time.Minute)
		l.refused = newWindowRateLimiter(envInt(envBuildHookRate, defaultBuildHookRate), time.Minute)
		l.refusalLog = newWindowRateLimiter(1, time.Minute)
		if rt.runtimeSettings != nil {
			rt.limitSource(l.perHook, runtimesettings.KeyBuildHookTriggersPerMinute)
			rt.limitSource(l.refused, runtimesettings.KeyBuildHookTriggersPerMinute)
		}
	})
	return l
}

type buildHookPayload struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// readBuildHookPayload takes title and body from query or a JSON body; any other body is ignored so a CMS can post whatever it likes.
func readBuildHookPayload(r *http.Request) buildHookPayload {
	p := buildHookPayload{Title: r.URL.Query().Get("title"), Body: r.URL.Query().Get("body")}
	if r.Body != nil {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, int64(envInt(envBuildHookBodyMax, defaultBuildHookBody))))
		var j buildHookPayload
		if json.Unmarshal(raw, &j) == nil {
			if j.Title != "" {
				p.Title = j.Title
			}
			if j.Body != "" {
				p.Body = j.Body
			}
		}
	}
	limit := envInt(envBuildHookFieldMax, defaultBuildHookField)
	p.Title, p.Body = clipBuildHookField(p.Title, limit), clipBuildHookField(p.Body, limit)
	return p
}

func clipBuildHookField(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
	if len(s) > limit {
		s = strings.ToValidUTF8(s[:limit], "")
	}
	return s
}

// handleBuildHookTrigger is the public hook URL. Unknown id and wrong token answer the same 404 so the URL leaks nothing.
func (rt *Router) handleBuildHookTrigger(w http.ResponseWriter, r *http.Request) {
	id, token := r.PathValue("id"), r.PathValue("token")
	lim := rt.buildHookLimits()
	ip := clientIP(r)
	if ok, retry := lim.failures.allow("probe:" + ip); !ok {
		tooManyBuildHookRequests(w, retry)
		return
	}
	hook, err := rt.buildHooks.GetBuildHook(r.Context(), id)
	want := hook.TokenHash
	if err != nil {
		want = ""
	}
	got := hashToken(token)
	if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 || want == "" {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	// Refused sources spend their own bucket, so they are throttled without draining the allowed callers' budget.
	if !buildHookSourceAllowed(hook.AllowedCIDRs, ip) {
		if ok, retry := lim.refused.allow(id); !ok {
			rt.refuseBuildHook(r, hook, http.StatusTooManyRequests, "refused: source address not allowed, rate limited")
			tooManyBuildHookRequests(w, retry)
			return
		}
		rt.refuseBuildHook(r, hook, http.StatusForbidden, "refused: source address not allowed")
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	if ok, retry := lim.perHook.allow(id); !ok {
		rt.refuseBuildHook(r, hook, http.StatusTooManyRequests, "refused: rate limited")
		tooManyBuildHookRequests(w, retry)
		return
	}
	payload := readBuildHookPayload(r)
	rt.auditBuildHookTrigger(r, hook, http.StatusAccepted)
	if err := rt.buildHooks.RecordBuildHookTrigger(r.Context(), id, "triggered", time.Now()); err != nil {
		rt.logger.Warn("api: build hook: record trigger failed", slog.String("hook_id", id), slog.String("error", err.Error()))
	}
	req := rt.saveBuildHookRequest(r.Context(), hook, store.BuildHookRequest{Outcome: store.BuildHookRequestAccepted, Result: "triggered", Ref: hook.Branch})
	go rt.runBuildHook(context.WithoutCancel(r.Context()), hook, payload, req.ID, &gitCommit{ref: hook.Branch})
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "build triggered"})
}

// buildHookSourceAllowed reports whether ip (from the trusted proxy path) is inside the allowlist; an empty list allows any source.
func buildHookSourceAllowed(cidrs []string, ip string) bool {
	if len(cidrs) == 0 {
		return true
	}
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, c := range cidrs {
		if p, err := netip.ParsePrefix(c); err == nil && p.Contains(addr) {
			return true
		}
	}
	return false
}

// refuseBuildHook audits and stamps the first refusal per hook per window; the rest are dropped to cap audit and store writes.
func (rt *Router) refuseBuildHook(r *http.Request, h store.BuildHook, status int, result string) {
	if first, _ := rt.buildHookLimits().refusalLog.allow(h.ID); !first {
		return
	}
	rt.auditBuildHookTrigger(r, h, status)
	rt.saveBuildHookRequest(r.Context(), h, store.BuildHookRequest{Outcome: store.BuildHookRequestRefused, Reason: strings.TrimPrefix(result, "refused: "), Ref: h.Branch})
	if err := rt.buildHooks.RecordBuildHookRefusal(r.Context(), h.ID, result, time.Now()); err != nil {
		rt.logger.Warn("api: build hook: record refusal failed", slog.String("hook_id", h.ID), slog.String("error", err.Error()))
	}
}

func tooManyBuildHookRequests(w http.ResponseWriter, retry time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
	writeError(w, http.StatusTooManyRequests, "too many requests")
}

// auditBuildHookTrigger logs the call with the secret redacted from the path.
func (rt *Router) auditBuildHookTrigger(r *http.Request, h store.BuildHook, status int) {
	clone := r.Clone(r.Context())
	u := *r.URL
	u.Path = loggablePath(u.Path)
	clone.URL = &u
	rt.recordAudit(r.Context(), clone, AbilityDeploy, "webhook", h.ID, h.ServiceName+"/"+h.Name, status)
}

// runBuildHook deploys the app's git source and stores the outcome on the hook and its request.
func (rt *Router) runBuildHook(ctx context.Context, h store.BuildHook, p buildHookPayload, requestID string, commit *gitCommit) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(envInt(envBuildHookTimeout, defaultBuildHookTO))*time.Second)
	defer cancel()
	ctx = withGitCommit(ctx, commit)
	finish := func(result string) {
		// A deploy that used up its time limit leaves ctx dead; its outcome must still be stored.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Duration(envInt(envBuildHookSave, defaultBuildHookSave))*time.Second)
		defer cancel()
		if err := rt.buildHooks.RecordBuildHookResult(ctx, h.ID, result); err != nil {
			rt.logger.Warn("api: build hook: record result failed", slog.String("hook_id", h.ID), slog.String("error", err.Error()))
		}
		if requestID == "" {
			return
		}
		if err := rt.buildHooks.SetBuildHookRequestOutcome(ctx, requestID, commit.ref, commit.sha, result); err != nil {
			rt.logger.Warn("api: build hook: record request outcome failed", slog.String("hook_id", h.ID), slog.String("error", err.Error()))
		}
	}
	defer safego.RecoverThen("build hook", func() { finish("failed: " + panicRunMessage) })
	finish(rt.executeBuildHook(ctx, h, p))
}

func (rt *Router) executeBuildHook(ctx context.Context, h store.BuildHook, p buildHookPayload) string {
	if why := rt.appProtectedReason(ctx, h.ServiceName); why != "" {
		rt.noteLockSkip(ctx, h.ServiceName, "Build hook deploy skipped", why)
		return "skipped: " + why
	}
	if frozen, reason := rt.freezeStatus(ctx, h.ServiceName); frozen {
		return "skipped: deploy freeze active: " + reason
	}
	branch := h.Branch
	if branch == "" {
		gs, err := rt.gitSources.GetGitSource(ctx, h.ServiceName)
		if err != nil {
			return "failed: no git source connected"
		}
		branch = gs.Branch
	}
	commit := gitCommitFrom(ctx)
	if commit != nil {
		commit.ref = branch
	}
	// A person running a request again stays the requester; a hook call has none.
	actor, byPerson := gitDeployActorFrom(ctx)
	if !byPerson {
		actor = ApprovalActor{Type: "build_hook", ID: h.ID, Name: h.ServiceName + "/" + h.Name}
	}
	args := map[string]string{buildHookArgBranch: branch, buildHookArgHook: h.Name}
	if p.Title != "" {
		args[buildHookArgTitle] = p.Title
	}
	if p.Body != "" {
		args[buildHookArgBody] = p.Body
	}
	if rt.deploySafety != nil {
		hr := deploy.HeldRequest{Kind: deploy.HeldKindGit, CheckoutRef: branch, CommitLabel: branch, Branch: branch, BuildArgs: args}
		if _, protected, _ := rt.protectedEnvironmentOf(ctx, h.ServiceName); protected {
			var sha string
			if commit != nil {
				sha = commit.pin
			}
			if sha == "" {
				var err error
				if sha, err = rt.pinBranchSHA(ctx, h.ServiceName, branch); err != nil {
					return "failed: " + err.Error()
				}
			}
			if commit != nil {
				commit.sha = sha
			}
			hr.CheckoutRef, hr.CommitLabel, hr.CommitSHA = sha, sha, sha
		}
		if handled, _, hmsg := rt.holdIfProtected(ctx, h.ServiceName, hr, h.ServiceName+":"+branch, store.DeployAttemptSourceWebhook, actor); handled {
			return "held: " + strings.TrimSpace(hmsg)
		}
	}
	if rt.deploySafety != nil {
		// A freeze hold released later must stay filed under the hook, not system.
		ctx = withGitDeployActor(ctx, actor)
	}
	msg, err := rt.triggerGitDeploy(withExtraBuildArgs(ctx, args), h.ServiceName, branch, store.DeployAttemptSourceWebhook)
	if err != nil {
		rt.logger.Warn("api: build hook: deploy failed", slog.String("hook_id", h.ID), slog.String("name", h.ServiceName), slog.String("error", err.Error()))
		return "failed: " + err.Error()
	}
	if strings.HasPrefix(msg, gatedAcceptedPrefix) || strings.HasPrefix(msg, "ignored: ") || strings.HasPrefix(msg, "held:") {
		return msg
	}
	if msg == "" {
		return "deployed"
	}
	return "deployed: " + strings.TrimSpace(msg)
}

// mergeBuildArgs layers hook-supplied args over the app's own, copying so the shared spec map is never mutated.
func mergeBuildArgs(base, extra map[string]string) map[string]string {
	if len(extra) == 0 {
		return base
	}
	out := make(map[string]string, len(base)+len(extra))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}
