package alerting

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
	"net/url"
	"strings"
	"sync"
	"time"
)

// Action link purposes. A link proves a chat message came from this install; it never performs the action.
const (
	ActionLinkRollback = "rollback"
	ActionLinkMute     = "mute"
)

// Bounds for the link lifetime setting, enforced again here so a bad value cannot widen the window.
const (
	ActionLinkMinTTL     = 5 * time.Minute
	ActionLinkMaxTTL     = 24 * time.Hour
	ActionLinkDefaultTTL = 30 * time.Minute
)

// Errors a caller maps to one plain message; none reveals which check failed beyond expired or used.
var (
	ErrActionLinkInvalid = errors.New("alerting: action link is not valid")
	ErrActionLinkExpired = errors.New("alerting: action link has expired")
	ErrActionLinkUsed    = errors.New("alerting: action link was already used")
	ErrActionLinkOff     = errors.New("alerting: action links are turned off")
	// ErrActionLinkUnavailable means the spent store failed, so the caller may retry.
	ErrActionLinkUnavailable = errors.New("alerting: action link store unavailable")
)

const actionLinkMACPrefix = "action-link:v1:"

// ActionLinkClaims is what a verified link carries.
type ActionLinkClaims struct {
	Action  string    `json:"a"`
	App     string    `json:"app"`
	Ref     string    `json:"ref"`
	ID      string    `json:"id"`
	Expires time.Time `json:"-"`
	Exp     int64     `json:"exp"`
}

// SpentLinkStore persists used link ids so a restart cannot reopen a spent link.
type SpentLinkStore interface {
	SpendActionLink(ctx context.Context, id string, expires, now time.Time) (bool, error)
	ActionLinkSpent(ctx context.Context, id string) (bool, error)
}

// ActionLinks signs and verifies expiring dashboard links. Used ids live in the store when one is set, with a memory set as a fast path.
type ActionLinks struct {
	spent   SpentLinkStore
	key     []byte
	baseURL string
	enabled func(context.Context) bool
	ttl     func(context.Context) time.Duration
	now     func() time.Time

	mu   sync.Mutex
	used map[string]time.Time
}

// NewActionLinks builds the signer. A nil or empty key, or an empty base URL, keeps every link off.
func NewActionLinks(key []byte, baseURL string, enabled func(context.Context) bool, ttl func(context.Context) time.Duration) *ActionLinks {
	// ref: 3005c99829f0
	return &ActionLinks{
		key: key, baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		enabled: enabled, ttl: ttl, now: time.Now, used: map[string]time.Time{},
	}
}

// WithSpentStore makes used link ids survive a restart. Without it only memory remembers them.
func (a *ActionLinks) WithSpentStore(s SpentLinkStore) *ActionLinks {
	a.spent = s
	return a
}

// Active reports whether links may be minted and redeemed right now.
func (a *ActionLinks) Active(ctx context.Context) bool {
	return a != nil && len(a.key) > 0 && a.baseURL != "" && a.enabled != nil && a.enabled(ctx)
}

// TTL is the live lifetime clamped to its bounds.
func (a *ActionLinks) TTL(ctx context.Context) time.Duration {
	d := ActionLinkDefaultTTL
	if a != nil && a.ttl != nil {
		if v := a.ttl(ctx); v > 0 {
			d = v
		}
	}
	return min(max(d, ActionLinkMinTTL), ActionLinkMaxTTL)
}

