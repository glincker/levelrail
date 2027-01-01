package api

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/eventhook/eventtypes"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

const (
	attentionChannelSendTimeout = 15 * time.Second
	attentionInboxRulePrefix    = "attention:"
	attentionInboxRuleKind      = "attention"
)

type attentionEpisodeStore interface {
	ListUsers(ctx context.Context) ([]store.User, error)
	ListLiveAttentionEpisodes(ctx context.Context) ([]store.AttentionEpisode, error)
	ListAttentionEpisodes(ctx context.Context, openOnly bool, limit int) ([]store.AttentionEpisode, error)
	SaveAttentionEpisode(ctx context.Context, e store.AttentionEpisode) error
	CountAttentionMessages(ctx context.Context, since time.Time) (int, error)
	PruneAttentionEpisodes(ctx context.Context, before time.Time) error
}

type attentionDelivery struct {
	push    alerting.PushSender
	baseURL func(ctx context.Context) string
}

// SetAttentionDelivery wires browser push and the dashboard address used in warning messages.
func (rt *Router) SetAttentionDelivery(push alerting.PushSender, baseURL func(ctx context.Context) string) {
	// ref: a164e5a98c85
	rt.attentionSend = attentionDelivery{push: push, baseURL: baseURL}
}

// attentionFailureHandler counts failed source reads, so a sample with one never clears a warning.
type attentionFailureHandler struct {
	slog.Handler
	failures *atomic.Uint64
}

func (h attentionFailureHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return level >= slog.LevelWarn || h.Handler.Enabled(ctx, level)
}

func (h attentionFailureHandler) Handle(ctx context.Context, rec slog.Record) error {
	if rec.Level >= slog.LevelWarn &&
		(strings.HasPrefix(rec.Message, "api: attention feed") || strings.HasPrefix(rec.Message, "api: appliance check")) {
		h.failures.Add(1)
	}
	if !h.Handler.Enabled(ctx, rec.Level) {
		return nil
	}
	return h.Handler.Handle(ctx, rec)
}

func (h attentionFailureHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return attentionFailureHandler{h.Handler.WithAttrs(attrs), h.failures}
}

func (h attentionFailureHandler) WithGroup(name string) slog.Handler {
	return attentionFailureHandler{h.Handler.WithGroup(name), h.failures}
}

// RunAttentionSampler opens and clears warning episodes and sends their messages until ctx ends.
func (rt *Router) RunAttentionSampler(ctx context.Context) {
	if rt.runtimeSettings == nil {
		return
	}
	every := func(ctx context.Context) time.Duration {
		return time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyAttentionSampleSeconds)) * time.Second
	}
	// Waiting first lets cached sources warm up after a restart before anything can look gone.
	footprint.AfterVar(ctx, every(ctx), every, func(ctx context.Context) {
		if err := rt.sampleAttention(ctx, time.Now()); err != nil {
			rt.logger.Warn("api: attention sampler failed", slog.String("error", err.Error()))
		}
	})
}

// attentionViewerKey carries the sampler's internal system identity. The type is unexported and
// only attentionViewerRequest sets it, so nothing a client sends can produce it.
type attentionViewerKey struct{}

func attentionViewerFrom(ctx context.Context) (refCaller, bool) {
	c, ok := ctx.Value(attentionViewerKey{}).(refCaller)
	return c, ok
}

// attentionViewerRequest is an in process request reading the feed as an instance user
// with exactly these abilities. Only server code can set these context values.
func attentionViewerRequest(ctx context.Context, userID string, abilities []string) (*http.Request, error) {
	viewer := refCaller{principalType: store.PrincipalTypeUser, principalID: userID, abilities: abilities}
	ctx = context.WithValue(ctx, attentionViewerKey{}, viewer)
	ctx = context.WithValue(ctx, teamScopeKey{}, (*teamScope)(nil))
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/attention/feed", nil)
	if err != nil {
		return nil, fmt.Errorf("api: attention sampler: build request: %w", err)
	}
	return r, nil
}

func (rt *Router) attentionViewItems(ctx context.Context, userID, ability string, now time.Time) (items []attention.Item, err error) {
	r, err := attentionViewerRequest(ctx, userID, []string{ability})
	if err != nil {
		return nil, err
	}
	// Loads the viewer's policies once, so every source honors a Deny.
	r = rt.withReadCaller(r)
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("api: attention sampler: source panicked: %v", p)
		}
	}()
	return rt.computeAttentionItems(r, []string{ability}, now), nil
}

