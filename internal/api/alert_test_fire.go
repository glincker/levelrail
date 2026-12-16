package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// AuditActionAlertTestFire is the audit action for a manual alert rule test send.
const AuditActionAlertTestFire = "alert.test_fire"

const (
	testFireDelivered = "delivered"
	testFireNoChannel = "no_channel"
	testFireFailed    = "failed"
	// testFireDefaultPerMinute only applies when no runtime settings service is wired.
	testFireDefaultPerMinute = 3
)

// AlertRuleTester sends one test message through a rule's own notify path.
// *alerting.DeployDispatcher satisfies it.
type AlertRuleTester interface {
	SendRuleTest(ctx context.Context, r alerting.Rule) error
}

type alertTestTarget struct {
	ChannelID string `json:"channel_id,omitempty"`
	Name      string `json:"name"`
	Outcome   string `json:"outcome"`
	Reason    string `json:"reason,omitempty"`
}

type alertTestResponse struct {
	RuleID  string            `json:"rule_id"`
	Outcome string            `json:"outcome"`
	Reason  string            `json:"reason,omitempty"`
	Test    bool              `json:"test"`
	Targets []alertTestTarget `json:"targets"`
}

// testFireLimiter counts test sends per rule in a sliding minute.
type testFireLimiter struct {
	mu   sync.Mutex
	sent map[string][]time.Time
}

var alertTestFireLimiter = &testFireLimiter{sent: map[string][]time.Time{}}

func (l *testFireLimiter) allow(ruleID string, limit int, now time.Time) bool {
	// ref: 1f5f8c16e3cc
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-time.Minute)
	kept := l.sent[ruleID][:0]
	for _, t := range l.sent[ruleID] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= limit {
		l.sent[ruleID] = kept
		return false
	}
	l.sent[ruleID] = append(kept, now)
	return true
}

// handleTestAlertRule sends one immediate test message through the rule's own channel, never grouped, delayed or counted toward rule state.
func (rt *Router) handleTestAlertRule(w http.ResponseWriter, r *http.Request) {
	tester, _ := rt.notificationChannelTester.(AlertRuleTester)
	if rt.alertRules == nil || tester == nil {
		writeError(w, http.StatusNotImplemented, "alert rule testing is not configured on this control plane")
		return
	}
	name := r.PathValue("name")
	rule, err := rt.alertRules.GetRule(r.Context(), r.PathValue("id"))
	if errors.Is(err, alerting.ErrRuleNotFound) || (err == nil && rule.ResourceID != resourceIDForApp(name)) {
		writeError(w, http.StatusNotFound, "alert rule not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: test alert rule: load rule failed", err)
		return
	}
	limit := testFireDefaultPerMinute
	if rs := rt.RuntimeSettings(); rs != nil {
		limit = rs.Int(r.Context(), runtimesettings.KeyAlertsTestFirePerMinute)
	}
	if !alertTestFireLimiter.allow(rule.ID, limit, time.Now()) {
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, fmt.Sprintf("this rule can send %d tests a minute; wait a moment", limit))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), notificationChannelTestTimeout)
	defer cancel()
	if typ, id, _, ok := rt.currentActor(r); ok && typ == store.PrincipalTypeUser {
		ctx = alerting.WithPushAudience(ctx, alerting.PushAudience{UserID: id})
	}
	resp := rt.sendAlertTests(ctx, tester, *rule)
	rt.auditAlertTestFire(r, name, resp)
	writeJSON(w, http.StatusOK, resp)
}

// sendAlertTests sends to the rule's own channel and every channel a real fire would route to, skipping noise control.
func (rt *Router) sendAlertTests(ctx context.Context, tester AlertRuleTester, rule alerting.Rule) alertTestResponse {
	resp := alertTestResponse{RuleID: rule.ID, Test: true, Targets: []alertTestTarget{}}
	names := map[string]string{}
	if rt.notificationChannels != nil {
		if list, err := rt.notificationChannels.ListNotificationChannels(ctx); err == nil {
			for _, c := range list {
				names[c.ID] = c.Name
			}
		}
	}
	add := func(rl alerting.Rule, label string) {
		t := alertTestTarget{ChannelID: rl.ChannelID, Name: label, Outcome: testFireDelivered}
		if n := names[rl.ChannelID]; n != "" {
			t.Name = n
		}
		switch err := tester.SendRuleTest(ctx, rl); {
		case errors.Is(err, alerting.ErrRuleTestNoChannel):
			return
		case err != nil:
			t.Outcome, t.Reason = testFireFailed, err.Error()
		}
		resp.Targets = append(resp.Targets, t)
	}
	add(rule, "rule destination")
	routeSrc, _ := rt.apps.(alerting.AlertRouteSource)
	if routeSrc != nil && rt.notificationChannels != nil {
		plan, err := rt.planTestRoutes(ctx, routeSrc, rule)
		if err != nil {
			resp.Targets = append(resp.Targets, alertTestTarget{Name: "alert routes", Outcome: testFireFailed, Reason: err.Error()})
		}
		for _, t := range plan.Deliver {
			c := rule
			c.ChannelID, c.NotifyKind, c.NotifyURL = t.Channel.ID, t.Channel.Kind, t.Channel.NotifyURL
			add(c, t.Channel.Name)
		}
	}
	resp.Outcome = testFireNoChannel
	for _, t := range resp.Targets {
		switch {
		case t.Outcome == testFireDelivered:
			resp.Outcome, resp.Reason = testFireDelivered, ""
		case resp.Outcome != testFireDelivered && resp.Reason == "":
			resp.Outcome, resp.Reason = testFireFailed, t.Reason
		}
	}
	if resp.Outcome == testFireNoChannel {
		resp.Reason = "this rule has no notification channel"
	}
	return resp
}

// planTestRoutes uses the same matcher as a real fire, so the operator sees where the alert would go.
func (rt *Router) planTestRoutes(ctx context.Context, src alerting.AlertRouteSource, rule alerting.Rule) (alerting.RoutePlan, error) {
	s, err := alerting.SubjectForRule(ctx, src, rule)
	if err != nil {
		return alerting.RoutePlan{}, err
	}
	return alerting.BuildRoutePlan(ctx, src, rt.notificationChannels, s, rule.ChannelID, rule.ChannelID != "" || rule.NotifyURL != "" || rule.NotifyKind == alerting.NotifyWebpush)
}

// auditAlertTestFire records who sent the test and the outcome; the reason stays out because it can echo a target URL.
func (rt *Router) auditAlertTestFire(r *http.Request, app string, resp alertTestResponse) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	a := rt.accessActor(r)
	detail, _ := json.Marshal(map[string]string{"app": app, "rule_id": resp.RuleID, "outcome": resp.Outcome})
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityWrite, Method: r.Method, Path: r.URL.Path, StatusCode: http.StatusOK,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action:     AuditActionAlertTestFire, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: alert test audit save failed", slog.String("error", err.Error()))
	}
}
