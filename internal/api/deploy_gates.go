package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

const (
	envDeployGateAllowPrivate = "APP_DEPLOY_GATE_ALLOW_PRIVATE"
	deployGateDefaultTimeout  = 30
	deployGateMaxTimeout      = 120
	deployGateSecretKey       = "signing_secret"
	deployGateTraceStep       = "external_gate"
)

var deployGateClient = func() *http.Client { return netguard.NewClientAllowing(envDeployGateAllowPrivate) }

type deployGateStore interface {
	SaveDeployGate(ctx context.Context, g store.DeployGate) error
	GetDeployGate(ctx context.Context, app string) (*store.DeployGate, error)
	DeleteDeployGate(ctx context.Context, app string) error
	AddDeployGateRun(ctx context.Context, app string, r store.DeployGateRun) error
	ListDeployGateRuns(ctx context.Context, app string) ([]store.DeployGateRun, error)
}

type deployGateRequest struct {
	URL            string `json:"url"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	OnTimeout      string `json:"on_timeout"`
	// RotateSecret issues a new signing secret.
	RotateSecret bool `json:"rotate_secret,omitempty"`
}

type externalGateResource struct {
	Configured     bool   `json:"configured"`
	URL            string `json:"url"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	OnTimeout      string `json:"on_timeout"`
	// SigningSecret is returned once, when it is created.
	SigningSecret string                `json:"signing_secret,omitempty"`
	Runs          []store.DeployGateRun `json:"runs"`
}

// deployGateScope is the secrets store namespace of an app's gate.
func deployGateScope(app string) string { return store.DeployGateSecretsPrefix + app }

func (rt *Router) deployGates(w http.ResponseWriter) (deployGateStore, bool) {
	// ref: 17b249efb6c4
	s, ok := rt.gitSources.(deployGateStore)
	if !ok || rt.gitConnSecrets == nil {
		writeError(w, http.StatusNotImplemented, "deploy gates need secrets to be configured on this control plane")
		return nil, false
	}
	return s, true
}

func deployGateAllowsPrivate() bool {
	v, err := strconv.ParseBool(os.Getenv(envDeployGateAllowPrivate))
	return err == nil && v
}

func validateDeployGateURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	private := deployGateAllowsPrivate()
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && (!private || u.Scheme != "http")) {
		return "", errors.New("url must be an https URL without credentials")
	}
	if ip, perr := netip.ParseAddr(u.Hostname()); perr == nil && netguard.IsBlocked(ip) && !private {
		return "", fmt.Errorf("url points at a private address, set %s to allow it", envDeployGateAllowPrivate)
	}
	return u.String(), nil
}

func (rt *Router) externalGateResource(ctx context.Context, s deployGateStore, app string) (externalGateResource, error) {
	out := externalGateResource{Runs: []store.DeployGateRun{}}
	g, err := s.GetDeployGate(ctx, app)
	if err != nil || g == nil {
		return out, err
	}
	out.Configured, out.URL, out.TimeoutSeconds, out.OnTimeout = true, g.URL, g.TimeoutSeconds, g.OnTimeout
	out.Runs, err = s.ListDeployGateRuns(ctx, app)
	return out, err
}