// sampleAttention is one round: read, reconcile, send.
func (rt *Router) sampleAttention(ctx context.Context, now time.Time) error {
	db, ok := rt.apps.(attentionEpisodeStore)
	if !ok {
		return nil
	}
	users, err := db.ListUsers(ctx)
	if err != nil {
		return fmt.Errorf("list users: %w", err)
	}
	i := slices.IndexFunc(users, func(u store.User) bool { return hasAbility(u.Abilities, AbilityRoot) })
	if i < 0 {
		return nil
	}
	admin := users[i].ID

	before := rt.attentionReadFailures.Load()
	items, err := rt.attentionViewItems(ctx, admin, AbilityRoot, now)
	if err != nil {
		return err
	}
	attention.FillCommands(items)
	readable, err := rt.attentionViewItems(ctx, admin, AbilityRead, now)
	if err != nil {
		return err
	}
	var silences []store.Silence
	silencesKnown := true
	if s := rt.silenceStore(); s != nil {
		if _, err := s.ListSilences(ctx); err != nil {
			silencesKnown = false
			rt.logger.Warn("api: attention sampler: list silences failed", slog.String("error", err.Error()))
		} else {
			silences = rt.activeSilences(ctx, now)
		}
	}
	partial := ctx.Err() != nil || rt.attentionReadFailures.Load() != before

	known, err := db.ListLiveAttentionEpisodes(ctx)
	if err != nil {
		return err
	}
	hold := time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyAttentionClearHold)) * time.Minute
	changed, err := alerting.ReconcileAttention(known, attentionSample(items, readable, silences, now), partial, hold, now)
	if err != nil {
		return err
	}
	if err := rt.saveAttentionChanges(ctx, db, changed); err != nil {
		return err
	}
	// With silences unreadable a muted warning looks open, so announcing waits.
	if silencesKnown {
		if err := rt.announceAttentionOpened(ctx, db, known, changed, items, now); err != nil {
			return err
		}
	}
	days := rt.runtimeSettings.Limit(ctx, runtimesettings.KeyAttentionHistoryDays)
	if err := db.PruneAttentionEpisodes(ctx, now.AddDate(0, 0, -days)); err != nil {
		return err
	}
	if !silencesKnown || !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyAttentionNotifyEnabled) {
		return nil
	}
	return rt.sendAttention(ctx, db, now)
}

// saveAttentionChanges sends each cleared event right after its own save, so a later failure loses none.
func (rt *Router) saveAttentionChanges(ctx context.Context, db attentionEpisodeStore, changed []store.AttentionEpisode) error {
	for _, e := range changed {
		if err := db.SaveAttentionEpisode(ctx, e); err != nil {
			return err
		}
		if !e.ClearedAt.IsZero() && !e.EventOpenedAt.IsZero() {
			rt.emitAttentionEvent(eventtypes.AttentionCleared, e, "")
		}
	}
	return nil
}

// announceAttentionOpened sends opened for every seen, unsilenced episode that never sent it,
// worst first and capped per round; the rest follow in later rounds.
func (rt *Router) announceAttentionOpened(ctx context.Context, db attentionEpisodeStore, known, changed []store.AttentionEpisode, items []attention.Item, now time.Time) error {
	seen := map[string]attention.Item{}
	for _, it := range items {
		seen[it.ID] = it
	}
	latest := map[string]store.AttentionEpisode{}
	for _, e := range slices.Concat(known, changed) {
		latest[e.ID] = e
	}
	var due []store.AttentionEpisode
	for _, e := range latest {
		if _, ok := seen[e.Key]; ok && e.ClearedAt.IsZero() && e.EventOpenedAt.IsZero() && !e.Silenced {
			due = append(due, e)
		}
	}
	ranks := []string{attention.Info, attention.Warning, attention.Critical}
	slices.SortFunc(due, func(a, b store.AttentionEpisode) int {
		return cmp.Or(slices.Index(ranks, b.Severity)-slices.Index(ranks, a.Severity), a.OpenedAt.Compare(b.OpenedAt), strings.Compare(a.Key, b.Key))
	})
	for _, e := range due[:min(len(due), rt.runtimeSettings.Limit(ctx, runtimesettings.KeyAttentionHourlyCap))] {
		e.EventOpenedAt = now
		if err := db.SaveAttentionEpisode(ctx, e); err != nil {
			return err
		}
		rt.emitAttentionEvent(eventtypes.AttentionOpened, e, seen[e.Key].Command)
	}
	return nil
}

// emitAttentionEvent sends one episode to event webhooks. The payload leaves the server, so
// free text is redacted and a key that carries redacted text is hashed.
func (rt *Router) emitAttentionEvent(typ string, e store.AttentionEpisode, command string) {
	// A resource can be a caller typed account name, which may hold a pasted "password=..." pair.
	subject, key := alerting.RedactDeliveryError(secretmask.RedactText(e.Resource)), e.Key
	title, detail := e.Title, e.Detail
	if subject != e.Resource && e.Resource != "" {
		title, detail = strings.ReplaceAll(title, e.Resource, subject), strings.ReplaceAll(detail, e.Resource, subject)
	}
	if subject != e.Resource || alerting.RedactDeliveryError(key) != key {
		sum := sha256.Sum256([]byte(key))
		key = "redacted:" + hex.EncodeToString(sum[:12])
	}
	rt.EmitEvent(typ, map[string]any{
		"episode_id": e.ID, "key": key, "kind": e.Kind, "severity": e.Severity, "subject": subject,
		"title": alerting.RedactDeliveryError(title), "detail": alerting.AttentionDetail(e.Kind, detail),
		"next_command": alerting.RedactDeliveryError(command),
	})
}

