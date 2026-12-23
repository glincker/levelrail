package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/authrecovery"
	"github.com/glincker/levelrail/internal/email"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	recoveryTestKind        = "recovery_test"
	recoveryStepUpApp       = "auth-recovery"
	recoveryNudgeRuleID     = "account_recovery"
	recoveryNudgeRuleName   = "Account recovery"
	recoveryNudgeScan       = 500
	recoveryTestBodyLimit   = 1 << 12
	errCodeRecoveryNoEmail  = "no_account_email"
	errCodeRecoveryNoSender = "not_configured"
)

type accountRecoveryResponse struct {
	Level authrecovery.Level  `json:"level"`
	Paths []authrecovery.Path `json:"paths"`
	// Email is the caller's address, masked.
	Email string `json:"email,omitempty"`
	// DeliveryVerifiedAt is the last good recovery test send, root only.
	DeliveryVerifiedAt *time.Time `json:"delivery_verified_at,omitempty"`
	// HostCommands is root only.
	HostCommands []authrecovery.HostCommand `json:"host_commands,omitempty"`
	// Nudge tells the dashboard to show the at risk banner.
	Nudge bool `json:"nudge"`
}

type accountRecoveryTestRequest struct {
	StepUp *stepUpProof `json:"step_up,omitempty"`
}

type accountRecoveryTestResponse struct {
	To         string    `json:"to"`
	Provider   string    `json:"provider,omitempty"`
	VerifiedAt time.Time `json:"verified_at"`
}

var recoveryNudgeMu sync.Mutex

// recoveryCallerID is the signed in user, or the owner of a user token.
func (rt *Router) recoveryCallerID(r *http.Request) (string, bool) {
	// ref: 0c5fdbe2727e
	if id, ok := rt.currentSessionUserID(r); ok {
		return id, true
	}
	raw, ok := bearerToken(r)
	if !ok {
		return "", false
	}
	rec, err := rt.lookupBearerToken(r.Context(), raw)
	if err != nil || rec == nil || rec.OwnerUserID == "" {
		return "", false
	}
	return rec.OwnerUserID, true
}

// handleAccountRecoveryStatus handles GET /api/v1/auth/recovery-status.
func (rt *Router) handleAccountRecoveryStatus(w http.ResponseWriter, r *http.Request) {
	uid, ok := rt.recoveryCallerID(r)
	if !ok || rt.auth == nil {
		writeError(w, http.StatusForbidden, "recovery status needs a signed in user or a token that belongs to one")
		return
	}
	user, err := rt.auth.GetUserByID(r.Context(), uid)
	if err != nil || user == nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	caller, err := rt.callerAbilities(r)
	if err != nil {
		rt.internalError(w, "api: recovery status: load caller abilities failed", err)
		return
	}
	// A narrow token must not inherit its owner's root view.
	root := hasAbility(user.Abilities, AbilityRoot) && hasAbility(caller, AbilityRoot)
	in, verifiedAt, err := rt.recoveryInputs(r.Context(), user)
	if err != nil {
		rt.internalError(w, "api: recovery status: gather facts failed", err)
		return
	}
	lvl, paths := authrecovery.Evaluate(in)
	out := accountRecoveryResponse{Level: lvl, Email: authrecovery.MaskEmail(user.Email), Paths: []authrecovery.Path{}}
	for _, p := range paths {
		if root || p.Scope == authrecovery.ScopeAccount {
			out.Paths = append(out.Paths, p)
		}
	}
	if root {
		out.DeliveryVerifiedAt = verifiedAt
		out.HostCommands = authrecovery.HostCommands()
		out.Nudge = lvl != authrecovery.LevelSafe && rt.runtimeSettings.Bool(r.Context(), runtimesettings.KeyAuthRecoveryNudge)
		if out.Nudge {
			rt.recoveryNudge(r.Context(), user.ID, lvl)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) recoveryInputs(ctx context.Context, user *store.User) (authrecovery.Inputs, *time.Time, error) {
	in := authrecovery.Inputs{
		AccountEmailSet: email.ValidateAddress(user.Email) == nil,
		CodesWarnBelow:  rt.runtimeSettings.Limit(ctx, runtimesettings.KeyAuthRecoveryCodesWarnBelow),
	}
	if c, ok := rt.emailSender.(interface{ Configured(context.Context) bool }); ok {
		in.DeliveryConfigured = c.Configured(ctx)
	}
	since := time.Now().Add(-time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyAuthRecoveryEmailVerifiedDays)) * 24 * time.Hour)
	var verifiedAt *time.Time
	ownTest := false
	// Fail closed: without a usable address no test send, not even another admin's, counts.
	if rt.emailDeliveries != nil && in.DeliveryConfigured && in.AccountEmailSet {
		rows, err := rt.emailDeliveries.ListEmailDeliveries(ctx, store.EmailDeliveryFilter{Kind: recoveryTestKind, Status: store.EmailDeliverySent, Since: since, Limit: 50})
		if err != nil {
			return in, nil, fmt.Errorf("list recovery test sends: %w", err)
		}
		own := store.EmailRecipientHash(user.Email)
		for i := range rows {
			if verifiedAt == nil {
				verifiedAt = &rows[i].CreatedAt
			}
			ownTest = ownTest || rows[i].ToHash == own
		}
		in.DeliveryVerified = verifiedAt != nil
	}
	in.AccountEmailProven = in.AccountEmailSet && (user.LastLoginAt != nil || ownTest)
	if rt.loginCodes != nil {
		allowed, err := rt.codeLoginAllowed(ctx, user)
		if err != nil {
			return in, nil, err
		}
		in.CodeLogin = allowed
	}
	if rt.mfaLib != nil && rt.mfaLib.mfa.TOTPAvailable() {
		st, err := rt.mfaLib.mfa.TOTPStatus(ctx, user.ID)
		if err != nil && !errors.Is(err, authengine.ErrNotMapped) {
			return in, nil, fmt.Errorf("two-factor status: %w", err)
		}
		in.TwoFactor, in.CodesRemaining = st.Enabled, st.RecoveryCodesRemaining
	}
	users, err := rt.auth.ListUsers(ctx)
	if err != nil {
		return in, nil, fmt.Errorf("list users: %w", err)
	}
	for i := range users {
		if users[i].ID != user.ID && hasAbility(users[i].Abilities, AbilityRoot) {
			in.OtherAdmin = true
			break
		}
	}
	return in, verifiedAt, nil
}

