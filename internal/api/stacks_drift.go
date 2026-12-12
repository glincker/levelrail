package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/stackdrift"
	"github.com/glincker/levelrail/internal/store"
)

// The shared drift token lives APP_STACK_DRIFT_TOKEN_TTL (default 2h) and
// rotates inside the runtime-settable lead; the TTL bounds a token orphaned by a crash.
const (
	envStackDriftTTL          = "APP_STACK_DRIFT_TOKEN_TTL"
	defaultStackDriftTokenTTL = 2 * time.Hour
	stackDriftTokenName       = "stack-drift"
	iacDriftTokenName         = "iac-drift"

	auditActionTokenRotated = "tokens.rotated"
)

func (rt *Router) stackDriftTokenLife(ctx context.Context) (ttl, renew time.Duration) {
	ttl = envDuration(envStackDriftTTL, defaultStackDriftTokenTTL)
	renew = ttl / 4
	if rt.runtimeSettings != nil {
		// The registry seeds this from the env, so the default is unchanged.
		if m := rt.runtimeSettings.Int(ctx, runtimesettings.KeyStackDriftRotationMinutes); m > 0 {
			ttl = time.Duration(m) * time.Minute
		}
		renew = rt.runtimeSettings.SystemTokenRotationLead(ctx)
	}
	return ttl, effectiveRotationLead(renew, ttl)
}

// effectiveRotationLead keeps the lead at least an eighth of the lifetime, so a
// drift pass that starts on a fresh token finishes before it expires, and below
// half so a call never mints a new token every time.
func effectiveRotationLead(setting, ttl time.Duration) time.Duration {
	return min(max(setting, ttl/8), ttl/2)
}

// recordSystemTokenRotation writes one audit row per platform rotation: ids only, never a token value.
func (rt *Router) recordSystemTokenRotation(ctx context.Context, name, oldID, newID string, oldRevoked bool) {
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: system token rotation audit id failed", slog.String("error", err.Error()))
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: auditActorSystem, ActorID: "token-rotation", ActorName: "token rotation",
		Ability: AbilityRoot, Method: http.MethodPost, Path: "/api/v1/auth/tokens", StatusCode: http.StatusOK,
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: "system", Action: auditActionTokenRotated,
		Detail: fmt.Sprintf(`{"name":%q,"old_id":%q,"new_id":%q,"old_revoked":%t}`, name, oldID, newID, oldRevoked),
	}
	if err := rt.auditLog.SaveAuditEntry(ctx, entry); err != nil {
		rt.logger.Warn("api: save system token rotation audit failed", slog.String("error", err.Error()))
	}
}

// RevokeStaleStackDriftTokens revokes system-minted drift tokens left by an
// earlier process; call it once at startup, before the first drift pass.
func (rt *Router) RevokeStaleStackDriftTokens(ctx context.Context) {
	toks, err := rt.tokens.ListAPITokens(ctx)
	if err != nil {
		rt.logger.Warn("api: stack drift: list stale tokens failed", slog.String("error", err.Error()))
		return
	}
	for _, t := range toks {
		if (t.Name != stackDriftTokenName && t.Name != iacDriftTokenName) || t.RevokedAt != nil || t.OwnerUserID != "" || t.AgentName != "" {
			continue
		}
		if err := rt.tokens.RevokeAPIToken(ctx, t.ID); err != nil && !errors.Is(err, store.ErrAPITokenNotFound) {
			rt.logger.Warn("api: stack drift: revoke stale token failed", slog.String("error", err.Error()))
		}
	}
}

// stackDriftReader is the optional store surface behind the drift payload.
type stackDriftReader interface {
	GetStackDrift(ctx context.Context, stackID string) (store.StackDrift, bool, error)
	ListStackDrift(ctx context.Context) ([]store.StackDrift, error)
}

type stackDriftItem struct {
	Kind   string   `json:"kind"`
	Name   string   `json:"name"`
	Scope  string   `json:"scope,omitempty"`
	Action string   `json:"action"`
	Fields []string `json:"fields,omitempty"`
}

// stackDriftResource is the latest drift check; summaries hold field paths
// only, never values.
type stackDriftResource struct {
	Status    string           `json:"status"`
	CheckedAt string           `json:"checked_at,omitempty"`
	Revision  int              `json:"revision,omitempty"`
	Summary   []stackDriftItem `json:"summary"`
}

