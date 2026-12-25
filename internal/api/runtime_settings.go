package api

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/glincker/levelrail/internal/netclient"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/abuse"
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// AuditActionSettingsChange is the audit action written for every runtime setting change.
	AuditActionSettingsChange = "settings_change"

	runtimeSettingsPathPrefix = "/api/v1/settings/runtime/"
	errCodeInvalidValue       = "invalid_value"
	errCodeConfirmRequired    = "confirmation_required"
)

// loopbackDistrusted is read on every request, so it is an atomic set once at boot.
var loopbackDistrusted atomic.Bool

func loopbackTrusted() bool { return !loopbackDistrusted.Load() }

func (rt *Router) attachRuntimeSettings(s Store) {
	rs, ok := any(s).(runtimesettings.Store)
	if !ok {
		return
	}
	svc := runtimesettings.New(rs, nil)
	if err := svc.CaptureBoot(context.Background()); err != nil {
		rt.logger.Warn("api: capture runtime settings at boot failed", slog.String("error", err.Error()))
	}
	rt.runtimeSettings = svc
	svc.SetWriteGuard(rt.settingWriteGuard)
	runtimesettings.BindRuntimeLimits(svc)
	runtimesettings.BindRolloutDefaults(svc)
	build.SetNetworkResolver(func(ctx context.Context) (string, error) { return svc.StringChecked(ctx, build.KeyBuildNetwork) })
	wireBuildCacheSettings(svc)
	wireBuildRunnerSettings(svc)
	wireJobHTTPSettings(svc)
	wireJobGuardSettings(svc)
	netclient.SetTimeoutSource(func() time.Duration { return svc.Duration(context.Background(), runtimesettings.KeyNetOutboundTimeout) })
	wireNextSkewSettings(svc)
	wireDiagnosticSettings(svc)
	abuse.SetLiveLimits(svc.AbuseLimits)
	wireRequestInspectorSettings(svc)
	ingress.SetLiveAuthGateTimeout(svc.AuthGateTimeout)
	ingress.SetLiveProxyLimits(func() (int64, time.Duration) { return svc.PagesProxyLimits(context.Background()) })
	ingress.SetLiveImageResize(func() ingress.ImageResizeConfig {
		on, w, b, px, c := svc.PagesImageResize(context.Background())
		return ingress.ImageResizeConfig{On: on, MaxWidth: w, MaxSourceBytes: b, MaxPixels: px, CacheBytes: c}
	})
	rt.publishSavedTrustedProxies(context.Background())
	rt.attachBotListFallback()
	loopbackDistrusted.Store(!svc.Bool(context.Background(), runtimesettings.KeyTrustLoopbackForwarded))
}

// RuntimeSettings exposes the resolver so boot code can inject it into packages the API does not own.
func (rt *Router) RuntimeSettings() *runtimesettings.Service { return rt.runtimeSettings }

func (rt *Router) webhookReplayEnabled(ctx context.Context) bool {
	return rt.runtimeSettings.Bool(ctx, runtimesettings.KeyWebhookReplayProtection)
}

func (rt *Router) webhookReplayWindow(ctx context.Context) time.Duration {
	return rt.runtimeSettings.Duration(ctx, runtimesettings.KeyWebhookReplayWindow)
}

// sensitiveReadAudited reports whether r is a sensitive read the operator wants audited.
func (rt *Router) sensitiveReadAudited(r *http.Request) bool {
	return sensitiveReadRoute(r) && rt.runtimeSettings.Bool(r.Context(), runtimesettings.KeyAuditSensitiveReads)
}

type runtimeSettingsRestart struct {
	Supported      bool `json:"supported"`
	PendingRestart bool `json:"pending_restart"`
}

type runtimeSettingsList struct {
	Settings []runtimesettings.Setting `json:"settings"`
	Restart  runtimeSettingsRestart    `json:"restart"`
}

type runtimeOnboarding struct {
	Items    []runtimesettings.Setting `json:"items"`
	Reviewed bool                      `json:"reviewed"`
}

type runtimeSettingRequest struct {
	Value            json.RawMessage `json:"value"`
	ConfirmWeakening bool            `json:"confirm_weakening"`
	// ExpectUpdatedAt and ExpectValue are optional compare-and-set guards; a mismatch answers 409.
	ExpectUpdatedAt string          `json:"expect_updated_at,omitempty"`
	ExpectValue     json.RawMessage `json:"expect_value,omitempty"`
	// StepUp proves the owner for a change that also needs a fresh confirmation of who is asking.
	StepUp *stepUpProof `json:"step_up,omitempty"`
}

