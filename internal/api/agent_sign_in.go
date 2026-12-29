package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// AgentSignInStore is the store surface for AI agent sign-in requests.
type AgentSignInStore interface {
	CreateAgentSignInRequest(ctx context.Context, req store.AgentSignInRequest, lim store.AgentSignInLimits) error
	AgentSignInByDeviceHash(ctx context.Context, hash string) (*store.AgentSignInRequest, error)
	PaceAgentSignInPoll(ctx context.Context, id string, now time.Time, maxInterval time.Duration) (bool, time.Duration, error)
	RedeemAgentSignIn(ctx context.Context, id, agentID string, now time.Time) error
	AgentSignInByUserCodeHash(ctx context.Context, hash string) (*store.AgentSignInRequest, error)
	ListPendingAgentSignIns(ctx context.Context, now time.Time) ([]store.AgentSignInRequest, error)
	DecideAgentSignIn(ctx context.Context, id string, d store.AgentSignInDecision, now time.Time) error
}

const (
	auditAgentSignInRequested = "agent.sign_in.requested"
	auditAgentSignInRedeemed  = "agent.sign_in.redeemed"

	agentSignInChannelCLI = "cli"
	agentSignInPath       = "/agent-sign-in"
	agentSignInIPSpan     = time.Hour
	agentSignInBodyLimit  = 8 << 10
	// Same alphabet as device login: no vowels or look-alikes.
	agentUserCodeAlphabet = "BCDFGHJKMNPQRTVWXY346789"
	agentUserCodeLength   = 8

	agentUserCodeKeyPurpose = "agent-sign-in-user-code"
	// A fixed actor name: an anonymous caller must not pick who the audit log blames.
	auditAgentSignInAnonymous = "anonymous agent sign-in"

	msgAgentSignInOff     = "agent sign-in is disabled on this instance"
	msgAgentSignInPending = "authorization_pending"
	msgAgentSignInSlow    = "slow_down"
	msgAgentSignInDenied  = "access_denied"
	msgAgentSignInExpired = "expired_token"
)

type agentSignInStartRequest struct {
	Name        string `json:"name"`
	ClientKind  string `json:"client_kind"`
	Description string `json:"description,omitempty"`
	// Abilities is only a hint for the approver, who chooses the grant.
	Abilities []string `json:"abilities,omitempty"`
	Channel   string   `json:"channel,omitempty"`
}

type agentSignInTokenRequest struct {
	DeviceCode string `json:"device_code"`
}

type agentSignInSettings struct {
	ttl, interval                    time.Duration
	perIPMax, perIPPending, pendingN int
}

// agentSignInEnabled fails closed when the saved switch cannot be read.
func (rt *Router) agentSignInEnabled(ctx context.Context) bool {
	// ref: db75f388caa7
	v, err := rt.runtimeSettings.StringChecked(ctx, runtimesettings.KeyAgentSignInEnabled)
	if err != nil {
		rt.logger.Warn("api: agent sign-in setting unreadable, refusing", slog.String("error", err.Error()))
		return false
	}
	return v == "true"
}

func (rt *Router) agentSignInSettings(ctx context.Context) agentSignInSettings {
	limit := func(key string) int { return rt.runtimeSettings.Limit(ctx, key) }
	return agentSignInSettings{
		ttl:          time.Duration(limit(runtimesettings.KeyAgentSignInCodeTTLSeconds)) * time.Second,
		interval:     time.Duration(limit(runtimesettings.KeyAgentSignInPollSeconds)) * time.Second,
		perIPMax:     limit(runtimesettings.KeyAgentSignInStartPerIPHour),
		perIPPending: limit(runtimesettings.KeyAgentSignInPendingPerIP),
		pendingN:     limit(runtimesettings.KeyAgentSignInPendingMax),
	}
}

// agentSignInIPKey is what limits count: an IPv6 caller owns at least a /64.
func agentSignInIPKey(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	addr = addr.Unmap().WithZone("")
	if addr.Is4() {
		return addr.String()
	}
	return netip.PrefixFrom(addr, 64).Masked().String()
}

// agentSignInState is the router's in-process sign-in state; the zero value is ready.
type agentSignInState struct {
	// redeemMu lets the emergency lock and revoke all wait out a redeem in flight.
	redeemMu     sync.RWMutex
	fallbackOnce sync.Once
	fallbackKey  []byte
	fallbackErr  error
	missesOnce   sync.Once
	misses       *apiRateLimiter
}

