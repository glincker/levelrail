package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/accesspolicy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// membersImpactMax bounds the per-member second factor lookups behind one form.
const membersImpactMax = 500

type instanceSessionPolicyResource struct {
	MaxLifetime  string `json:"max_lifetime"`
	IdleTimeout  string `json:"idle_timeout"` // empty means no idle limit
	RememberDays int    `json:"remember_days"`
	RememberIdle string `json:"remember_idle"` // empty means no idle limit
	MaxSessions  int    `json:"max_concurrent_sessions"`
	ExpiryNotice string `json:"expiry_notice"`
	// Sources says per field whether the value is saved, from the environment or the default.
	Sources map[string]string `json:"sources"`
	// LiveSessions and LivePeople size a sign-out of everyone.
	LiveSessions int `json:"live_sessions"`
	LivePeople   int `json:"live_people"`
}

// instanceSessionPolicyRequest changes only the fields it carries.
type instanceSessionPolicyRequest struct {
	MaxLifetime  *string `json:"max_lifetime"`
	IdleTimeout  *string `json:"idle_timeout"`
	RememberDays *int    `json:"remember_days"`
	RememberIdle *string `json:"remember_idle"`
	MaxSessions  *int    `json:"max_concurrent_sessions"`
	ExpiryNotice *string `json:"expiry_notice"`
	Confirm      bool    `json:"confirm"`
}

// instanceSessionPolicyConflict lists what a save would do that needs confirm: true.
type instanceSessionPolicyConflict struct {
	Error   string   `json:"error"`
	Code    string   `json:"code"`
	Reasons []string `json:"reasons"`
	// EndsSessions counts live sessions already older than the new lifetime.
	EndsSessions int `json:"ends_sessions"`
}

// Reasons a session limit change asks for confirmation.
const (
	limitReasonWeakens  = "weakens"
	limitReasonEndsOwn  = "ends_your_session"
	limitReasonEndsLive = "ends_sessions"
)

type settingWrite struct {
	key string
	raw json.RawMessage
}

func (rt *Router) instanceSessionPolicy(r *http.Request) (instanceSessionPolicyResource, error) {
	ctx := r.Context()
	lim, err := rt.sessionLimits(ctx)
	if err != nil {
		return instanceSessionPolicyResource{}, err
	}
	out := instanceSessionPolicyResource{MaxLifetime: lim.Lifetime.String(), IdleTimeout: formatPolicyDuration(lim.Idle),
		RememberDays: lim.RememberDays, RememberIdle: formatPolicyDuration(lim.RememberIdle), MaxSessions: lim.MaxPerUser, ExpiryNotice: lim.Notice.String(), Sources: map[string]string{
			"max_lifetime":            rt.runtimeSettings.Source(ctx, runtimesettings.KeySessionsMaxLifetime),
			"idle_timeout":            rt.runtimeSettings.Source(ctx, runtimesettings.KeySessionsIdleTimeout),
			"remember_days":           rt.runtimeSettings.Source(ctx, runtimesettings.KeySessionsRememberDays),
			"remember_idle":           rt.runtimeSettings.Source(ctx, runtimesettings.KeySessionsRememberIdle),
			"max_concurrent_sessions": rt.runtimeSettings.Source(ctx, runtimesettings.KeySessionsMaxPerUser),
			"expiry_notice":           rt.runtimeSettings.Source(ctx, runtimesettings.KeySessionsExpiryNotice),
		}}
	if out.LiveSessions, out.LivePeople, err = rt.libSessions.LiveSessionCounts(ctx, time.Now()); err != nil {
		return instanceSessionPolicyResource{}, err
	}
	return out, nil
}

