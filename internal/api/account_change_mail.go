package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/mail"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	accountMailWindow = time.Hour
	accountMailSends  = 4 // change mails in flight at once
)

// accountMailState counts change mails per person and kind, and bounds the sends. Zero value works.
type accountMailState struct {
	mu    sync.Mutex
	sent  map[string][]time.Time
	slots chan struct{}
}

// take counts one mail. send is false once the limit and its one summary are spent, summary marks that last mail.
func (s *accountMailState) take(key string, limit int, now time.Time) (send, summary bool, slots chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sent == nil {
		s.sent = map[string][]time.Time{}
		s.slots = make(chan struct{}, accountMailSends)
	}
	recent := recentWithin(s.sent[key], now, accountMailWindow)
	if len(recent) > limit {
		s.sent[key] = recent
		return false, false, s.slots
	}
	s.sent[key] = append(recent, now)
	return true, len(recent) == limit, s.slots
}

func (rt *Router) accountMailLimit(ctx context.Context) int {
	svc := rt.runtimeSettings
	if svc == nil {
		svc = runtimesettings.New(nil, func(string) (string, bool) { return "", false })
	}
	return svc.Int(ctx, runtimesettings.KeyAuthAccountMailHourlyLimit)
}

var accountChangeMails = map[string]string{ //nolint:gosec // mail subjects, no credentials
	accountEventTokenCreated:     "A new API token was created",
	accountEventPasskeyAdded:     "A new passkey was added",
	accountEventPasskeyRemoved:   "A passkey was removed",
	accountEventPasswordChanged:  "Your password was changed",
	accountEvent2FADisabled:      "Two-factor authentication was turned off",
	accountEvent2FAResetByAdmin:  "Two-factor authentication was turned off by an administrator",
	accountEventProviderLinked:   "A sign-in provider was linked",
	accountEventProviderUnlinked: "A sign-in provider was unlinked",
}

// mailOwnAccountChange is mailAccountChange for a change the owner's own request made,
// so the mail can name the browser and address it came from.
func (rt *Router) mailOwnAccountChange(r *http.Request, userID, action string) {
	// Both are built from fixed words and a parsed address, never raw request text.
	rt.sendAccountChange(r.Context(), userID, action, "\nBrowser: "+browserLabel(r.UserAgent())+"\nAddress: "+clientIP(r))
}

// mailAccountChange tells the owner about a change to how they sign in. No secret or token
// name goes in the mail, and a send failure never fails the request.
func (rt *Router) mailAccountChange(ctx context.Context, userID, action string) {
	rt.sendAccountChange(ctx, userID, action, "")
}

func (rt *Router) sendAccountChange(ctx context.Context, userID, action, origin string) {
	// ref: 7c516b292a04
	what, ok := accountChangeMails[action]
	if !ok || rt.emailSender == nil {
		return
	}
	origin = "\n\nTime: " + time.Now().UTC().Format("2006-01-02 15:04 UTC") + origin
	ctx = context.WithoutCancel(ctx)
	send, summary, slots := rt.accountMail.take(userID+" "+action, rt.accountMailLimit(ctx), time.Now())
	if !send {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(ctx, libMailTimeout)
		defer cancel()
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-ctx.Done():
			rt.logger.Warn("api: account change email dropped, sends are busy", slog.String("action", action))
			return
		}
		user, err := rt.auth.GetUserByID(ctx, userID)
		if err != nil || user == nil {
			return
		}
		if _, err := mail.ParseAddress(user.Email); err != nil {
			return
		}
		body := what + " on your " + rt.brand.Name + " account. If this was not you, review your sign-in methods and change your password." + origin
		if summary {
			body += "\n\nThis has happened several times within an hour, so further notices of this kind are paused for up to an hour. Check your account activity."
		}
		if err := rt.emailSender.Send(ctx, user.Email, rt.brand.Name+": "+what, body); err != nil {
			rt.logger.Warn("api: account change email failed", slog.String("action", action), slog.String("error", err.Error()))
		}
	}()
}