// runtimeSettingConflict is the 409 body of a failed compare-and-set, carrying the current setting.
type runtimeSettingConflict struct {
	Error   string                  `json:"error"`
	Code    string                  `json:"code"`
	Current runtimesettings.Setting `json:"current"`
}

// settingWriteMu makes the compare and the write one step.
var settingWriteMu sync.Mutex

// settingExpectationMet reports whether the optional guards match the current setting.
func settingExpectationMet(cur runtimesettings.Setting, expectAt string, expectValue json.RawMessage) bool {
	if expectAt != "" {
		t, err := time.Parse(time.RFC3339Nano, expectAt)
		if err != nil || cur.UpdatedAt == nil || !cur.UpdatedAt.Equal(t) {
			return false
		}
	}
	if len(expectValue) > 0 {
		var a, b any
		if json.Unmarshal(expectValue, &a) != nil || json.Unmarshal(cur.Value, &b) != nil || !reflect.DeepEqual(a, b) {
			return false
		}
	}
	return true
}

type runtimeSettingError struct {
	Error string `json:"error"`
	Code  string `json:"code"`
	Field string `json:"field"`
	// RequestID is filled by writeJSON so these bodies match every other API error.
	RequestID string `json:"request_id,omitempty"`
}

type runtimeSettingChange struct {
	Key string          `json:"key"`
	Old json.RawMessage `json:"old"`
	New json.RawMessage `json:"new"`
	// Stack fields are set only when the change came from a stack apply.
	Stack    string `json:"stack,omitempty"`
	Revision int    `json:"revision,omitempty"`
	TokenID  string `json:"token_id,omitempty"`
}

func (rt *Router) runtimeSettingsOr501(w http.ResponseWriter) bool {
	if rt.runtimeSettings == nil {
		writeError(w, http.StatusNotImplemented, "runtime settings are not available on this control plane")
		return false
	}
	return true
}

func (rt *Router) writeSettingError(w http.ResponseWriter, what string, err error) {
	var verr *runtimesettings.ValidationError
	switch {
	case errors.Is(err, runtimesettings.ErrUnknownKey):
		writeError(w, http.StatusNotFound, "unknown setting")
	case errors.Is(err, runtimesettings.ErrSensitiveKey):
		writeError(w, http.StatusForbidden, "this caller cannot write a sensitive setting")
	case errors.As(err, &verr):
		writeJSON(w, http.StatusBadRequest, runtimeSettingError{Error: verr.Message, Code: errCodeInvalidValue, Field: "value"})
	default:
		rt.internalError(w, what, err)
	}
}

func (rt *Router) handleListRuntimeSettings(w http.ResponseWriter, r *http.Request) {
	if !rt.runtimeSettingsOr501(w) {
		return
	}
	all, err := rt.runtimeSettings.All(r.Context())
	if err != nil {
		rt.internalError(w, "api: list runtime settings", err)
		return
	}
	// pending_restart stays instance wide even when keys narrows the list.
	pending := slices.ContainsFunc(all, func(s runtimesettings.Setting) bool { return s.PendingRestart })
	if q := r.URL.Query(); q.Has("keys") {
		all = settingsNamed(all, q.Get("keys"))
	}
	writeJSON(w, http.StatusOK, runtimeSettingsList{
		Settings: all,
		Restart:  runtimeSettingsRestart{Supported: rt.restartResource().Supported, PendingRestart: pending},
	})
}

// settingsNamed keeps the settings listed in the comma separated keys; unknown keys are ignored.
func settingsNamed(all []runtimesettings.Setting, keys string) []runtimesettings.Setting {
	wanted := map[string]bool{}
	for _, k := range strings.Split(keys, ",") {
		wanted[strings.TrimSpace(k)] = true
	}
	out := []runtimesettings.Setting{}
	for _, s := range all {
		if wanted[s.Key] {
			out = append(out, s)
		}
	}
	return out
}

