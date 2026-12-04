package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	promoteSoakCode           = "promote_soak"
	promoteSoakOverrideAction = "app.promote.soak_override"
)

// PromoteSoakStore is what the soak gate reads; *store.DB satisfies it.
type PromoteSoakStore interface {
	GetConditionsForControllers(ctx context.Context, controllerNames []string) (map[string][]reconcile.Condition, error)
	ListDeployAttempts(ctx context.Context, serviceName string) ([]store.DeployAttempt, error)
	LatestResourceChangeAt(ctx context.Context, kind, name string) (time.Time, bool, error)
}

// PromoteSoak is how far a source app is through the minimum healthy time.
type PromoteSoak struct {
	RequiredSeconds  int64 `json:"required_seconds"`
	HealthySeconds   int64 `json:"healthy_seconds"`
	RemainingSeconds int64 `json:"remaining_seconds"`
	Healthy          bool  `json:"healthy"`
}

// Message explains an unmet gate in words.
func (s PromoteSoak) Message(source string) string {
	// ref: fc80d6fd09f7
	need := time.Duration(s.RequiredSeconds) * time.Second
	if !s.Healthy {
		return fmt.Sprintf("source app %s is not healthy now, promotion needs %s of continuous health", source, need)
	}
	return fmt.Sprintf("source app %s has been healthy and unchanged for %s, promotion needs %s (%s left)",
		source, time.Duration(s.HealthySeconds)*time.Second, need, time.Duration(s.RemainingSeconds)*time.Second)
}

// PromoteSoakRequired reads the live minimum healthy time; 0 means the gate is off.
func PromoteSoakRequired(ctx context.Context, settings *runtimesettings.Service) time.Duration {
	d, err := time.ParseDuration(strings.TrimSpace(settings.String(ctx, runtimesettings.KeyPromoteMinHealthy)))
	if err != nil || d < 0 {
		return 0
	}
	return d
}

// EvaluatePromoteSoak measures healthy time from the later of the source's last
// recorded change (config or health status) and its last finished deploy.
func EvaluatePromoteSoak(ctx context.Context, st PromoteSoakStore, source string, required time.Duration, now time.Time) (PromoteSoak, error) {
	out := PromoteSoak{RequiredSeconds: int64(required / time.Second)}
	out.RemainingSeconds = out.RequiredSeconds
	conds, err := st.GetConditionsForControllers(ctx, []string{applicationControllerName(source)})
	if err != nil {
		return out, fmt.Errorf("load source conditions: %w", err)
	}
	if summarizeAppConditions(conds[applicationControllerName(source)]).Label != "Healthy" {
		return out, nil
	}
	since, ok, err := st.LatestResourceChangeAt(ctx, store.ResourceKindApp, source)
	if err != nil {
		return out, err
	}
	if !ok {
		return out, nil
	}
	attempts, err := st.ListDeployAttempts(ctx, source)
	if err != nil {
		return out, fmt.Errorf("load source deploy attempts: %w", err)
	}
	for _, a := range attempts {
		if a.Status == store.DeployAttemptStatusSucceeded && a.FinishedAt != nil && a.FinishedAt.After(since) {
			since = *a.FinishedAt
		}
	}
	out.Healthy = true
	if healthy := now.Sub(since); healthy > 0 {
		out.HealthySeconds = int64(healthy / time.Second)
	}
	out.RemainingSeconds = max(out.RequiredSeconds-out.HealthySeconds, 0)
	return out, nil
}

// promoteSoak returns nil when the gate is off.
func (rt *Router) promoteSoak(ctx context.Context, source string) (*PromoteSoak, error) {
	required := PromoteSoakRequired(ctx, rt.runtimeSettings)
	if required < time.Second {
		return nil, nil
	}
	st, ok := rt.apps.(PromoteSoakStore)
	if !ok {
		return nil, errors.New("promotion soak gate is set but this store cannot measure healthy time")
	}
	s, err := EvaluatePromoteSoak(ctx, st, source, required, time.Now())
	if err != nil {
		return nil, err
	}
	return &s, nil
}

type promoteSoakRefusal struct {
	Error string `json:"error"`
	Code  string `json:"code"`
	PromoteSoak
}

func writePromoteSoakRefusal(w http.ResponseWriter, source string, s PromoteSoak) {
	writeJSON(w, http.StatusConflict, promoteSoakRefusal{
		Error: s.Message(source) + "; set override_soak: true to promote anyway",
		Code:  promoteSoakCode, PromoteSoak: s,
	})
}

func (rt *Router) auditPromoteSoakOverride(r *http.Request, source, target string, s PromoteSoak) {
	a := rt.accessActor(r)
	b, _ := json.Marshal(map[string]any{
		"source": source, "target": target, "healthy": s.Healthy,
		"required_seconds": s.RequiredSeconds, "healthy_seconds": s.HealthySeconds,
	})
	rt.saveAppExpiryAudit(r.Context(), store.AuditEntry{
		ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityDeploy, Method: r.Method, Path: r.URL.Path, StatusCode: http.StatusAccepted,
		RemoteAddr: clientIP(r), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action: promoteSoakOverrideAction, Detail: string(b),
	})
}