// ephemeralKey keys user codes on a control plane without a master key.
func (s *agentSignInState) ephemeralKey() ([]byte, error) {
	s.fallbackOnce.Do(func() {
		s.fallbackKey = make([]byte, sha256.Size)
		_, s.fallbackErr = rand.Read(s.fallbackKey)
	})
	return s.fallbackKey, s.fallbackErr
}

// agentUserCodeHash keys the short user code so a database copy cannot be brute forced.
// Without a master key the key is per process, so pending codes lapse on restart.
func (rt *Router) agentUserCodeHash(code string) (string, error) {
	var key []byte
	if d, ok := rt.secrets.(interface{ DeriveKey(string) []byte }); ok {
		key = d.DeriveKey(agentUserCodeKeyPurpose)
	}
	if key == nil {
		eph, err := rt.agentSignIn.ephemeralKey()
		if err != nil {
			return "", fmt.Errorf("api: user code key: %w", err)
		}
		key = eph
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(code))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func newAgentUserCode() (string, error) {
	limit := 256 - 256%len(agentUserCodeAlphabet)
	out := make([]byte, 0, agentUserCodeLength)
	var b [1]byte
	for len(out) < agentUserCodeLength {
		if _, err := rand.Read(b[:]); err != nil {
			return "", fmt.Errorf("api: generate user code: %w", err)
		}
		if int(b[0]) < limit {
			out = append(out, agentUserCodeAlphabet[int(b[0])%len(agentUserCodeAlphabet)])
		}
	}
	return string(out), nil
}

// normalizeAgentUserCode folds what a human may type into the hashed form.
func normalizeAgentUserCode(in string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(in))
}

// unprintable reports control and format runes, which could disguise a name on the approval page.
func unprintable(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) })
}

func newAgentSignInRequest(req agentSignInStartRequest) (store.AgentSignInRequest, error) {
	label, err := validateAgentIdentity(&agentIdentity{Name: req.Name, Description: req.Description})
	if err != nil {
		return store.AgentSignInRequest{}, err
	}
	if unprintable(label.Name) || unprintable(label.Description) {
		return store.AgentSignInRequest{}, errors.New("name and description must not hold control characters")
	}
	if strings.EqualFold(label.Name, AIAssistantAgentName) {
		return store.AgentSignInRequest{}, errors.New("that name is reserved")
	}
	if !slices.Contains(agentClientKinds, req.ClientKind) {
		return store.AgentSignInRequest{}, errors.New("client_kind must be one of " + strings.Join(agentClientKinds, ", "))
	}
	if req.Channel != "" && req.Channel != agentSignInChannelCLI {
		return store.AgentSignInRequest{}, errors.New("channel must be " + agentSignInChannelCLI)
	}
	for _, a := range req.Abilities {
		if !slices.Contains(agentGrantableAbilities, a) {
			return store.AgentSignInRequest{}, errors.New("an agent ability must be one of " + strings.Join(agentGrantableAbilities, ", "))
		}
	}
	return store.AgentSignInRequest{
		Channel: agentSignInChannelCLI, Name: label.Name, Description: label.Description, ClientKind: req.ClientKind,
		RequestedAbilities: slices.Compact(slices.Sorted(slices.Values(req.Abilities))),
	}, nil
}