func attentionSample(items, readable []attention.Item, silences []store.Silence, now time.Time) []alerting.AttentionItemNow {
	visible := map[string]bool{}
	for _, it := range readable {
		visible[it.ID] = true
	}
	out := make([]alerting.AttentionItemNow, 0, len(items))
	for _, it := range items {
		// Recommendations are advice, not warnings.
		class := it.Class
		if class == "" {
			class = attention.ClassOf(it.Kind, it.Subject)
		}
		if class == attention.ClassRecommendation {
			continue
		}
		s := alerting.AttentionItemNow{
			Key: it.ID, Kind: it.Kind, Resource: it.Subject, Severity: it.Severity, Title: it.Title,
			Detail: alerting.AttentionDetail(it.Kind, it.Detail), Link: it.Link, ReadVisible: visible[it.ID],
		}
		s.App, _ = strings.CutPrefix(attentionScope(it.Kind, it.Subject, it.Link), resourcePrefixApp)
		if s.Title == "" {
			s.Title = it.Subject
		}
		if sil, muted := store.FindSilence(silences, it.ID, "", now); muted {
			s.Silenced, s.SilencedBy = true, sil.CreatedBy
		}
		out = append(out, s)
	}
	return out
}

// attentionScope is the one resource a warning is about, such as "app:web", read from its dashboard
// link. Empty means the server or several resources, which only an instance admin may read about.
func attentionScope(kind, subject, link string) string {
	// Its text names the app being called too, and the row cannot say which one.
	if kind == attention.KindAppAddressBroken {
		return ""
	}
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	for prefix, scope := range map[string]string{"/apps/": resourcePrefixApp, "/databases/": resourcePrefixDatabase, "/domains/": scopePrefixDomain} {
		if rest, ok := strings.CutPrefix(u.Path, prefix); ok {
			if name, _, _ := strings.Cut(rest, "/"); name != "" {
				return scope + name
			}
			return ""
		}
	}
	switch {
	case u.Path == "/domains" && subject != "":
		return scopePrefixDomain + subject
	case u.Path == "/settings/stacks" && u.Query().Get("stack") != "":
		return scopePrefixStack + u.Query().Get("stack")
	case kind == attention.KindStackDrift && subject != "":
		return scopePrefixStack + subject
	}
	return ""
}

func (rt *Router) sendAttention(ctx context.Context, db attentionEpisodeStore, now time.Time) error {
	live, err := db.ListLiveAttentionEpisodes(ctx)
	if err != nil {
		return err
	}
	sent, err := db.CountAttentionMessages(ctx, now.Add(-time.Hour))
	if err != nil {
		return err
	}
	rs := rt.runtimeSettings
	budget := rs.Limit(ctx, runtimesettings.KeyAttentionHourlyCap) - sent
	msgs := alerting.PlanAttentionMessages(live, rs.String(ctx, runtimesettings.KeyAttentionNotifyMinimum), budget, now)
	for i, m := range msgs {
		// Distinct send times let the hourly cap count messages, not rows.
		rt.deliverAttention(ctx, db, m, now.Add(time.Duration(i)))
	}
	return nil
}

func (rt *Router) deliverAttention(ctx context.Context, db attentionEpisodeStore, m alerting.AttentionMessage, at time.Time) {
	first := m.Episodes[0]
	base := ""
	if rt.attentionSend.baseURL != nil {
		base = rt.attentionSend.baseURL(ctx)
	}
	path := attentionItemPath(first.Key)
	text := m.Text(base, path)
	failure, external := rt.sendAttentionChannels(ctx, text)
	if rt.runtimeSettings.Bool(ctx, runtimesettings.KeyAttentionNotifyPush) && rt.attentionSend.push != nil {
		if err := rt.pushAttention(ctx, m, path); err != nil {
			failure = alerting.RedactDeliveryError(err.Error())
		}
	}
	// With channels configured, one must accept the message; without, push and inbox carry it.
	delivered := external != 0
	for _, e := range m.Episodes {
		if e.Attempts == 0 {
			rt.recordAttentionInbox(ctx, e, at, delivered, failure)
		}
		e.SendError = failure
		switch {
		case !delivered:
			e.Attempts++
			e.NextAttemptAt = at.Add(rt.attentionRetryDelay(ctx, e.Attempts))
		case e.ClearedAt.IsZero():
			e.NotifiedAt, e.Attempts, e.NextAttemptAt = at, 0, time.Time{}
		default:
			e.ResolvedNotifiedAt, e.Attempts, e.NextAttemptAt = at, 0, time.Time{}
		}
		if err := db.SaveAttentionEpisode(ctx, e); err != nil {
			rt.logger.Warn("api: attention sampler: save delivery failed", slog.String("error", err.Error()))
		}
	}
}