// recoveryNudge posts one inbox entry per admin, spaced by auth.recovery_nudge_days, never an email.
func (rt *Router) recoveryNudge(ctx context.Context, userID string, lvl authrecovery.Level) {
	h, ok := rt.inbox.(dnsWatchHistory)
	rd, rok := rt.inbox.(ctHistoryReader)
	if !ok || !rok {
		return
	}
	ctx = context.WithoutCancel(ctx)
	recoveryNudgeMu.Lock()
	defer recoveryNudgeMu.Unlock()
	spacing := time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyAuthRecoveryNudgeDays)) * 24 * time.Hour
	rows, err := rd.ListHistory(ctx, alerting.HistoryFilter{RuleID: recoveryNudgeRuleID, Since: time.Now().Add(-spacing), Limit: recoveryNudgeScan})
	if err != nil {
		return
	}
	for _, e := range rows {
		if strings.HasPrefix(e.ResourceID, "recovery:"+userID+"@") {
			return
		}
	}
	sev := alerting.SeverityWarning
	if lvl == authrecovery.LevelExposed {
		sev = alerting.SeverityCritical
	}
	err = h.RecordHistory(ctx, alerting.HistoryEntry{
		RuleID: recoveryNudgeRuleID, RuleName: recoveryNudgeRuleName, RuleKind: recoveryNudgeRuleID,
		ResourceID: "recovery:" + userID + "@" + strconv.FormatInt(time.Now().UnixNano(), 10),
		Severity:   sev, Event: alerting.EventFired, Outcome: alerting.OutcomeSent,
		Detail: "Your account recovery is " + strings.ReplaceAll(string(lvl), "_", " ") + ". Open Settings, Security, Account recovery (/settings/security) to set up email so you can always get back in.",
	})
	if err != nil {
		rt.logger.Warn("api: recovery nudge failed", slog.String("user_id", userID), slog.String("error", err.Error()))
	}
}

// recoveryFailureText is fixed text per failure kind, so a provider error never reaches the caller.
func recoveryFailureText(k email.FailureKind) string {
	switch k {
	case email.FailAuth:
		return "the email provider rejected the saved credentials"
	case email.FailPortBlocked:
		return "the mail server could not be reached"
	case email.FailTLS:
		return "the secure connection to the mail server failed"
	case email.FailSenderNotVerified:
		return "the sender address is not verified with the provider"
	case email.FailRateLimited:
		return "the email provider is limiting sends, try again later"
	case email.FailNotConfigured:
		return "no email sender is configured"
	default:
		return "the test email could not be sent"
	}
}

// handleAccountRecoveryTestEmail handles POST /api/v1/auth/recovery-status/test-email: sends a test to the caller's own address only and refuses any other body field.
func (rt *Router) handleAccountRecoveryTestEmail(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[accountRecoveryTestRequest](w, r, recoveryTestBodyLimit, decodeStrict(), decodeAllowEmpty(),
		decodeMessage("invalid request body: only step_up is accepted, the test goes to your own address"))
	if !ok {
		return
	}
	if rt.emailSender == nil {
		writeCodedError(w, http.StatusConflict, errCodeRecoveryNoSender, recoveryFailureText(email.FailNotConfigured))
		return
	}
	_, pID, _, _ := rt.callerPrincipal(r)
	if ok, retry := rt.mail.sysEmail.limiter().allow("recoverytest:" + pID); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		writeError(w, http.StatusTooManyRequests, "too many recovery test emails; try again later")
		return
	}
	uid, ok := rt.stepUpOwner(w, r, req.StepUp, recoveryStepUpApp, "send a recovery test email", "the recovery test email")
	if !ok {
		return
	}
	user, err := rt.auth.GetUserByID(r.Context(), uid)
	if err != nil || user == nil || strings.TrimSpace(user.Email) == "" || email.ValidateAddress(user.Email) != nil {
		writeCodedError(w, http.StatusBadRequest, errCodeRecoveryNoEmail, "this account has no email address on file")
		return
	}
	ctx, cancel := context.WithTimeout(email.WithoutRetry(email.WithKind(r.Context(), recoveryTestKind)), emailTestTimeout)
	defer cancel()
	subject := "Recovery email check from " + rt.brand.Name
	body := "This message confirms that " + rt.brand.Name + " can email you. If you are ever locked out, sign-in codes and password resets will reach this address."
	var res email.Result
	if ds, ok := rt.emailSender.(detailedSender); ok {
		res, err = ds.SendDetailed(ctx, user.Email, subject, body)
	} else {
		err = rt.emailSender.Send(ctx, user.Email, subject, body)
	}
	if err != nil {
		kind := email.Classify(err)
		rt.logger.Warn("api: recovery test email failed", slog.String("kind", string(kind)))
		writeCodedError(w, http.StatusBadGateway, string(kind), recoveryFailureText(kind))
		return
	}
	writeJSON(w, http.StatusOK, accountRecoveryTestResponse{To: authrecovery.MaskEmail(user.Email), Provider: res.Provider, VerifiedAt: time.Now().UTC()})
}
