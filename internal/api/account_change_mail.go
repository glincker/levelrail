package api

import (
	"context"
	"log/slog"
	"net/mail"
)

var accountChangeMails = map[string]string{ //nolint:gosec // mail subjects, no credentials
	accountEventTokenCreated:     "A new API token was created",
	accountEventPasskeyAdded:     "A new passkey was added",
	accountEventProviderLinked:   "A sign-in provider was linked",
	accountEventProviderUnlinked: "A sign-in provider was unlinked",
}

// mailAccountChange tells the owner about a change to how they sign in. No secret or token
// name goes in the mail, and a send failure never fails the request.
func (rt *Router) mailAccountChange(ctx context.Context, userID, action string) {
	// ref: 7c516b292a04
	what, ok := accountChangeMails[action]
	if !ok || rt.emailSender == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	go func() {
		ctx, cancel := context.WithTimeout(ctx, libMailTimeout)
		defer cancel()
		user, err := rt.auth.GetUserByID(ctx, userID)
		if err != nil || user == nil {
			return
		}
		if _, err := mail.ParseAddress(user.Email); err != nil {
			return
		}
		body := what + " on your " + rt.brand.Name + " account. If this was not you, review your sign-in methods and change your password."
		if err := rt.emailSender.Send(ctx, user.Email, rt.brand.Name+": "+what, body); err != nil {
			rt.logger.Warn("api: account change email failed", slog.String("action", action), slog.String("error", err.Error()))
		}
	}()
}