func stackDriftOf(ctx context.Context, ss StackStore, stackID string) stackDriftResource {
	out := stackDriftResource{Status: store.StackDriftNone, Summary: []stackDriftItem{}}
	rd, ok := ss.(stackDriftReader)
	if !ok {
		return out
	}
	d, found, err := rd.GetStackDrift(ctx, stackID)
	if err != nil || !found {
		return out
	}
	out.Status, out.Revision, out.CheckedAt = d.Status, d.Revision, fmtStackTime(d.CheckedAt)
	for _, it := range d.Summary {
		out.Summary = append(out.Summary, stackDriftItem(it))
	}
	return out
}

// stackDriftToken is the one in-process read token every drift pass shares, so
// the token table does not grow by a row per pass.
type stackDriftToken struct {
	mu      sync.Mutex
	raw     string
	id      string
	expires time.Time
}

// driftToken returns a live token, rotating it (and revoking the old one) when less
// than the renew window of its life is left. StackDriftLive must stay single
// caller: rotation revokes the old token, so a second caller would get 401s mid pass.
func (rt *Router) driftToken(ctx context.Context) (string, error) {
	return rt.readToken(ctx, &rt.stackDrift, stackDriftTokenName)
}

// readToken rotates and returns one in-process read token held in d under name.
func (rt *Router) readToken(ctx context.Context, d *stackDriftToken, name string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	ttl, renew := rt.stackDriftTokenLife(ctx)
	if d.raw != "" && time.Until(d.expires) > renew {
		return d.raw, nil
	}
	oldID, oldRevoked := d.id, true
	if d.id != "" {
		if err := rt.tokens.RevokeAPIToken(context.WithoutCancel(ctx), d.id); err != nil {
			oldRevoked = false
			rt.logger.Warn("api: stack drift: revoke read token failed", slog.String("error", err.Error()))
		}
		d.raw, d.id = "", ""
	}
	expires := time.Now().Add(ttl)
	raw, rec, err := MintAgentAPIToken(ctx, rt.tokens, name, []string{AbilityRead}, &expires, agentIdentity{}, "")
	if err == nil {
		err = rt.markSystemToken(ctx, rec.ID)
		if err != nil {
			_ = rt.tokens.RevokeAPIToken(context.WithoutCancel(ctx), rec.ID)
		}
	}
	if err != nil {
		return "", fmt.Errorf("api: stack drift: mint read token: %w", err)
	}
	d.raw, d.id, d.expires = raw, rec.ID, expires
	if oldID != "" {
		rt.recordSystemTokenRotation(context.WithoutCancel(ctx), name, oldID, rec.ID, oldRevoked)
	}
	return raw, nil
}

// StackDriftLive gives the drift checker read access to live state through
// the full handler chain, on a shared read-only system token.
func (rt *Router) StackDriftLive(ctx context.Context) (iac.Doer, func(), error) {
	raw, err := rt.driftToken(ctx)
	if err != nil {
		return nil, nil, err
	}
	rt.iac.once.Do(func() { rt.iac.h = rt.Handler() })
	orig, err := http.NewRequestWithContext(ctx, http.MethodGet, "/", nil)
	if err != nil {
		return nil, nil, err
	}
	orig.Header.Set("Authorization", "Bearer "+raw)
	orig.RemoteAddr = "127.0.0.1:0"
	rt.stackDrift.mu.Lock()
	id := rt.stackDrift.id
	rt.stackDrift.mu.Unlock()
	return driftDoer{inner: &loopbackDoer{h: rt.iac.h, orig: orig}, tokenID: id}, func() {}, nil
}

// driftReadKey marks a sub-request the drift checker sent, holding its token id.
type driftReadKey struct{}

type driftDoer struct {
	inner   iac.Doer
	tokenID string
}

func (d driftDoer) Do(ctx context.Context, method, path string, body, out any) error {
	return d.inner.Do(context.WithValue(ctx, driftReadKey{}, d.tokenID), method, path, body, out)
}

// driftReadPatterns is the exact GET set the drift token may read. It is kept
// apart from stackVerbPatterns so a new sensitive GET there never widens it.
var driftReadPatterns = map[string]bool{
	"GET /api/v1/nodes":                  true,
	"GET /api/v1/nodes/{id}/labels":      true,
	"GET /api/v1/nodes/{id}/taints":      true,
	"GET /api/v1/settings/runtime":       true,
	"GET /api/v1/settings/runtime/{key}": true,
}