// handleAgentSignInStart handles the public POST /api/v1/agents/sign-in/start.
func (rt *Router) handleAgentSignInStart(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !rt.agentSignInEnabled(ctx) {
		writeError(w, http.StatusForbidden, msgAgentSignInOff)
		return
	}
	var req agentSignInStartRequest
	if !decodeReqLimit(w, r, &req, agentSignInBodyLimit) {
		return
	}
	rec, err := newAgentSignInRequest(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		rt.internalError(w, "api: agent sign-in: generate device code failed", err)
		return
	}
	deviceCode := base64.RawURLEncoding.EncodeToString(secret)
	userCode, err := newAgentUserCode()
	if err != nil {
		rt.internalError(w, "api: agent sign-in: generate user code failed", err)
		return
	}
	id, err := randomTokenID()
	if err != nil {
		rt.internalError(w, "api: agent sign-in: generate id failed", err)
		return
	}
	userHash, err := rt.agentUserCodeHash(userCode)
	if err != nil {
		rt.internalError(w, "api: agent sign-in: hash user code failed", err)
		return
	}
	cfg := rt.agentSignInSettings(ctx)
	now := time.Now().UTC()
	rec.ID = "asr_" + strings.TrimPrefix(id, "tok_")
	rec.DeviceCodeHash, rec.UserCodeHash = hashToken(deviceCode), userHash
	rec.IP, rec.UserAgent = clientIP(r), sanitizeAgentClient(r.UserAgent())
	rec.IPKey = agentSignInIPKey(rec.IP)
	rec.PollInterval, rec.CreatedAt, rec.ExpiresAt = cfg.interval, now, now.Add(cfg.ttl)
	err = rt.agents.CreateAgentSignInRequest(ctx, rec, store.AgentSignInLimits{PendingMax: cfg.pendingN, PerIPPendingMax: cfg.perIPPending, PerIPMax: cfg.perIPMax, PerIPSpan: agentSignInIPSpan})
	switch {
	case errors.Is(err, store.ErrAgentSignInIPLimit):
		writeRateLimited(w, agentSignInIPSpan)
		return
	case errors.Is(err, store.ErrAgentSignInPendingFull), errors.Is(err, store.ErrAgentSignInIPPendingFull):
		writeRateLimited(w, cfg.ttl)
		return
	case err != nil:
		rt.internalError(w, "api: agent sign-in: create request failed", err)
		return
	}
	// Only a saved row nudges, so an unauthenticated caller cannot drive refetches with bad requests.
	rt.NoteInboxChange()
	if err := rt.auditAgentSignIn(r, auditAgentSignInRequested, http.StatusCreated, store.AuditEntry{
		ActorType: "anonymous", ActorName: auditAgentSignInAnonymous,
	}, map[string]string{"request_id": rec.ID, "requested_name": rec.Name}); err != nil {
		rt.logger.Warn("api: save agent sign-in audit entry failed", slog.String("error", err.Error()))
	}
	shown := userCode[:agentUserCodeLength/2] + "-" + userCode[agentUserCodeLength/2:]
	base := deviceVerificationBase(r)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, deviceStartResponse{
		DeviceCode: deviceCode, UserCode: shown,
		VerificationURI: base + agentSignInPath, VerificationURIComplete: base + agentSignInPath + "?code=" + shown,
		ExpiresIn: int(cfg.ttl / time.Second), Interval: int(cfg.interval / time.Second),
	})
}

// handleAgentSignInToken handles the public POST /api/v1/agents/sign-in/token poll.
// Unknown, lapsed and used codes all answer expired_token.
func (rt *Router) handleAgentSignInToken(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !rt.agentSignInEnabled(ctx) {
		writeError(w, http.StatusForbidden, msgAgentSignInOff)
		return
	}
	var req agentSignInTokenRequest
	if !decodeReqLimit(w, r, &req, agentSignInBodyLimit) {
		return
	}
	if req.DeviceCode == "" {
		writeError(w, http.StatusBadRequest, "device_code is required")
		return
	}
	if allowed, retry := rt.devicePollLimit.allow("agent:" + agentSignInIPKey(clientIP(r))); !allowed {
		writeRateLimited(w, retry)
		return
	}
	rec, err := rt.agents.AgentSignInByDeviceHash(ctx, hashToken(req.DeviceCode))
	if errors.Is(err, store.ErrAgentSignInNotFound) {
		writeError(w, http.StatusBadRequest, msgAgentSignInExpired)
		return
	}
	if err != nil {
		rt.internalError(w, "api: agent sign-in: load request failed", err)
		return
	}
	now := time.Now().UTC()
	live := rec.ExpiresAt.After(now)
	switch {
	case live && rec.Status == store.AgentSignInDenied:
		writeError(w, http.StatusBadRequest, msgAgentSignInDenied)
		return
	case !live || (rec.Status != store.AgentSignInPending && rec.Status != store.AgentSignInApproved):
		writeError(w, http.StatusBadRequest, msgAgentSignInExpired)
		return
	}
	slow, interval, err := rt.agents.PaceAgentSignInPoll(ctx, rec.ID, now, runtimesettings.AgentSignInPollMaxSeconds*time.Second)
	if err != nil {
		rt.internalError(w, "api: agent sign-in: record poll failed", err)
		return
	}
	switch {
	case slow:
		w.Header().Set("Retry-After", strconv.Itoa(int(interval/time.Second)))
		writeError(w, http.StatusBadRequest, msgAgentSignInSlow)
	case rec.Status == store.AgentSignInPending:
		writeError(w, http.StatusBadRequest, msgAgentSignInPending)
	default:
		if out, ok := rt.redeemAgentSignIn(w, r, *rec); ok {
			w.Header().Set("Cache-Control", "no-store")
			writeJSON(w, http.StatusOK, out)
		}
	}
}

