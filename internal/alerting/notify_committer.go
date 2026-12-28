package alerting

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"strings"

	"github.com/glincker/levelrail/internal/email"
	"github.com/glincker/levelrail/internal/store"
)

// CommitterStore is what the pusher mail reads; *store.DB satisfies it.
type CommitterStore interface {
	GetDeployAttempt(ctx context.Context, id string) (*store.DeployAttempt, error)
	ClaimCommitterNotice(ctx context.Context, app, sha, attemptID string) (string, bool, error)
	GetUserByEmail(ctx context.Context, email string) (*store.User, error)
}

// CommitterNotifier mails the pusher of a failed deploy when they have a Levelrail account.
type CommitterNotifier struct {
	Store        CommitterStore
	Sender       email.Sender
	DashboardURL func(context.Context) string
	Logger       *slog.Logger
}

// WithCommitterNotifier mails the pusher of a failed deploy for apps that opted in.
func (d *DeployDispatcher) WithCommitterNotifier(n *CommitterNotifier) *DeployDispatcher {
	// ref: 387395d8b3bb
	d.committer = n
	return d
}

// Notify sends at most one mail per failed attempt. It carries no log or error
// text, since the recipient may not be allowed to read the app's logs.
func (n *CommitterNotifier) Notify(ctx context.Context, ev DeployOutcome) {
	if n == nil || ev.Succeeded || ev.AttemptID == "" || n.Sender == nil {
		return
	}
	warn := func(what string, err error) {
		if n.Logger != nil {
			n.Logger.Warn("alerting: committer notify: "+what, slog.String("app", ev.AppName), slog.String("error", err.Error()))
		}
	}
	attempt, err := n.Store.GetDeployAttempt(ctx, ev.AttemptID)
	if err != nil {
		warn("load attempt", err)
		return
	}
	if attempt.CommitSHA == "" {
		return
	}
	to, ok, err := n.Store.ClaimCommitterNotice(ctx, ev.AppName, attempt.CommitSHA, ev.AttemptID)
	if err != nil {
		warn("claim", err)
		return
	}
	if !ok {
		return
	}
	// An address that is not a Levelrail user is never mailed.
	if u, err := n.Store.GetUserByEmail(ctx, to); err != nil || u == nil {
		return
	}
	body := fmt.Sprintf("Your commit %.12s failed to deploy to %s.\n", attempt.CommitSHA, ev.AppName)
	if n.DashboardURL != nil {
		if base := strings.TrimRight(n.DashboardURL(ctx), "/"); base != "" {
			body += base + "/apps/" + url.PathEscape(ev.AppName) + "/deploys/" + url.PathEscape(ev.AttemptID) + "/logs\n"
		}
	}
	if err := n.Sender.Send(ctx, to, "Deploy failed: "+ev.AppName, body); err != nil {
		warn("send", err)
	}
}
