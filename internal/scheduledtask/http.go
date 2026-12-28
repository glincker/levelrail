package scheduledtask

import (
	"context"
	"errors"
	"fmt"
	"github.com/glincker/levelrail/internal/spec"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// HTTPTarget wakes an app if it sleeps, waits until it can answer, and
// returns the base URL its HTTP port is reachable on from the control plane.
type HTTPTarget interface {
	Prepare(ctx context.Context, svc *store.DesiredService) (baseURL string, err error)
}

// HTTPConfigStore loads the request an http-mode job sends.
type HTTPConfigStore interface {
	GetScheduledTaskHTTP(ctx context.Context, taskID string) (store.ScheduledTaskHTTP, error)
}

// Headers sent on every http-mode invocation so the app can tell a job call
// from user traffic and correlate it with run history.
const (
	HeaderJobRun        = "X-Job-Run"
	HeaderJobName       = "X-Job-Name"
	HeaderJobBackground = "X-Job-Background"
)

// httpTimeout picks the attempt timeout: an explicit per-job value wins, then
// the longer background timeout for background jobs, then the default.
func (r *Runner) httpTimeout(task store.ScheduledTask, cfg store.ScheduledTaskHTTP) time.Duration {
	if r.Timeout > 0 || task.TimeoutSeconds > 0 {
		return r.attemptTimeout(task)
	}
	if !cfg.Background {
		if d := runtimeHTTPTimeout(); d > 0 {
			return d
		}
		return r.attemptTimeout(task)
	}
	return r.limits().BackgroundTimeout
}

// attemptHTTP performs one invocation of the job's HTTP target.
func (r *Runner) attemptHTTP(runCtx context.Context, task store.ScheduledTask, runID string) result {
	svc, err := r.Apps.GetDesiredService(runCtx, task.ServiceName)
	if err != nil {
		return result{
			status: store.ScheduledTaskStatusFailed, message: "load app: " + err.Error(),
			infraErr: fmt.Errorf("scheduledtask: run %q: load service %q: %w", task.ID, task.ServiceName, err),
		}
	}
	res := result{nodeID: svc.NodeID}
	if r.Target == nil || r.HTTPConfigs == nil {
		res.status, res.output = store.ScheduledTaskStatusFailed, "http jobs are not available on this control plane"
		return res
	}
	cfg, err := r.HTTPConfigs.GetScheduledTaskHTTP(runCtx, task.ID)
	if err != nil {
		res.status, res.output = store.ScheduledTaskStatusFailed, "load http target: "+err.Error()
		return res
	}

	res.secrets = r.appSecretValues(runCtx, svc)
	timeout := r.httpTimeout(task, cfg)
	execCtx, cancel := context.WithTimeout(runCtx, timeout)
	defer cancel()

	base, err := r.Target.Prepare(execCtx, svc)
	if err != nil {
		return r.httpFailure(runCtx, execCtx, res, timeout, "wake app: "+err.Error(), store.ScheduledTaskStatusContainerNotRunning)
	}
	target, err := joinTarget(base, cfg.Path)
	if err != nil {
		res.status, res.output = store.ScheduledTaskStatusFailed, err.Error()
		return res
	}

	var body io.Reader
	if cfg.Body != "" {
		body = strings.NewReader(cfg.Body)
	}
	req, err := http.NewRequestWithContext(execCtx, orMethod(cfg.Method), target, body)
	if err != nil {
		res.status, res.output = store.ScheduledTaskStatusFailed, "build request: "+err.Error()
		return res
	}
	headerSecrets, err := r.applyJobHeaders(runCtx, req, cfg.Headers, svc)
	res.secrets = append(res.secrets, headerSecrets...)
	if err != nil {
		res.status, res.output = store.ScheduledTaskStatusFailed, err.Error()
		return res
	}
	req.Header.Set(HeaderJobRun, runID)
	req.Header.Set(HeaderJobName, task.Name)
	if cfg.Background {
		req.Header.Set(HeaderJobBackground, "1")
	}
	if cfg.Body != "" {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := r.httpClient().Do(req)
	if err != nil {
		return r.httpFailure(runCtx, execCtx, res, timeout, "request failed: "+err.Error(), store.ScheduledTaskStatusFailed)
	}
	defer func() { _ = resp.Body.Close() }()

	capped := newTailCappedWriter(r.outputCap(), res.secrets...)
	_, copyErr := io.Copy(capped, resp.Body)
	code := resp.StatusCode
	res.exitCode = &code
	switch {
	case copyErr != nil:
		// A body cut short may end inside a secret and is not a finished job, whatever the status code.
		res.output = capped.cut()
		if execCtx.Err() != nil {
			return r.httpFailure(runCtx, execCtx, res, timeout, "reading response: "+copyErr.Error(), store.ScheduledTaskStatusFailed)
		}
		res.status, res.message = store.ScheduledTaskStatusFailed, "reading response: "+copyErr.Error()
	case code >= 200 && code < 300:
		res.output, res.status = capped.String(), store.ScheduledTaskStatusSuccess
	default:
		res.output, res.status = capped.String(), store.ScheduledTaskStatusFailed
		res.message = fmt.Sprintf("app answered HTTP %d", code)
	}
	return res
}

// appSecretValues lists the app's secrets to mask in a response body; best effort, as in exec mode.
func (r *Runner) appSecretValues(ctx context.Context, svc *store.DesiredService) []string {
	if r.Specs == nil || r.Resolver == nil {
		return nil
	}
	rt, err := r.Resolver(svc.NodeID)
	if err != nil {
		return nil
	}
	secrets, err := r.Specs.JobSecretValues(ctx, svc, rt)
	if err != nil {
		return nil
	}
	return slices.Clone(secrets)
}

// httpFailure classifies a transport-level failure as a shutdown, a timeout
// or the given fallback status.
func (r *Runner) httpFailure(runCtx, execCtx context.Context, res result, timeout time.Duration, msg, fallback string) result {
	switch {
	case isReplaced(runCtx):
		res.status, res.output = store.ScheduledTaskStatusReplaced, replacedOutputMessage
	case isCancelled(runCtx):
		res.status, res.message = store.ScheduledTaskStatusInterrupted, cancelledHTTPMessage
	case errors.Is(runCtx.Err(), context.Canceled):
		res.status, res.output = store.ScheduledTaskStatusInterrupted, shutdownMessage
	case errors.Is(execCtx.Err(), context.DeadlineExceeded):
		res.status, res.message = store.ScheduledTaskStatusTimeout, fmt.Sprintf("request timed out after %s", timeout)
		if res.output == "" {
			res.output = res.message
		}
	default:
		res.status, res.output = fallback, msg
	}
	return res
}

// appClient never follows redirects: a job calls its own app, not wherever the
// app points it. The target is the app's own published port, so the shared
// SSRF-guarded client (which refuses loopback) does not apply.
var appClient = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (r *Runner) httpClient() *http.Client {
	if r.Client != nil {
		return r.Client
	}
	return appClient
}

func orMethod(m string) string {
	if m == "" {
		return http.MethodPost
	}
	return m
}

// joinTarget joins a base URL and an absolute path, refusing a path that
// could redirect the call to another host.
func joinTarget(base, path string) (string, error) {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return "", fmt.Errorf("path %q must start with a single /", path)
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("base url %q: %w", base, err)
	}
	ref, err := url.Parse(path)
	if err != nil || ref.Host != "" || ref.Scheme != "" {
		return "", fmt.Errorf("path %q is not a plain path", path)
	}
	return u.ResolveReference(ref).String(), nil
}

// applyJobHeaders sets the configured headers. A secretRef is read now (app
// secrets first, as containers do, then plain env), so the value is never
// stored, and a failure names only the variable, never a value. It returns the values read.
func (r *Runner) applyJobHeaders(ctx context.Context, req *http.Request, headers []store.ScheduledTaskHeader, svc *store.DesiredService) ([]string, error) {
	var secrets []string
	for _, h := range headers {
		if h.SecretRef == "" {
			req.Header.Set(h.Name, h.Value)
			continue
		}
		v, err := r.resolveHeaderSecret(ctx, svc, h.SecretRef)
		if err != nil {
			return secrets, fmt.Errorf("header %s: %w", h.Name, err)
		}
		if v == "" {
			return secrets, fmt.Errorf("header %s: secret %s is not set on the app", h.Name, h.SecretRef)
		}
		secrets = append(secrets, v)
		req.Header.Set(h.Name, h.Prefix+v)
	}
	return secrets, nil
}

func (r *Runner) resolveHeaderSecret(ctx context.Context, svc *store.DesiredService, name string) (string, error) {
	for _, ref := range svc.SecretEnv {
		if ref.Name != name {
			continue
		}
		if r.Secrets == nil {
			return "", fmt.Errorf("secret %s cannot be read: no secret resolver is configured", name)
		}
		if err := spec.AppNamespace(svc.Name); err != nil {
			return "", fmt.Errorf("secret %s cannot be read: %w", name, err)
		}
		ok, err := r.Secrets.Exists(ctx, svc.Name, name)
		if err != nil || !ok {
			if err != nil {
				return "", fmt.Errorf("check secret %s failed", name)
			}
			break
		}
		v, err := r.Secrets.Resolve(ctx, svc.Name, name)
		if err != nil {
			return "", fmt.Errorf("resolve secret %s failed", name)
		}
		return v, nil
	}
	return svc.Env[name], nil
}