func (rt *Router) handleGetRuntimeSetting(w http.ResponseWriter, r *http.Request) {
	if !rt.runtimeSettingsOr501(w) {
		return
	}
	s, err := rt.runtimeSettings.Get(r.Context(), r.PathValue("key"))
	if err != nil {
		rt.writeSettingError(w, "api: get runtime setting", err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

func (rt *Router) handleSetRuntimeSetting(w http.ResponseWriter, r *http.Request) {
	if !rt.runtimeSettingsOr501(w) {
		return
	}
	key := r.PathValue("key")
	if isSSHGuardListKey(key) {
		writeJSON(w, http.StatusBadRequest, runtimeSettingError{Error: errSSHGuardManaged.Error(), Code: errCodeInvalidValue, Field: "value"})
		return
	}
	var req runtimeSettingRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if key == runtimesettings.KeyPolicyImageSigners {
		rt.signerMu.Lock()
		defer rt.signerMu.Unlock()
		if rt.refuseLastSignerWrite(w, r, req.Value) {
			return
		}
	}
	if key == runtimesettings.KeyCPStandbyTarget && rt.refuseStandbyTargetValue(w, r, req.Value) {
		return
	}
	expectAt := req.ExpectUpdatedAt
	if expectAt == "" {
		expectAt = strings.Trim(r.Header.Get("If-Match"), `"`)
	}
	guarded := expectAt != "" || len(req.ExpectValue) > 0
	if guarded || key == runtimesettings.KeySecretReveal {
		settingWriteMu.Lock()
		defer settingWriteMu.Unlock()
	}
	before, err := rt.runtimeSettings.Get(r.Context(), key)
	if err != nil {
		rt.writeSettingError(w, "api: set runtime setting", err)
		return
	}
	if guarded && !settingExpectationMet(before, expectAt, req.ExpectValue) {
		writeJSON(w, http.StatusConflict, runtimeSettingConflict{Error: "the setting changed since it was read", Code: "setting_conflict", Current: before})
		return
	}
	if rt.refuseRootPasskeyEnable(w, r, key, req.Value) {
		return
	}
	// Operators may write sensitive settings here; stack-driven writers set RefuseSensitive.
	opts := runtimesettings.WriteOptions{ConfirmWeakening: req.ConfirmWeakening}
	if _, err := rt.runtimeSettings.ValidateForWrite(r.Context(), key, req.Value, opts); err != nil {
		if errors.Is(err, runtimesettings.ErrWeakeningNotConfirmed) {
			writeJSON(w, http.StatusBadRequest, runtimeSettingError{
				Error: "this change weakens a security protection (a protection turned off or shortened, or a limit raised); send confirm_weakening: true to proceed",
				Code:  errCodeConfirmRequired, Field: "confirm_weakening",
			})
			return
		}
		rt.writeSettingError(w, "api: set runtime setting", err)
		return
	}
	if key == runtimesettings.KeySecretReveal && rt.runtimeSettings.WeakensTo(r.Context(), key, req.Value) && !rt.secretRevealWeakeningProven(w, r, req.StepUp) {
		return
	}
	after, err := rt.runtimeSettings.Set(r.Context(), key, req.Value, rt.eventActor(r))
	if err != nil {
		rt.writeSettingError(w, "api: set runtime setting", err)
		return
	}
	rt.recordSettingChange(r, before, after)
	rt.nudgeIfRenderedSetting(key)
	writeJSON(w, http.StatusOK, after)
}

func (rt *Router) handleResetRuntimeSetting(w http.ResponseWriter, r *http.Request) {
	if !rt.runtimeSettingsOr501(w) {
		return
	}
	key := r.PathValue("key")
	if isSSHGuardListKey(key) {
		writeJSON(w, http.StatusBadRequest, runtimeSettingError{Error: errSSHGuardManaged.Error(), Code: errCodeInvalidValue, Field: "value"})
		return
	}
	if key == runtimesettings.KeyPolicyImageSigners {
		rt.signerMu.Lock()
		defer rt.signerMu.Unlock()
		if rt.refuseLastSignerWrite(w, r, nil) {
			return
		}
	}
	// A reset skips the write guard, and would leave the wildcard record behind.
	if key == runtimesettings.KeyIngressLANDomain {
		writeJSON(w, http.StatusBadRequest, runtimeSettingError{Error: msgLANDomainManaged, Code: errCodeInvalidValue, Field: "value"})
		return
	}
	if key == runtimesettings.KeySecretReveal {
		settingWriteMu.Lock()
		defer settingWriteMu.Unlock()
	}
	before, err := rt.runtimeSettings.Get(r.Context(), key)
	if err != nil {
		rt.writeSettingError(w, "api: reset runtime setting", err)
		return
	}
	weakens := rt.runtimeSettings.WeakensOnReset(r.Context(), key)
	if weakens && r.URL.Query().Get("confirm_weakening") != "true" {
		writeJSON(w, http.StatusBadRequest, runtimeSettingError{
			Error: "resetting restores a weaker value, or one that cannot be judged, from the environment or the default; pass --confirm-weakening on the CLI or confirm_weakening=true on the API to proceed",
			Code:  errCodeConfirmRequired, Field: "confirm_weakening",
		})
		return
	}
	if weakens && key == runtimesettings.KeySecretReveal && !rt.secretRevealWeakeningProven(w, r, nil) {
		return
	}
	after, err := rt.runtimeSettings.Reset(r.Context(), key)
	if err != nil {
		rt.writeSettingError(w, "api: reset runtime setting", err)
		return
	}
	rt.recordSettingChange(r, before, after)
	rt.nudgeIfRenderedSetting(key)
	writeJSON(w, http.StatusOK, after)
}

func (rt *Router) handleApplyRuntimeSettings(w http.ResponseWriter, r *http.Request) {
	if !rt.runtimeSettingsOr501(w) {
		return
	}
	pending, err := rt.runtimeSettings.AnyPendingRestart(r.Context())
	if err != nil {
		rt.internalError(w, "api: runtime settings pending restart", err)
		return
	}
	if !pending {
		writeJSON(w, http.StatusOK, rt.restartResource())
		return
	}
	rt.handleSystemRestart(w, r)
}

func (rt *Router) handleGetRuntimeOnboarding(w http.ResponseWriter, r *http.Request) {
	if !rt.runtimeSettingsOr501(w) {
		return
	}
	rt.writeRuntimeOnboarding(w, r)
}

func (rt *Router) writeRuntimeOnboarding(w http.ResponseWriter, r *http.Request) {
	items, err := rt.runtimeSettings.Onboarding(r.Context())
	if err != nil {
		rt.internalError(w, "api: runtime settings onboarding", err)
		return
	}
	reviewed, err := rt.runtimeSettings.Reviewed(r.Context())
	if err != nil {
		rt.internalError(w, "api: runtime settings onboarding", err)
		return
	}
	if item, ok := rt.cleanupPreviewReviewItem(r.Context()); ok {
		items = append(items, item)
	}
	writeJSON(w, http.StatusOK, runtimeOnboarding{Items: items, Reviewed: reviewed})
}

func (rt *Router) handleAckRuntimeOnboarding(w http.ResponseWriter, r *http.Request) {
	if !rt.runtimeSettingsOr501(w) {
		return
	}
	if err := rt.runtimeSettings.AckReviewed(r.Context(), rt.eventActor(r)); err != nil {
		rt.internalError(w, "api: ack runtime settings review", err)
		return
	}
	rt.writeRuntimeOnboarding(w, r)
}

// maskAuditValue keeps a sensitive value out of the audit log even if the caller passed it raw.
func maskAuditValue() json.RawMessage { return json.RawMessage(`"***"`) }

// recordSettingChange writes the settings_change audit row; best effort like recordAudit.
func (rt *Router) recordSettingChange(r *http.Request, before, after runtimesettings.Setting) {
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: settings change audit id failed", slog.String("key", after.Key))
		return
	}
	change := runtimeSettingChange{Key: after.Key, Old: before.Value, New: after.Value}
	if after.AuditValue != nil && before.AuditValue != nil {
		change.Old, change.New = before.AuditValue, after.AuditValue
	} else if after.Sensitive {
		change.Old, change.New = maskAuditValue(), maskAuditValue()
	}
	actorType, actorID, actorName, _ := rt.currentActor(r)
	if sc, ok := iac.StackScopeFrom(r.Context()); ok {
		change.Stack, change.Revision = sc.StackName, sc.Revision
		if actorType == store.PrincipalTypeToken {
			change.TokenID = actorID
		}
	}
	detail, _ := json.Marshal(change)
	kind := "session"
	if actorType == store.PrincipalTypeToken {
		kind = "token"
	}
	entry := store.AuditEntry{
		ID: id, ActorType: kind, ActorID: actorID, ActorName: actorName, Ability: AbilityRoot,
		Method: r.Method, Path: r.URL.Path, StatusCode: http.StatusOK, RemoteAddr: clientIP(r),
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action: AuditActionSettingsChange, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(r.Context(), entry); err != nil {
		rt.logger.Warn("api: save settings change audit failed", slog.String("key", after.Key), slog.String("error", err.Error()))
		return
	}
	rt.emitAuditEvent(entry)
}