// redeemAgentSignIn turns an approved request into an agent, re-checking the lock and the approver at this
// moment. It writes any refusal itself and reports false.
func (rt *Router) redeemAgentSignIn(w http.ResponseWriter, r *http.Request, req store.AgentSignInRequest) (out agentTokenResponse, ok bool) {
	// Lock and revoke all wait for a redeem in flight, so its token cannot slip past them.
	rt.agentSignIn.redeemMu.RLock()
	defer rt.agentSignIn.redeemMu.RUnlock()
	if rt.refuseIfEmergencyLocked(w, r) {
		return
	}
	// A dropped connection must not leave a claimed request half redeemed.
	ctx := context.WithoutCancel(r.Context())
	approver, err := rt.auth.GetUserByID(ctx, req.DecidedBy)
	if errors.Is(err, store.ErrUserNotFound) {
		writeError(w, http.StatusBadRequest, msgAgentSignInDenied)
		return
	}
	if err != nil {
		rt.internalError(w, "api: agent sign-in: load approver failed", err)
		return
	}
	if approver.PasswordChangeDue || rt.accountDisabled(ctx, approver.ID) || !rt.agentApproverAllowed(ctx, approver) {
		writeError(w, http.StatusBadRequest, msgAgentSignInDenied)
		return
	}
	held := rt.clampToOwnerAbilities(ctx, approver.ID, approver.Abilities)
	var abilities []string
	for _, a := range req.GrantedAbilities {
		if slices.Contains(agentGrantableAbilities, a) && hasAbility(held, a) {
			abilities = append(abilities, a)
		}
	}
	if len(abilities) == 0 {
		writeError(w, http.StatusBadRequest, msgAgentSignInDenied)
		return
	}
	def, maxDays := rt.agentLifetimeDays(ctx)
	days := req.LifetimeDays
	if days < 1 {
		days = def
	}
	id, err := newAgentID()
	if err != nil {
		rt.internalError(w, "api: agent sign-in: generate agent id failed", err)
		return
	}
	a := newAgentRecord(id, approver.ID, agentIdentity{Name: req.Name, Description: req.Description}, req.ClientKind, abilities, min(days, maxDays))
	err = rt.agents.RedeemAgentSignIn(ctx, req.ID, a.ID, time.Now())
	if errors.Is(err, store.ErrAgentSignInState) {
		writeError(w, http.StatusBadRequest, msgAgentSignInExpired)
		return
	}
	if err != nil {
		rt.internalError(w, "api: agent sign-in: claim request failed", err)
		return
	}
	if err := rt.agents.SaveAgent(ctx, a); err != nil {
		rt.internalError(w, "api: agent sign-in: save agent failed", err)
		return
	}
	// Every failure from here revokes the agent, so no token works that was not delivered and audited.
	discard := func(msg string, cause error) {
		if serr := rt.agents.SetAgentStatus(ctx, a.ID, store.AgentStatusRevoked, approver.ID); serr != nil {
			rt.logger.Error("api: agent sign-in: revoke unusable agent failed", slog.String("agent_id", a.ID), slog.String("error", serr.Error()))
		}
		rt.internalError(w, msg, cause)
	}
	raw, tokenID, err := rt.mintAgentToken(ctx, a)
	if err != nil {
		discard("api: agent sign-in: mint token failed", err)
		return
	}
	res, err := rt.toAgentResource(ctx, a)
	if err != nil {
		discard("api: agent sign-in: read agent failed", err)
		return
	}
	err = rt.auditAgentSignIn(r, auditAgentSignInRedeemed, http.StatusOK, store.AuditEntry{
		ActorType: store.PrincipalTypeToken, ActorID: tokenID, ActorName: "agent: " + a.Name, AgentName: a.Name, OnBehalfOf: "user:" + approver.ID,
	}, map[string]string{"request_id": req.ID, "agent_id": a.ID})
	if err != nil {
		discard("api: agent sign-in: audit redeem failed", err)
		return
	}
	return agentTokenResponse{Agent: res, Token: raw}, true
}

// auditAgentSignIn writes the lifecycle row for a public sign-in call; who carries the actor fields.
func (rt *Router) auditAgentSignIn(r *http.Request, action string, status int, who store.AuditEntry, detail map[string]string) error {
	id, err := store.NewAuditEntryID()
	if err != nil {
		return fmt.Errorf("generate audit id: %w", err)
	}
	body, _ := json.Marshal(detail)
	who.ID, who.Action, who.Detail, who.StatusCode = id, action, string(body), status
	path, _ := redactAgentSignInCode(r.URL.Path)
	who.Ability, who.Method, who.Path, who.RemoteAddr = AbilityWrite, r.Method, path, clientIP(r)
	who.CreatedAt, who.ClientKind = store.FormatAuditTime(time.Now()), clientKindFromUserAgent(r.UserAgent())
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), who); err != nil {
		return fmt.Errorf("save audit entry: %w", err)
	}
	rt.emitAuditEvent(who)
	return nil
}