// driftReadGranted lets the in-process drift token read the root-only node and
// setting routes an install stack may own, so a hand edit there shows as drift.
// GETs only; a context value never arrives over the wire.
func (rt *Router) driftReadGranted(r *http.Request, tokenID string) bool {
	id, _ := r.Context().Value(driftReadKey{}).(string)
	if id == "" || id != tokenID || r.Method != http.MethodGet || !strings.HasPrefix(r.Pattern, http.MethodGet+" ") {
		return false
	}
	if !driftReadPatterns[r.Pattern] {
		return false
	}
	rt.stackDrift.mu.Lock()
	defer rt.stackDrift.mu.Unlock()
	return rt.stackDrift.id == tokenID
}

// stackDriftAttentionItems raises one item per drifted stack. The drift policy
// only changes enforcement, never whether the stack is reported.
func (rt *Router) stackDriftAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ss := rt.stackStore()
	rd, ok := ss.(stackDriftReader)
	if !ok {
		return nil
	}
	drifts, err := rd.ListStackDrift(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list stack drift failed", slog.String("error", err.Error()))
		return nil
	}
	names := map[string]string{}
	if stacks, err := ss.ListStacks(r.Context()); err == nil {
		for _, s := range stacks {
			names[s.ID] = s.Name
		}
	}
	var items []attention.Item
	for _, d := range drifts {
		name, known := names[d.StackID]
		if d.Status != store.StackDriftDrifted || !known {
			continue
		}
		// Read on the feed is not read on this stack: a name alone leaks its existence.
		if !rt.stillAuthorized(r.Context(), r, AbilityRead, "stack:"+name) {
			continue
		}
		detail := fmt.Sprintf("%d resource(s) differ from revision %d, last checked %s", len(d.Summary), d.Revision, d.CheckedAt.UTC().Format(time.RFC3339))
		items = append(items, feedItem(attention.Warning, attention.KindStackDrift, name, detail, map[string]string{"stack": name, "revision": fmt.Sprint(d.Revision)}))
	}
	return items
}

// StackProjectName resolves a project id to its name for the drift checker.
func (rt *Router) StackProjectName(ctx context.Context, id string) string {
	return rt.projectName(ctx, id)
}

// StackDriftInterval is the live drift pass interval; 0 means off. Without
// runtime settings it falls back to the env seed.
func (rt *Router) StackDriftInterval(ctx context.Context) time.Duration {
	if rt.runtimeSettings == nil {
		return stackdrift.IntervalFromEnv()
	}
	return time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyStackDriftIntervalSecs)) * time.Second
}

// StackDriftSummaryMax is the live cap on items in one drift summary.
func (rt *Router) StackDriftSummaryMax(ctx context.Context) int {
	if rt.runtimeSettings == nil {
		return 0
	}
	return rt.runtimeSettings.Int(ctx, runtimesettings.KeyStackDriftSummaryMax)
}

// driftEventStore wraps the checker store: it caps the summary by the live
// setting and emits stacks.drifted when a stack newly turns drifted.
type driftEventStore struct {
	stackdrift.Store
	rt *Router
}

// StackDriftStore wraps a checker store so drift passes emit events and honor live settings.
func (rt *Router) StackDriftStore(inner stackdrift.Store) stackdrift.Store {
	return driftEventStore{Store: inner, rt: rt}
}

func (s driftEventStore) SetStackDrift(ctx context.Context, d store.StackDrift) error {
	if m := s.rt.StackDriftSummaryMax(ctx); m > 0 && len(d.Summary) > m {
		d.Summary = d.Summary[:m]
	}
	wasDrifted := false
	if rd, ok := s.Store.(stackDriftReader); ok {
		prev, found, err := rd.GetStackDrift(ctx, d.StackID)
		wasDrifted = err == nil && found && prev.Status == store.StackDriftDrifted
	}
	if err := s.Store.SetStackDrift(ctx, d); err != nil {
		return err
	}
	if d.Status == store.StackDriftDrifted && !wasDrifted {
		s.rt.emitDriftEvent(ctx, s.Store, d)
	}
	return nil
}

// emitDriftEvent names drifted items and their count, never a live or desired value.
func (rt *Router) emitDriftEvent(ctx context.Context, st stackdrift.Store, d store.StackDrift) {
	stacks, err := st.ListStacks(ctx)
	if err != nil {
		return
	}
	name := d.StackID
	for _, sr := range stacks {
		if sr.ID == d.StackID {
			name = sr.Name
		}
	}
	names := make([]string, 0, len(d.Summary))
	for _, it := range d.Summary {
		names = append(names, it.Kind+"/"+it.Name)
	}
	rt.emitStackEvent(ctx, stackEventDrifted, name, "system:drift-check", "", d.Revision, names, map[string]int{"drifted": len(d.Summary)})
}
