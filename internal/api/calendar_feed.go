package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	calendarFeedPrefix   = "/api/v1/hooks/calendar/"
	calendarFeedTokenLen = 32
	// Output bounds: how far ahead the feed looks and how many runs one frequent cron may add.
	calendarFeedHorizon      = 90 * 24 * time.Hour
	calendarFeedHistory      = 7 * 24 * time.Hour
	calendarFeedMaxPerWindow = 100
	calendarFeedCertDuration = time.Hour

	// AuditActionCalendarFeedCreate is the audit event for creating or rotating a feed link.
	AuditActionCalendarFeedCreate = "calendar_feed.create"
	// AuditActionCalendarFeedRevoke is the audit event for withdrawing a feed link.
	AuditActionCalendarFeedRevoke = "calendar_feed.revoke"
)

type calendarFeedStore interface {
	SaveCalendarFeed(ctx context.Context, f store.CalendarFeed) error
	ResolveCalendarFeed(ctx context.Context, tokenHash string) (store.CalendarFeed, error)
	GetCalendarFeed(ctx context.Context, userID string) (store.CalendarFeed, error)
	DeleteCalendarFeed(ctx context.Context, userID string) (bool, error)
}

type calendarFeedStatus struct {
	Active    bool       `json:"active"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
}

type calendarFeedCreated struct {
	Path      string    `json:"path"`
	URL       string    `json:"url"`
	CreatedAt time.Time `json:"created_at"`
}

// calendarFeedLimiters keeps one public limiter per router so the capacity can follow the live setting.
var calendarFeedLimiters sync.Map

func (rt *Router) calendarFeedLimiter() *apiRateLimiter {
	// ref: 6b9236280732
	if l, ok := calendarFeedLimiters.Load(rt); ok {
		return l.(*apiRateLimiter)
	}
	l := newAPIRateLimiter(runtimesettings.ClampLimit(runtimesettings.KeySharingViewRatePerMin, 0))
	l.source = func() int {
		if rt.runtimeSettings == nil {
			return 0
		}
		return rt.runtimeSettings.Limit(context.Background(), runtimesettings.KeySharingViewRatePerMin)
	}
	actual, _ := calendarFeedLimiters.LoadOrStore(rt, l)
	return actual.(*apiRateLimiter)
}

func calendarFeedHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// calendarFeedCaller names the user whose own feed the request manages. A limited API token is
// refused, because the feed shows everything its owner can see.
func (rt *Router) calendarFeedCaller(w http.ResponseWriter, r *http.Request) (userID, tokenID string, st calendarFeedStore, ok bool) {
	st, ok = rt.tokens.(calendarFeedStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "calendar feeds are not available")
		return "", "", nil, false
	}
	if id, signedIn := rt.currentSessionUserID(r); signedIn {
		return id, "", st, true
	}
	if raw, has := bearerToken(r); has {
		if rec, err := rt.lookupBearerToken(r.Context(), raw); err == nil && rec.OwnerUserID != "" && rt.calendarFeedTokenUsable(r.Context(), rec) {
			return rec.OwnerUserID, rec.ID, st, true
		}
	}
	writeCodedError(w, http.StatusForbidden, errCodeStepUpSessionOnly, "calendar feeds belong to a person: sign in, or use an unrestricted API token of your own")
	return "", "", nil, false
}

// calendarFeedTokenUsable reports whether a token is live and carries no limit narrower than its owner.
func (rt *Router) calendarFeedTokenUsable(ctx context.Context, rec *store.APIToken) bool {
	// An agent token can be suspended or lose approval, which a standing link would outlive.
	if rec.AgentID != "" || rec.AgentName != "" || rec.Name == AIAssistantTokenName || rec.RevokedAt != nil || (rec.ExpiresAt != nil && !rec.ExpiresAt.After(time.Now())) || !rt.tokenIsUnscoped(ctx, rec.ID) {
		return false
	}
	policies, err := rt.policies.ListPoliciesForPrincipal(ctx, store.PrincipalTypeToken, rec.ID)
	if err != nil || len(policies) > 0 {
		return false
	}
	if s := rt.tokenNetworkDB(); s != nil {
		list, err := s.GetAPITokenNetworks(ctx, rec.ID)
		if err != nil || len(list) > 0 {
			return false
		}
	}
	return true
}

// handleGetCalendarFeed reports whether you have a calendar feed link, never the link itself.
func (rt *Router) handleGetCalendarFeed(w http.ResponseWriter, r *http.Request) {
	userID, _, st, ok := rt.calendarFeedCaller(w, r)
	if !ok {
		return
	}
	feed, err := st.GetCalendarFeed(r.Context(), userID)
	if err != nil && !errors.Is(err, store.ErrCalendarFeedNotFound) {
		rt.internalError(w, "api: get calendar feed failed", err)
		return
	}
	out := calendarFeedStatus{}
	if err == nil {
		out = calendarFeedStatus{Active: true, CreatedAt: &feed.CreatedAt}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// handleCreateCalendarFeed creates your private calendar feed link, shown once, replacing any earlier one.
func (rt *Router) handleCreateCalendarFeed(w http.ResponseWriter, r *http.Request) {
	userID, tokenID, st, ok := rt.calendarFeedCaller(w, r)
	if !ok {
		return
	}
	raw := make([]byte, calendarFeedTokenLen)
	if _, err := rand.Read(raw); err != nil {
		rt.internalError(w, "api: create calendar feed failed", err)
		return
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	now := time.Now().UTC()
	if err := st.SaveCalendarFeed(r.Context(), store.CalendarFeed{UserID: userID, TokenHash: calendarFeedHash(token), TokenID: tokenID, CreatedAt: now}); err != nil {
		rt.internalError(w, "api: create calendar feed failed", err)
		return
	}
	rt.auditCalendarFeed(r, AuditActionCalendarFeedCreate, userID, http.StatusCreated)
	path := calendarFeedPrefix + token + ".ics"
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, calendarFeedCreated{Path: path, URL: rt.dashboardLink(r.Context(), path), CreatedAt: now})
}

// handleRevokeCalendarFeed revokes your calendar feed link.
func (rt *Router) handleRevokeCalendarFeed(w http.ResponseWriter, r *http.Request) {
	userID, _, st, ok := rt.calendarFeedCaller(w, r)
	if !ok {
		return
	}
	found, err := st.DeleteCalendarFeed(r.Context(), userID)
	if err != nil {
		rt.internalError(w, "api: revoke calendar feed failed", err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "no calendar feed link to revoke")
		return
	}
	rt.auditCalendarFeed(r, AuditActionCalendarFeedRevoke, userID, http.StatusNoContent)
	w.WriteHeader(http.StatusNoContent)
}

// auditCalendarFeed never records the token or its hash.
func (rt *Router) auditCalendarFeed(r *http.Request, action, userID string, status int) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: calendar feed audit id failed", slog.String("error", err.Error()))
		return
	}
	a := rt.accessActor(r)
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityRead, Method: r.Method, Path: "/api/v1/calendar-feed", StatusCode: status,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action:     action, Detail: fmt.Sprintf(`{"user_id":%q}`, userID),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: calendar feed audit save failed", slog.String("error", err.Error()))
	}
}

// calendarViewer is what one user may see right now, decided per request and never cached in the link.
type calendarViewer struct {
	canRead func(app string) bool
	// instance is false for team scoped users, who have no access to the instance wide lists.
	instance   bool
	restricted bool
	scope      *resourceScope
	// principal is the feed owner with its clamped abilities and policies.
	principal scheduleViewer
}

var errCalendarViewerGone = errors.New("api: calendar feed owner has no access")

func (rt *Router) calendarViewerFor(ctx context.Context, feed store.CalendarFeed) (calendarViewer, error) {
	var v calendarViewer
	user, err := rt.auth.GetUserByID(ctx, feed.UserID)
	if errors.Is(err, store.ErrUserNotFound) {
		return v, errCalendarViewerGone
	}
	if err != nil {
		return v, fmt.Errorf("load feed owner: %w", err)
	}
	if rt.accountDisabled(ctx, user.ID) {
		return v, errCalendarViewerGone
	}
	if feed.TokenID != "" {
		rec, err := rt.tokens.GetAPITokenByID(ctx, feed.TokenID)
		if errors.Is(err, store.ErrAPITokenNotFound) {
			return v, errCalendarViewerGone
		}
		if err != nil {
			return v, fmt.Errorf("load feed token: %w", err)
		}
		if !rt.calendarFeedTokenUsable(ctx, rec) {
			return v, errCalendarViewerGone
		}
	}
	abilities := rt.clampToOwnerAbilities(ctx, user.ID, user.Abilities)
	if !hasAbility(abilities, AbilityRead) {
		return v, errCalendarViewerGone
	}
	policies, err := rt.policies.ListPoliciesForPrincipal(ctx, store.PrincipalTypeUser, user.ID)
	if err != nil {
		return v, fmt.Errorf("list feed owner policies: %w", err)
	}
	scope, err := rt.newResourceScope(ctx, store.PrincipalTypeUser, user.ID, policies)
	if err != nil {
		return v, fmt.Errorf("scope feed owner: %w", err)
	}
	canRead := rt.authorizeAppAccess(ctx, abilities, policies, scope, AbilityRead)
	return calendarViewer{
		principal:  scheduleViewer{store.PrincipalTypeUser, user.ID, abilities, policies, scope.teams, canRead},
		canRead:    canRead,
		instance:   scope.teams == nil || scope.teams.instance,
		restricted: len(policies) > 0 || scope.restricted(),
		scope:      scope,
	}, nil
}

// handlePublicCalendarFeed serves the iCalendar behind a feed link. Every refusal is the same 404.
func (rt *Router) handlePublicCalendarFeed(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "private, no-store")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	notFound := func() { writeError(w, http.StatusNotFound, "link not found") }
	st, ok := rt.tokens.(calendarFeedStore)
	if !ok {
		notFound()
		return
	}
	if ok, retry := rt.calendarFeedLimiter().allow("calendar-feed|" + clientIP(r)); !ok {
		writeRateLimited(w, retry)
		return
	}
	ctx := r.Context()
	feed, err := st.ResolveCalendarFeed(ctx, calendarFeedHash(strings.TrimSuffix(r.PathValue("token"), ".ics")))
	if errors.Is(err, store.ErrCalendarFeedNotFound) {
		notFound()
		return
	}
	if err != nil {
		rt.internalError(w, "api: resolve calendar feed failed", err)
		return
	}
	viewer, err := rt.calendarViewerFor(ctx, feed)
	if errors.Is(err, errCalendarViewerGone) {
		notFound()
		return
	}
	var events []calendarEvent
	if err == nil {
		// A partial feed would make calendar apps delete events, so any source failure fails the request.
		events, err = rt.calendarEvents(ctx, viewer, time.Now().UTC())
	}
	if err != nil {
		rt.internalError(w, "api: build calendar feed failed", err)
		return
	}
	name := "Maintenance and certificates"
	if rt.brand != nil {
		name = rt.brand.Name + " maintenance and certificates"
	}
	h.Set("Content-Type", "text/calendar; charset=utf-8")
	_, _ = w.Write([]byte(renderCalendar(name, events, time.Now().UTC())))
}

type calendarEvent struct {
	UID, Summary, Description string
	Start, End                time.Time
}

func (rt *Router) calendarEvents(ctx context.Context, v calendarViewer, now time.Time) ([]calendarEvent, error) {
	var out []calendarEvent
	for _, source := range []func(context.Context, calendarViewer, time.Time) ([]calendarEvent, error){
		rt.calendarScheduledEvents, rt.calendarRecurringEvents, rt.calendarCertificateEvents,
		rt.calendarPipelineEvents, rt.calendarDeployEvents,
	} {
		events, err := source(ctx, v, now)
		if err != nil {
			return nil, err
		}
		out = append(out, events...)
	}
	return out, nil
}

func (rt *Router) calendarScheduledEvents(ctx context.Context, v calendarViewer, now time.Time) ([]calendarEvent, error) {
	if rt.scheduledMaintenance == nil {
		return nil, nil
	}
	windows, err := rt.scheduledMaintenance.ListMaintenanceWindows(ctx, now.Add(-calendarFeedHistory))
	if err != nil {
		return nil, fmt.Errorf("list scheduled maintenance: %w", err)
	}
	var out []calendarEvent
	for _, w := range windows {
		if !rt.calendarSeesScheduled(ctx, v, w) {
			continue
		}
		detail := w.Message
		if w.Target != "" {
			detail = strings.TrimSpace(w.Scope + ": " + w.Target + "\n" + detail)
		}
		out = append(out, calendarEvent{UID: "scheduled-" + w.ID, Summary: "Maintenance: " + w.Title, Description: detail, Start: w.StartsAt, End: w.EndsAt})
	}
	return out, nil
}

func (rt *Router) calendarSeesScheduled(ctx context.Context, v calendarViewer, w store.MaintenanceWindow) bool {
	switch w.Scope {
	case store.MaintenanceScopeAll:
		return v.instance
	case store.MaintenanceScopeApp:
		return v.canRead(w.Target)
	case store.MaintenanceScopeProject:
		if !v.restricted {
			return true
		}
		db := rt.teamDB()
		if v.scope.teams == nil || db == nil {
			return false
		}
		teamID, err := db.TeamOfProject(ctx, w.Target)
		if err != nil {
			// A deleted project has no team, so its window is shown to nobody who is restricted.
			rt.logger.Warn("api: calendar feed project lookup failed", slog.String("error", err.Error()))
			return false
		}
		return v.scope.teams.allowsProject(teamID, w.Target)
	default:
		return false
	}
}

func (rt *Router) calendarRecurringEvents(ctx context.Context, v calendarViewer, now time.Time) ([]calendarEvent, error) {
	if rt.alertNoise == nil {
		return nil, nil
	}
	windows, err := rt.alertNoise.ListMaintenanceWindows(ctx)
	if err != nil {
		return nil, fmt.Errorf("list alert maintenance windows: %w", err)
	}
	var out []calendarEvent
	for _, w := range windows {
		if !w.Enabled {
			continue
		}
		targets := w.Targets
		switch w.Scope {
		case alerting.ScopeAll:
			if !v.instance {
				continue
			}
		case alerting.ScopeApp:
			// Only the app names this user can read are listed, never the other targets.
			targets = slices.DeleteFunc(slices.Clone(w.Targets), func(app string) bool { return !v.canRead(app) })
			if len(targets) == 0 {
				continue
			}
		default:
			if v.restricted {
				continue
			}
		}
		runs, err := w.Occurrences(now, now.Add(calendarFeedHorizon), calendarFeedMaxPerWindow)
		if err != nil {
			rt.logger.Warn("api: calendar feed skipped a maintenance window", slog.String("id", w.ID), slog.String("error", err.Error()))
			continue
		}
		detail := "Alerts are silenced"
		if w.Scope != alerting.ScopeAll {
			detail += " for " + w.Scope + ": " + strings.Join(targets, ", ")
		}
		for _, run := range runs {
			out = append(out, calendarEvent{UID: w.ID + "-" + run.Start.UTC().Format(icsTimeLayout), Summary: "Maintenance: " + w.Name, Description: detail, Start: run.Start, End: run.End})
		}
	}
	return out, nil
}

func (rt *Router) calendarCertificateEvents(ctx context.Context, v calendarViewer, now time.Time) ([]calendarEvent, error) {
	if rt.certs == nil {
		return nil, nil
	}
	infos, err := alerting.ListCertificates(ctx, rt.certs, rt.certExpiryWarningWindow, now, rt.logger)
	if err != nil {
		return nil, fmt.Errorf("list certificates: %w", err)
	}
	owners, err := rt.domainOwners(ctx)
	if err != nil {
		return nil, fmt.Errorf("certificate domain owners: %w", err)
	}
	snap := rt.tlsSnapshot(ctx)
	var out []calendarEvent
	for _, info := range infos {
		if !certVisible(info.Domain, info.SANs, owners, v.canRead) || snap.Suppressed(info.Domain) {
			continue
		}
		// Team scoped users only see certificates of apps they can read, not unowned ones.
		if !v.instance && len(owners[strings.ToLower(info.Domain)]) == 0 {
			continue
		}
		if info.NotAfter.Before(now.Add(-calendarFeedHistory)) {
			continue
		}
		out = append(out, calendarEvent{
			UID: "cert-" + calendarFeedHash(info.Domain)[:32], Summary: "Certificate expires: " + info.Domain,
			Description: "Issuer: " + info.Issuer, Start: info.NotAfter, End: info.NotAfter.Add(calendarFeedCertDuration),
		})
	}
	return out, nil
}

func (rt *Router) calendarPipelineEvents(ctx context.Context, v calendarViewer, now time.Time) ([]calendarEvent, error) {
	b := &scheduleBuilder{now: now, end: now.Add(calendarFeedHorizon), perItem: calendarFeedMaxPerWindow}
	if err := rt.addPipelineSchedules(ctx, b, v.principal); err != nil {
		return nil, err
	}
	out := make([]calendarEvent, 0, len(b.items))
	for _, e := range b.items {
		detail := e.ResourceType
		if len(e.Targets) > 0 {
			detail += ": " + strings.Join(e.Targets, ", ")
		}
		out = append(out, calendarEvent{
			UID: "pipeline-" + e.id + "-" + e.at.UTC().Format(icsTimeLayout), Summary: "Pipeline: " + e.Label,
			Description: detail, Start: e.at, End: e.at.Add(calendarFeedCertDuration),
		})
	}
	return out, nil
}

const icsTimeLayout = "20060102T150405Z"

// icsEscape escapes an RFC 5545 TEXT value. Line breaks become a literal \n and other control
// characters are dropped, so stored text can never start a new property.
func icsEscape(s string) string {
	s = strings.NewReplacer("\r\n", "\n", "\r", "\n", " ", "\n", " ", "\n").Replace(strings.ToValidUTF8(s, ""))
	var b strings.Builder
	for _, c := range s {
		switch {
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\\', c == ';', c == ',':
			b.WriteByte('\\')
			b.WriteRune(c)
		case c == '\t' || !unicode.IsControl(c):
			b.WriteRune(c)
		}
	}
	return b.String()
}

// icsLine writes one content line folded at 75 octets without splitting a rune.
func icsLine(b *strings.Builder, line string) {
	limit := 75
	for len(line) > limit {
		cut := limit
		for cut > 0 && !utf8.RuneStart(line[cut]) {
			cut--
		}
		b.WriteString(line[:cut])
		b.WriteString("\r\n ")
		line = line[cut:]
		limit = 74
	}
	b.WriteString(line)
	b.WriteString("\r\n")
}

func renderCalendar(name string, events []calendarEvent, now time.Time) string {
	var b strings.Builder
	for _, l := range []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//" + icsEscape(name) + "//EN", "CALSCALE:GREGORIAN", "METHOD:PUBLISH", "X-WR-CALNAME:" + icsEscape(name)} {
		icsLine(&b, l)
	}
	for _, e := range events {
		for _, l := range []string{
			"BEGIN:VEVENT",
			"UID:" + icsEscape(e.UID) + "@calendar-feed",
			"DTSTAMP:" + now.UTC().Format(icsTimeLayout),
			"DTSTART:" + e.Start.UTC().Format(icsTimeLayout),
			"DTEND:" + e.End.UTC().Format(icsTimeLayout),
			"SUMMARY:" + icsEscape(e.Summary),
			"DESCRIPTION:" + icsEscape(e.Description),
			"END:VEVENT",
		} {
			icsLine(&b, l)
		}
	}
	icsLine(&b, "END:VCALENDAR")
	return b.String()
}

// revokeCalendarFeed ends the user's link along with their other credentials.
func (rt *Router) revokeCalendarFeed(ctx context.Context, userID string) {
	st, ok := rt.tokens.(calendarFeedStore)
	if !ok || userID == "" {
		return
	}
	if _, err := st.DeleteCalendarFeed(ctx, userID); err != nil {
		rt.logger.Warn("api: calendar feed revoke failed", slog.String("user_id", userID), slog.String("error", err.Error()))
	}
}