// handleGetExternalGate reports an app's external gate and its recent answers.
func (rt *Router) handleGetExternalGate(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.deployGates(w)
	if !ok {
		return
	}
	out, err := rt.externalGateResource(r.Context(), s, r.PathValue("name"))
	if err != nil {
		rt.internalError(w, "api: get deploy gate", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePutExternalGate sets the gate every deploy of the app must pass before going live.
func (rt *Router) handlePutExternalGate(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.deployGates(w)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if _, err := rt.apps.GetDesiredService(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: put deploy gate: load app", err)
		return
	}
	req, ok := decodeJSON[deployGateRequest](w, r, 1<<12)
	if !ok {
		return
	}
	gateURL, err := validateDeployGateURL(req.URL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.TimeoutSeconds == 0 {
		req.TimeoutSeconds = deployGateDefaultTimeout
	}
	if req.OnTimeout == "" {
		req.OnTimeout = deploy.GatePolicyFail
	}
	if req.TimeoutSeconds < 1 || req.TimeoutSeconds > deployGateMaxTimeout || (req.OnTimeout != deploy.GatePolicyPass && req.OnTimeout != deploy.GatePolicyFail) {
		writeError(w, http.StatusBadRequest, "timeout_seconds must be 1 to 120 and on_timeout pass or fail")
		return
	}
	old, err := s.GetDeployGate(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: put deploy gate", err)
		return
	}
	secret := ""
	if old == nil || req.RotateSecret {
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			rt.internalError(w, "api: put deploy gate: secret", err)
			return
		}
		secret = hex.EncodeToString(raw)
		if err := rt.gitConnSecrets.SetValue(r.Context(), deployGateScope(name), deployGateSecretKey, secret); err != nil {
			rt.internalError(w, "api: put deploy gate: store secret", err)
			return
		}
	}
	if err := s.SaveDeployGate(r.Context(), store.DeployGate{AppName: name, URL: gateURL, TimeoutSeconds: req.TimeoutSeconds, OnTimeout: req.OnTimeout}); err != nil {
		rt.internalError(w, "api: put deploy gate", err)
		return
	}
	out, err := rt.externalGateResource(r.Context(), s, name)
	if err != nil {
		rt.internalError(w, "api: put deploy gate", err)
		return
	}
	noStore(w)
	out.SigningSecret = secret
	writeJSON(w, http.StatusOK, out)
}

// handleDeleteExternalGate removes the gate and its secret.
func (rt *Router) handleDeleteExternalGate(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.deployGates(w)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if err := s.DeleteDeployGate(r.Context(), name); err != nil {
		rt.internalError(w, "api: delete deploy gate", err)
		return
	}
	if err := rt.gitConnSecrets.DeleteAll(r.Context(), deployGateScope(name)); err != nil {
		rt.internalError(w, "api: delete deploy gate secret", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// checkExternalGate asks the app's gate, if it has one. Anything that stops the question
// from being asked refuses the deploy: a configured gate fails closed.
func (rt *Router) checkExternalGate(ctx context.Context, app, deployID, image, commit string) error {
	_, err := rt.askExternalGate(ctx, app, deployID, image, commit)
	return err
}

// gateAnswer is an asked gate, kept so a deploy whose attempt does not exist yet can still trace it.
type gateAnswer struct {
	status, reason string
	started, ended time.Time
}

// askExternalGate is checkExternalGate that also reports the answer, nil when there is no gate.
func (rt *Router) askExternalGate(ctx context.Context, app, deployID, image, commit string) (*gateAnswer, error) {
	s, ok := rt.gitSources.(deployGateStore)
	if !ok {
		return nil, nil
	}
	g, err := s.GetDeployGate(ctx, app)
	if err != nil {
		return nil, fmt.Errorf("%w: could not read the gate", deploy.ErrGateRefused)
	}
	if g == nil {
		return nil, nil
	}
	if rt.gitConnSecrets == nil {
		return nil, fmt.Errorf("%w: the signing secret is unavailable", deploy.ErrGateRefused)
	}
	secret, err := rt.gitConnSecrets.Resolve(ctx, deployGateScope(app), deployGateSecretKey)
	if err != nil {
		return nil, fmt.Errorf("%w: the signing secret is unavailable", deploy.ErrGateRefused)
	}
	started := time.Now()
	rt.traceExternalGate(ctx, deployID, gateAnswer{status: store.TraceStatusRunning, started: started})
	res := deploy.CallGate(ctx, deployGateClient(), g.URL, secret, time.Duration(g.TimeoutSeconds)*time.Second, g.OnTimeout,
		deploy.GatePayload{App: app, DeployID: deployID, Image: image, CommitSHA: commit})
	status := store.TraceStatusDone
	switch {
	case !res.Allowed:
		status = store.TraceStatusFailed
	case res.Status != deploy.GatePassed:
		status = store.TraceStatusWarning
	}
	answer := &gateAnswer{status: status, reason: res.Status + ": " + res.Reason, started: started, ended: time.Now()}
	rt.traceExternalGate(ctx, deployID, *answer)
	if err := s.AddDeployGateRun(context.WithoutCancel(ctx), app, store.DeployGateRun{DeployID: deployID, Status: res.Status, Allowed: res.Allowed, Reason: res.Reason, CreatedAt: time.Now()}); err != nil {
		rt.logger.Warn("api: record deploy gate run failed", slog.String("app", app), slog.String("error", err.Error()))
	}
	if !res.Allowed {
		return answer, fmt.Errorf("%w: %s", deploy.ErrGateRefused, res.Reason)
	}
	return answer, nil
}

func (rt *Router) traceExternalGate(ctx context.Context, deployID string, a gateAnswer) {
	sink, ok := rt.deployAttempts.(interface {
		SaveDeployTraceStep(ctx context.Context, s store.DeployTraceStep) error
	})
	if !ok || deployID == "" {
		return
	}
	s := store.DeployTraceStep{AttemptID: deployID, Key: deployGateTraceStep, Step: deployGateTraceStep, Status: a.status, Reason: a.reason, StartedAt: a.started, EndedAt: a.ended}
	if err := sink.SaveDeployTraceStep(context.WithoutCancel(ctx), s); err != nil {
		rt.logger.Warn("api: trace deploy gate failed", slog.String("deploy_id", deployID), slog.String("error", err.Error()))
	}
}

// checkExternalGateForAttempt is checkExternalGate for a build about to commit.
func (rt *Router) checkExternalGateForAttempt(ctx context.Context, id string) error {
	// A queued build commits on a context whose request has ended; cancellation is checked by the caller.
	ctx = context.WithoutCancel(ctx)
	if id == "" || rt.deployAttempts == nil {
		return nil
	}
	a, err := rt.deployAttempts.GetDeployAttempt(ctx, id)
	if errors.Is(err, store.ErrDeployAttemptNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w: could not read the deploy: %w", deploy.ErrGateRefused, err)
	}
	return rt.checkExternalGate(ctx, a.ServiceName, id, a.Image, a.CommitSHA)
}

func gateRefusal(err error) (string, bool) {
	if errors.Is(err, deploy.ErrGateRefused) {
		return err.Error(), true
	}
	return "", false
}
