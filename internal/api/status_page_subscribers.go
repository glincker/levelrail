package api

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"html"
	"log/slog"
	"net/http"
	netmail "net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/email"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/statuspage"
	"github.com/glincker/levelrail/internal/store"
)

const (
	statusSubscribePath = "/public/status/subscribe"
	statusConfirmPath   = "/public/status/subscribe/confirm"
	statusSubscribeBody = 4 << 10
	statusNotifyTimeout = 2 * time.Minute

	statusConfirmMailTimeout = 30 * time.Second
)

// statusSubscriberStore is the mailing list persistence; *store.DB satisfies it.
type statusSubscriberStore interface {
	UpsertStatusSubscriber(ctx context.Context, id, email, tokenHash string, expires, now time.Time, cooldown time.Duration) (bool, error)
	ConfirmStatusSubscriber(ctx context.Context, tokenHash string, now time.Time) (bool, error)
	ListStatusSubscribers(ctx context.Context) ([]store.StatusSubscriber, error)
	DeleteStatusSubscriber(ctx context.Context, id string) error
	ListDeliverableStatusSubscribers(ctx context.Context) ([]string, error)
}

type statusSubscriberResource struct {
	ID          string     `json:"id"`
	Email       string     `json:"email"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	ConfirmedAt *time.Time `json:"confirmed_at,omitempty"`
}

type statusSubscribersResource struct {
	Enabled     bool                       `json:"enabled"`
	MailReady   bool                       `json:"mail_ready"`
	Confirmed   int                        `json:"confirmed"`
	Pending     int                        `json:"pending"`
	Subscribers []statusSubscriberResource `json:"subscribers"`
}

func (rt *Router) statusSubscribers() statusSubscriberStore {
	// ref: 7191d8e3af87
	s, _ := rt.statusPage.(statusSubscriberStore)
	return s
}

func (rt *Router) statusSubscriptionsSetting(ctx context.Context) bool {
	return rt.runtimeSettings != nil && rt.runtimeSettings.Bool(ctx, runtimesettings.KeyStatusEmailSubscriptions)
}

// statusSubscriptionsOn is true only when the setting is on, mail can be sent and the page is public.
func (rt *Router) statusSubscriptionsOn(ctx context.Context) bool {
	return rt.statusSubscribers() != nil && rt.statusSubscriptionsSetting(ctx) && rt.mailProviderConfigured(ctx)
}

func hashStatusToken(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

func statusPageURL(base, path string) string { return strings.TrimRight(base, "/") + path }

// statusSubscribeForm is spliced into the public page only while subscriptions are on.
func statusSubscribeForm() []byte {
	return []byte(`<form class="subscribe" method="post" action="` + statusSubscribePath + `"><label for="subscribe-email">Get incident emails</label>` +
		`<span hidden><input type="text" name="website" tabindex="-1" autocomplete="off"></span>` +
		`<div class="fields"><input id="subscribe-email" type="email" name="email" required maxlength="254" autocomplete="email" placeholder="you@example.com">` +
		`<button type="submit">Subscribe</button></div></form>`)
}

func (rt *Router) statusPublicGuard(w http.ResponseWriter, r *http.Request) bool {
	if rt.statusPage == nil || rt.statusView == nil {
		http.NotFound(w, r)
		return false
	}
	if rt.statusLimiter != nil {
		if ok, retry := rt.statusLimiter.allow("status-sub|" + clientIP(r)); !ok {
			writeRateLimited(w, retry)
			return false
		}
	}
	if r.Method == http.MethodPost && r.URL.Path == statusSubscribePath {
		if ok, retry := rt.subscribeLimiter().allow("status-subscribe|" + clientIP(r)); !ok {
			writeRateLimited(w, retry)
			return false
		}
	}
	on, err := rt.statusView.Enabled(r.Context())
	if err != nil || !on || !rt.statusSubscriptionsOn(r.Context()) {
		http.NotFound(w, r)
		return false
	}
	return true
}

// handlePublicStatusSubscribe answers the same page for new, pending, confirmed and rejected
// addresses so the form cannot be used to probe the list.
func (rt *Router) handlePublicStatusSubscribe(w http.ResponseWriter, r *http.Request) {
	if !rt.statusPublicGuard(w, r) {
		return
	}
	// Subscribers are mailed incident text, so signing up needs the page password too.
	if _, ok := rt.statusAccess(w, r); !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, statusSubscribeBody)
	if err := r.ParseForm(); err != nil {
		writeUnsubscribePage(w, http.StatusBadRequest, rt.brand.Name, "That request could not be read.", "")
		return
	}
	const done = "If that address can receive mail, a confirmation link is on its way."
	if r.PostForm.Get("website") != "" {
		writeUnsubscribePage(w, http.StatusOK, rt.brand.Name, done, "")
		return
	}
	addr, err := netmail.ParseAddress(strings.TrimSpace(r.PostForm.Get("email")))
	if err != nil || addr.Address != strings.TrimSpace(r.PostForm.Get("email")) || len(addr.Address) > 254 {
		writeUnsubscribePage(w, http.StatusBadRequest, rt.brand.Name, "Enter a valid email address.", "")
		return
	}
	if err := rt.startStatusSubscription(r.Context(), addr.Address); err != nil {
		rt.logger.Warn("api: status subscribe failed", slog.String("error", err.Error()))
	}
	writeUnsubscribePage(w, http.StatusOK, rt.brand.Name, done, "")
}

// subscribeLimiter is the per-client hourly cap on the public subscribe form; the capacity follows the live setting.
func (rt *Router) subscribeLimiter() *apiRateLimiter {
	rt.subscribeLimiterOnce.Do(func() {
		l := newWindowRateLimiter(runtimesettings.ClampLimit(runtimesettings.KeyStatusSubscribePerHour, 0), time.Hour)
		l.source = func() int {
			if rt.runtimeSettings == nil {
				return 0
			}
			return rt.runtimeSettings.Limit(context.Background(), runtimesettings.KeyStatusSubscribePerHour)
		}
		rt.subscribeLimiterVal = l
	})
	return rt.subscribeLimiterVal
}

func (rt *Router) startStatusSubscription(ctx context.Context, addr string) error {
	tok, err := randomToken()
	if err != nil {
		return err
	}
	id, err := randomTokenID()
	if err != nil {
		return err
	}
	hours := 48
	if rt.runtimeSettings != nil {
		hours = rt.runtimeSettings.Limit(ctx, runtimesettings.KeyStatusSubscriberConfirm)
	}
	cooldown := 10
	if rt.runtimeSettings != nil {
		cooldown = rt.runtimeSettings.Limit(ctx, runtimesettings.KeyStatusSubscribeCooldown)
	}
	now := time.Now()
	skip, err := rt.statusSubscribers().UpsertStatusSubscriber(ctx, id, addr, hashStatusToken(tok), now.Add(time.Duration(hours)*time.Hour), now, time.Duration(cooldown)*time.Minute)
	if err != nil || skip {
		return err
	}
	title := rt.statusWebhookPage(ctx, statuspage.DefaultPageID).Title
	if title == "" {
		title = rt.brand.Name
	}
	link := statusPageURL(rt.statusMailBase(ctx), statusConfirmPath) + "?t=" + url.QueryEscape(tok)
	body := "Confirm your subscription to incident emails from " + title + ":\n\n" + link + "\n\nThe link works once and expires in " + strconv.Itoa(hours) + " hours. If you did not ask for this, ignore this message.\n"
	// Sent in the background so new and confirmed addresses answer in the same time.
	bg := context.WithoutCancel(ctx)
	go func() {
		c, cancel := context.WithTimeout(bg, statusConfirmMailTimeout)
		defer cancel()
		if err := email.SendMessage(c, rt.emailSender, email.Message{To: addr, Subject: "Confirm your subscription to " + title, Text: body}); err != nil {
			rt.logger.Warn("api: status subscribe mail failed", slog.String("error", err.Error()))
		}
	}()
	return nil
}

// handlePublicStatusConfirm shows a button on GET so a mail scanner that opens the link cannot confirm for the reader.
func (rt *Router) handlePublicStatusConfirm(w http.ResponseWriter, r *http.Request) {
	if !rt.statusPublicGuard(w, r) {
		return
	}
	tok := r.URL.Query().Get("t")
	if r.Method == http.MethodGet {
		form := `<form method="post" action="` + statusConfirmPath + `?t=` + html.EscapeString(url.QueryEscape(tok)) + `"><button type="submit" style="padding:10px 18px;font-size:15px">Confirm subscription</button></form>`
		writeUnsubscribePage(w, http.StatusOK, rt.brand.Name, "Confirm your subscription to incident emails?", form)
		return
	}
	ok, err := rt.statusSubscribers().ConfirmStatusSubscriber(r.Context(), hashStatusToken(tok), time.Now())
	switch {
	case err != nil:
		writeUnsubscribePage(w, http.StatusInternalServerError, rt.brand.Name, "Something went wrong. Try again later.", "")
	case !ok:
		writeUnsubscribePage(w, http.StatusBadRequest, rt.brand.Name, "This confirmation link is not valid or has expired.", "")
	default:
		writeUnsubscribePage(w, http.StatusOK, rt.brand.Name, "You are subscribed. Every email has a one click unsubscribe link.", "")
	}
}

// notifyStatusSubscribers mails confirmed subscribers when a published incident opens or resolves.
func (rt *Router) notifyStatusSubscribers(ctx context.Context, id string, opened, wasResolved bool) {
	if rt.statusSubscribers() == nil || rt.statusPage == nil || !rt.statusSubscriptionsOn(ctx) {
		return
	}
	if s, err := rt.statusPage.GetStatusPageSettings(ctx); err != nil || !s.Enabled {
		return
	}
	inc, err := rt.statusPage.GetPublicStatusIncident(ctx, id)
	if err != nil || inc.Kind == statuspage.MaintenanceKind || !rt.onDefaultStatusPage(ctx, inc.ComponentIDs) {
		return
	}
	var verb string
	switch {
	case inc.Status == statuspage.StatusResolved:
		if wasResolved {
			return
		}
		verb = "Resolved"
	case opened:
		verb = "New incident"
	default:
		return
	}
	addrs, err := rt.statusSubscribers().ListDeliverableStatusSubscribers(ctx)
	if err != nil {
		rt.logger.Warn("api: status subscribers: list failed", slog.String("error", err.Error()))
		return
	}
	base := rt.statusMailBase(ctx)
	page := statusPageURL(base, statuspage.PagePath)
	subject := verb + ": " + inc.Title
	for i, a := range addrs {
		if ctx.Err() != nil {
			rt.logger.Warn("api: status subscribers: fan-out stopped early", slog.Int("unsent", len(addrs)-i), slog.Int("total", len(addrs)))
			return
		}
		unsub := rt.unsubscribeURLAt(base, a)
		text := subject + "\n\nDetails: " + page + "\n\nUnsubscribe: " + unsub + "\n"
		m := email.Message{To: a, Subject: subject, Text: text,
			Headers: map[string]string{"List-Unsubscribe": "<" + unsub + ">", "List-Unsubscribe-Post": "List-Unsubscribe=One-Click"}}
		if err := email.SendMessage(ctx, rt.emailSender, m); err != nil {
			rt.logger.Warn("api: status subscribers: send failed", slog.String("error", err.Error()))
		}
	}
}

// notifyStatusSubscribersAsync keeps a slow mail server from holding up the incident write.
func (rt *Router) notifyStatusSubscribersAsync(ctx context.Context, id string, opened, wasResolved bool) {
	if rt.statusSubscribers() == nil {
		return
	}
	bg := context.WithoutCancel(ctx)
	go func() {
		c, cancel := context.WithTimeout(bg, statusNotifyTimeout)
		defer cancel()
		rt.notifyStatusSubscribers(c, id, opened, wasResolved)
	}()
}

func (rt *Router) statusSubscribersReady(w http.ResponseWriter) (statusSubscriberStore, bool) {
	if !rt.statusPageReady(w) {
		return nil, false
	}
	s := rt.statusSubscribers()
	if s == nil {
		writeError(w, http.StatusNotImplemented, "status page subscribers are not available on this control plane")
		return nil, false
	}
	return s, true
}

func (rt *Router) handleListStatusSubscribers(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.statusSubscribersReady(w)
	if !ok {
		return
	}
	list, err := s.ListStatusSubscribers(r.Context())
	if err != nil {
		rt.internalError(w, "api: list status subscribers failed", err)
		return
	}
	out := statusSubscribersResource{Enabled: rt.statusSubscriptionsSetting(r.Context()), MailReady: rt.mailProviderConfigured(r.Context()), Subscribers: make([]statusSubscriberResource, 0, len(list))}
	for _, x := range list {
		if x.Status == store.SubscriberConfirmed {
			out.Confirmed++
		} else {
			out.Pending++
		}
		out.Subscribers = append(out.Subscribers, statusSubscriberResource{ID: x.ID, Email: x.Email, Status: x.Status, CreatedAt: x.CreatedAt, ConfirmedAt: x.ConfirmedAt})
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleExportStatusSubscribers(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.statusSubscribersReady(w)
	if !ok {
		return
	}
	list, err := s.ListStatusSubscribers(r.Context())
	if err != nil {
		rt.internalError(w, "api: export status subscribers failed", err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="status-subscribers.csv"`)
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"email", "status", "created_at", "confirmed_at"})
	for _, x := range list {
		confirmed := ""
		if x.ConfirmedAt != nil {
			confirmed = x.ConfirmedAt.Format(time.RFC3339)
		}
		_ = cw.Write([]string{csvSafe(x.Email), x.Status, x.CreatedAt.Format(time.RFC3339), confirmed})
	}
	cw.Flush()
}

func (rt *Router) handleDeleteStatusSubscriber(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.statusSubscribersReady(w)
	if !ok {
		return
	}
	err := s.DeleteStatusSubscriber(r.Context(), r.PathValue("id"))
	switch {
	case errors.Is(err, store.ErrStatusSubscriberNotFound):
		writeError(w, http.StatusNotFound, "subscriber not found")
	case err != nil:
		rt.internalError(w, "api: remove status subscriber failed", err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