// handleGetInstanceSessionPolicy returns the instance-wide session limits.
func (rt *Router) handleGetInstanceSessionPolicy(w http.ResponseWriter, r *http.Request) {
	if !rt.runtimeSettingsOr501(w) {
		return
	}
	out, err := rt.instanceSessionPolicy(r)
	if err != nil {
		rt.internalError(w, "api: read instance session policy failed", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func jsonOf(v any) json.RawMessage {
	raw, _ := json.Marshal(v)
	return raw
}

// writes lists the settings the request changes. An empty or zero idle timeout means no idle limit.
func (q instanceSessionPolicyRequest) writes() []settingWrite {
	var out []settingWrite
	if q.MaxLifetime != nil {
		out = append(out, settingWrite{runtimesettings.KeySessionsMaxLifetime, jsonOf(strings.TrimSpace(*q.MaxLifetime))})
	}
	if q.IdleTimeout != nil {
		v := strings.TrimSpace(*q.IdleTimeout)
		if v == "" || v == "0" {
			v = runtimesettings.SessionLimitCeiling.String()
		}
		out = append(out, settingWrite{runtimesettings.KeySessionsIdleTimeout, jsonOf(v)})
	}
	if q.RememberDays != nil {
		out = append(out, settingWrite{runtimesettings.KeySessionsRememberDays, jsonOf(*q.RememberDays)})
	}
	if q.RememberIdle != nil {
		v := strings.TrimSpace(*q.RememberIdle)
		if v == "" || v == "0" {
			v = runtimesettings.SessionLimitCeiling.String()
		}
		out = append(out, settingWrite{runtimesettings.KeySessionsRememberIdle, jsonOf(v)})
	}
	if q.MaxSessions != nil {
		out = append(out, settingWrite{runtimesettings.KeySessionsMaxPerUser, jsonOf(*q.MaxSessions)})
	}
	if q.ExpiryNotice != nil {
		out = append(out, settingWrite{runtimesettings.KeySessionsExpiryNotice, jsonOf(strings.TrimSpace(*q.ExpiryNotice))})
	}
	return out
}

// apply is the limits as they would be after the request, which must already be validated.
func (q instanceSessionPolicyRequest) apply(l instanceSessionLimits) instanceSessionLimits {
	if q.MaxLifetime != nil {
		l.Lifetime, _ = time.ParseDuration(strings.TrimSpace(*q.MaxLifetime))
	}
	if q.RememberDays != nil {
		l.RememberDays = *q.RememberDays
	}
	if q.IdleTimeout != nil {
		l.Idle = requestedIdle(*q.IdleTimeout)
	}
	if q.RememberIdle != nil {
		l.RememberIdle = requestedIdle(*q.RememberIdle)
	}
	return l
}

// requestedIdle reads a validated idle timeout from a request, 0 meaning no limit.
func requestedIdle(v string) time.Duration {
	d, _ := time.ParseDuration(strings.TrimSpace(v))
	if d >= runtimesettings.SessionLimitCeiling {
		return 0
	}
	return d
}

func tighterIdle(cur, next time.Duration) bool { return next > 0 && (cur == 0 || next < cur) }

// handlePutInstanceSessionPolicy saves the instance-wide session limits. Every field is
// checked before the first write, and a change that weakens a limit or ends sessions needs confirm.
func (rt *Router) handlePutInstanceSessionPolicy(w http.ResponseWriter, r *http.Request) {
	if !rt.runtimeSettingsOr501(w) || !rt.accessPolicyReady(w) {
		return
	}
	req, ok := decodeJSON[instanceSessionPolicyRequest](w, r, 16<<10)
	if !ok {
		return
	}
	ctx := r.Context()
	settingWriteMu.Lock()
	defer settingWriteMu.Unlock()
	cur, err := rt.sessionLimits(ctx)
	if err != nil {
		rt.internalError(w, "api: read session limits failed", err)
		return
	}
	writes := req.writes()
	weakens := false
	for _, c := range writes {
		if _, err := rt.runtimeSettings.ValidateForWrite(ctx, c.key, c.raw, runtimesettings.WriteOptions{ConfirmWeakening: true}); err != nil {
			rt.writeSettingError(w, "api: set session limit", err)
			return
		}
		weakens = weakens || rt.runtimeSettings.WeakensTo(ctx, c.key, c.raw)
	}
	next := req.apply(cur)
	chosen := req.RememberDays != nil || !rt.rememberDaysUnchosen(ctx)
	// Saving a lifetime or idle limit turns an unchosen remember_days off.
	if !chosen && (req.MaxLifetime != nil || req.IdleTimeout != nil) {
		next.RememberDays = 0
	}
	if chosen && next.RememberDays > 0 && !next.remembers() {
		writeError(w, http.StatusBadRequest, "remember_days must be longer than max_lifetime, or 0 to turn it off")
		return
	}
	if !req.Confirm {
		conflict, err := rt.sessionLimitConflict(r, cur, next, weakens)
		if err != nil {
			rt.internalError(w, "api: check session limit change failed", err)
			return
		}
		if len(conflict.Reasons) > 0 {
			writeJSON(w, http.StatusConflict, conflict)
			return
		}
	}
	for _, c := range writes {
		before, err := rt.runtimeSettings.Get(ctx, c.key)
		if err != nil {
			rt.writeSettingError(w, "api: set session limit", err)
			return
		}
		after, err := rt.runtimeSettings.Set(ctx, c.key, c.raw, rt.eventActor(r))
		if err != nil {
			rt.writeSettingError(w, "api: set session limit", err)
			return
		}
		if string(before.Value) != string(after.Value) {
			rt.recordSettingChange(r, before, after)
		}
	}
	rt.handleGetInstanceSessionPolicy(w, r)
}

func (rt *Router) sessionLimitConflict(r *http.Request, cur, next instanceSessionLimits, weakens bool) (instanceSessionPolicyConflict, error) {
	out := instanceSessionPolicyConflict{Code: errCodeConfirmRequired, Reasons: []string{},
		Error: "this change allows longer sessions or ends sessions that are live now; send confirm: true to proceed"}
	if weakens {
		out.Reasons = append(out.Reasons, limitReasonWeakens)
	}
	normal, kept := next.policy(false), next.policy(true)
	if normal.MaxLifetime >= cur.lifetime(false) && kept.MaxLifetime >= cur.lifetime(true) &&
		!tighterIdle(cur.policy(false).IdleTimeout, normal.IdleTimeout) && !tighterIdle(cur.policy(true).IdleTimeout, kept.IdleTimeout) {
		return out, nil
	}
	ctx, now := r.Context(), time.Now()
	n, err := rt.accessPolicy.CountSessionsPastLimits(ctx, now,
		store.SessionCutoffs{Lifetime: normal.MaxLifetime, Idle: normal.IdleTimeout},
		store.SessionCutoffs{Lifetime: kept.MaxLifetime, Idle: kept.IdleTimeout})
	if err != nil {
		return out, err
	}
	if out.EndsSessions = n; n > 0 {
		out.Reasons = append(out.Reasons, limitReasonEndsLive)
	}
	sub, err := rt.subjectOf(r)
	if err != nil {
		return out, err
	}
	if sub.sessionID != "" {
		act, err := rt.accessPolicy.GetSessionActivity(ctx, sub.sessionID)
		if err != nil {
			return out, err
		}
		own := next.policy(act.Remembered)
		rules := accesspolicy.Rules{MaxLifetime: own.MaxLifetime, IdleTimeout: own.IdleTimeout}
		if rules.SessionAge(now, act.CreatedAt, act.LastSeenAt, act.Seen) != accesspolicy.Allowed {
			out.Reasons = append(out.Reasons, limitReasonEndsOwn)
		}
	}
	return out, nil
}

type revokeAllSessionsRequest struct {
	Confirm        bool `json:"confirm"`
	IncludeCurrent bool `json:"include_current"`
}

type revokeAllSessionsResponse struct {
	Revoked  int  `json:"revoked"`
	Failed   int  `json:"failed"`
	KeptYour bool `json:"kept_your_session"`
}

// handleRevokeAllSessions signs everyone out.
// API tokens and trusted browsers stay, so CI keeps running and nobody needs an approval to come back.
func (rt *Router) handleRevokeAllSessions(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[revokeAllSessionsRequest](w, r, 4<<10)
	if !ok {
		return
	}
	if !req.Confirm {
		writeCodedError(w, http.StatusBadRequest, errCodeConfirmRequired, "this signs everyone out; send confirm: true to proceed")
		return
	}
	// A dropped connection must not leave half of the sessions alive.
	r = r.WithContext(context.WithoutCancel(r.Context()))
	ctx := r.Context()
	actorType, actorID, _, _ := rt.currentActor(r)
	kind, keepFor := "token", ""
	if actorType == store.PrincipalTypeUser {
		kind = auditActorSession
		if !req.IncludeCurrent {
			keepFor = actorID
		}
	}
	out := revokeAllSessionsResponse{KeptYour: keepFor != ""}
	out.Revoked, out.Failed = rt.revokeAllSessionsExceptCaller(ctx, r, keepFor)
	if ps, ok := rt.sessions.db.(interface {
		DeleteAllPinnedSessions(ctx context.Context) (int64, error)
	}); ok {
		n, err := ps.DeleteAllPinnedSessions(ctx)
		if err != nil {
			out.Failed++
		}
		out.Revoked += int(n)
	}
	status := http.StatusOK
	if out.Failed > 0 {
		status = http.StatusMultiStatus
	}
	rt.saveActionAudit(ctx, r, store.AuditActionSessionRevokeAll, kind, actorID, status, map[string]any{
		"revoked": out.Revoked, "failed": out.Failed, "kept_own_session": out.KeptYour,
	})
	rt.sec.posture.invalidate()
	if req.IncludeCurrent && currentSessionToken(r) != "" {
		setSessionCookie(w, r, "", time.Time{})
	}
	writeJSON(w, status, out)
}

type sessionPolicyImpactResource struct {
	Members             int  `json:"members"`
	WithoutSecondFactor int  `json:"without_second_factor"`
	Known               bool `json:"known"`
}

// handleSessionPolicyImpact reports how many team members would be asked to
// enroll a second factor.
func (rt *Router) handleSessionPolicyImpact(w http.ResponseWriter, r *http.Request) {
	ctx, teamID := r.Context(), r.PathValue("team_id")
	if _, err := rt.organizations.GetOrganization(ctx, teamID); err != nil {
		writeError(w, http.StatusNotFound, "team not found")
		return
	}
	members, err := rt.teamAdmin().ListTeamMembers(ctx, teamID)
	if err != nil {
		rt.internalError(w, "api: session policy impact: list members failed", err)
		return
	}
	out := sessionPolicyImpactResource{Members: len(members), Known: len(members) <= membersImpactMax}
	if out.Known {
		for _, m := range members {
			has, err := rt.hasSecondFactor(ctx, m.UserID)
			if err != nil {
				rt.internalError(w, "api: session policy impact: second factor lookup failed", err)
				return
			}
			if !has {
				out.WithoutSecondFactor++
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}