func attentionItemPath(key string) string { return "/status?item=" + url.QueryEscape(key) }

func (rt *Router) attentionRetryDelay(ctx context.Context, attempts int) time.Duration {
	ceiling := time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyAttentionRetryMax)) * time.Minute
	d := time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyAttentionSampleSeconds)) * time.Second
	for n := 1; n < attempts && d < ceiling; n++ {
		d *= 2
	}
	return min(d, ceiling)
}

// sendAttentionChannels sends to the chosen server wide channels. external is -1 when none
// is configured, else how many accepted the message.
func (rt *Router) sendAttentionChannels(ctx context.Context, text string) (failure string, external int) {
	return rt.sendServerWideChannels(ctx, attentionChannelIDs(rt.runtimeSettings.String(ctx, runtimesettings.KeyAttentionNotifyChannels)), text)
}

// sendServerWideChannels sends to the enabled server wide channels among ids, with the same results.
func (rt *Router) sendServerWideChannels(ctx context.Context, ids []string, text string) (failure string, external int) {
	if len(ids) == 0 {
		return "", -1
	}
	sender, ok := rt.notificationChannelTester.(untrustedNoticeSender)
	if !ok || rt.notificationChannels == nil {
		return "no notification sender is configured", 0
	}
	channels, err := rt.notificationChannels.ListNotificationChannels(ctx)
	if err != nil {
		return "channels could not be read", 0
	}
	for _, c := range channels {
		// Project channels never receive server messages, even if one was saved here by hand.
		if !slices.Contains(ids, c.ID) || !c.Enabled || c.ProjectID != "" {
			continue
		}
		sctx, cancel := context.WithTimeout(ctx, attentionChannelSendTimeout)
		err := sender.SendUntrustedNotice(sctx, c, text)
		cancel()
		if err != nil {
			failure = alerting.RedactDeliveryError(err.Error())
			rt.logger.Warn("api: server notice: send failed", slog.String("channel_id", c.ID), slog.String("error", failure))
			continue
		}
		external++
	}
	if external == 0 && failure == "" {
		failure = "no chosen channel is enabled and server wide"
	}
	return failure, external
}

func attentionChannelIDs(v string) []string {
	return strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' })
}

// pushAttention reaches admins only. The push opens the item; it never acts.
func (rt *Router) pushAttention(ctx context.Context, m alerting.AttentionMessage, path string) error {
	first := m.Episodes[0]
	title, body := alerting.RedactDeliveryError(first.Title), alerting.AttentionDetail(first.Kind, first.Detail)
	switch {
	case len(m.Episodes) > 1:
		title, body, path = "Server warnings", strconv.Itoa(len(m.Episodes))+" updates", "/status"
	case m.Resolved():
		title, body = "[RESOLVED] "+title, ""
	}
	ctx = alerting.WithPushLink(ctx, alerting.PushLink{URL: path, Tag: "attention-" + first.ID})
	return rt.attentionSend.push.Send(ctx, title, body, alerting.PushAudience{Severity: first.Severity})
}

// recordAttentionInbox adds the inbox row. The inbox is shared with read only users, so
// items above their reach stay out of it and go by push and channel only.
func (rt *Router) recordAttentionInbox(ctx context.Context, e store.AttentionEpisode, at time.Time, delivered bool, failure string) {
	h, ok := rt.inbox.(noticeHistoryWriter)
	if !ok || !e.ReadVisible {
		return
	}
	entry := alerting.HistoryEntry{
		At: at, RuleID: attentionInboxRulePrefix + e.Key, RuleName: e.Title, RuleKind: attentionInboxRuleKind,
		ResourceID: e.Key, App: e.App, Scope: attentionScope(e.Kind, e.Resource, e.Link), Severity: e.Severity, Event: alerting.EventFired, Detail: e.Detail,
		Outcome: alerting.OutcomeSent, Error: failure,
	}
	if !e.ClearedAt.IsZero() {
		entry.Event = alerting.EventResolved
	}
	if !delivered {
		entry.Outcome = alerting.OutcomeFailed
	}
	if err := h.RecordHistory(ctx, entry); err != nil {
		rt.logger.Warn("api: attention sampler: record inbox failed", slog.String("error", err.Error()))
	}
}