func (a *ActionLinks) mac(payload string) string {
	m := hmac.New(sha256.New, a.key)
	m.Write([]byte(actionLinkMACPrefix + payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Sign returns a token for one action on one target.
func (a *ActionLinks) Sign(ctx context.Context, action, app, ref string) (string, error) {
	if !a.Active(ctx) {
		return "", ErrActionLinkOff
	}
	id := make([]byte, 12)
	if _, err := rand.Read(id); err != nil {
		return "", err
	}
	raw, err := json.Marshal(ActionLinkClaims{
		Action: action, App: app, Ref: ref, ID: hex.EncodeToString(id),
		Exp: a.now().Add(a.TTL(ctx)).Unix(),
	})
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	return payload + "." + a.mac(payload), nil
}

// Verify checks signature, expiry and replay without spending the link.
func (a *ActionLinks) Verify(ctx context.Context, token string) (ActionLinkClaims, error) {
	return a.check(ctx, token, false)
}

// Consume verifies the token and marks it used so a second call fails.
func (a *ActionLinks) Consume(ctx context.Context, token string) (ActionLinkClaims, error) {
	return a.check(ctx, token, true)
}

func (a *ActionLinks) check(ctx context.Context, token string, spend bool) (ActionLinkClaims, error) {
	var c ActionLinkClaims
	if !a.Active(ctx) {
		return c, ErrActionLinkOff
	}
	payload, sig, ok := strings.Cut(token, ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(a.mac(payload))) {
		return c, ErrActionLinkInvalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil || json.Unmarshal(raw, &c) != nil || c.ID == "" || c.App == "" || c.Ref == "" ||
		(c.Action != ActionLinkRollback && c.Action != ActionLinkMute) {
		return ActionLinkClaims{}, ErrActionLinkInvalid
	}
	now := a.now()
	c.Expires = time.Unix(c.Exp, 0)
	if !now.Before(c.Expires) {
		return ActionLinkClaims{}, ErrActionLinkExpired
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, exp := range a.used {
		if !now.Before(exp) {
			delete(a.used, id)
		}
	}
	if _, seen := a.used[c.ID]; seen {
		return ActionLinkClaims{}, ErrActionLinkUsed
	}
	if a.spent != nil {
		// Fail closed: an unreadable store must not let a link through.
		if spend {
			fresh, err := a.spent.SpendActionLink(ctx, c.ID, c.Expires, now)
			if err != nil {
				return ActionLinkClaims{}, fmt.Errorf("%w: %w", ErrActionLinkUnavailable, err)
			}
			if !fresh {
				a.used[c.ID] = c.Expires
				return ActionLinkClaims{}, ErrActionLinkUsed
			}
		} else {
			seen, err := a.spent.ActionLinkSpent(ctx, c.ID)
			if err != nil {
				return ActionLinkClaims{}, fmt.Errorf("%w: %w", ErrActionLinkUnavailable, err)
			}
			if seen {
				a.used[c.ID] = c.Expires
				return ActionLinkClaims{}, ErrActionLinkUsed
			}
		}
	}
	if spend {
		a.used[c.ID] = c.Expires
	}
	return c, nil
}

// URL is the dashboard confirm page address for a token.
func (a *ActionLinks) URL(token string) string {
	return a.baseURL + "/action-confirm?t=" + url.QueryEscape(token)
}

func (a *ActionLinks) line(ctx context.Context, label, action, app, ref string) string {
	if !a.Active(ctx) || app == "" || ref == "" {
		return ""
	}
	tok, err := a.Sign(ctx, action, app, ref)
	if err != nil {
		return ""
	}
	return "\n" + label + ": " + a.URL(tok)
}

// RollbackLine is the message line for a failed deploy, empty when links are off.
func (a *ActionLinks) RollbackLine(ctx context.Context, app, deployID string) string {
	return a.line(ctx, "Roll back", ActionLinkRollback, app, deployID)
}

// MuteLine is the message line that silences one alert rule for an hour, empty when links are off.
func (a *ActionLinks) MuteLine(ctx context.Context, app, ruleID string) string {
	return a.line(ctx, "Mute 1 hour", ActionLinkMute, app, ruleID)
}

// IsChatKind reports whether a channel kind shows a link as a tappable chat line; machine and paging kinds never get one.
func IsChatKind(k NotifyKind) bool {
	switch k {
	case NotifySlack, NotifyDiscord, NotifyTelegram, NotifyTeams, NotifyMattermost, NotifyGoogleChat,
		NotifyLark, NotifyRocketChat, NotifyWebex, NotifyMatrix, NotifyZulip:
		return true
	}
	return false
}
