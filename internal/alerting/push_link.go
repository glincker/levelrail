package alerting

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"unicode"

	"github.com/glincker/levelrail/internal/store"
)

// PushLink is where a click on a push goes and which earlier push it replaces.
type PushLink struct {
	// URL is a dashboard path on the same origin, never an absolute URL.
	URL string
	// Tag groups pushes of one rule and target; empty keeps the default.
	Tag string
	// AckURL opens a confirm step in the dashboard; empty hides the action.
	AckURL string
	// ApproveURL and RejectURL open a confirm step; neither decides anything.
	ApproveURL string
	RejectURL  string
}

type pushLinkKey struct{}

// WithPushLink attaches the link of the push about to be sent.
func WithPushLink(ctx context.Context, l PushLink) context.Context {
	// ref: 90040ffc2a19
	return context.WithValue(ctx, pushLinkKey{}, l)
}

// PushLinkFrom returns the link set on ctx, or the zero value.
func PushLinkFrom(ctx context.Context) PushLink {
	l, _ := ctx.Value(pushLinkKey{}).(PushLink)
	return l
}

// pushTag hashes the parts, so the tag has a bounded size and carries no names.
func pushTag(prefix string, parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return prefix + "-" + hex.EncodeToString(sum[:8])
}

type pushAppKey struct{}

// withPushApp overrides the app an alert push links to; empty means no app page.
func withPushApp(ctx context.Context, app string) context.Context {
	return context.WithValue(ctx, pushAppKey{}, app)
}

type serviceSetSource interface {
	GetServiceSetMembership(ctx context.Context, name string) (store.ServiceSetMembership, error)
}

// resolvePushApp maps a service resource to the app page: a child instance belongs to its
// parent, and a name with no service has no page.
func resolvePushApp(ctx context.Context, src AppDomainSource, resourceID string) context.Context {
	name, ok := strings.CutPrefix(resourceID, "service:")
	if !ok || name == "" || src == nil {
		return ctx
	}
	if _, err := src.GetDesiredService(ctx, name); err != nil {
		return withPushApp(ctx, "")
	}
	if s, ok := src.(serviceSetSource); ok {
		m, err := s.GetServiceSetMembership(ctx, name)
		if err != nil {
			return withPushApp(ctx, "")
		}
		if m.IsChild() {
			return withPushApp(ctx, m.ParentService)
		}
	}
	return ctx
}

func alertPushLink(ctx context.Context, r Rule) PushLink {
	path := "/alerts"
	if app, ok := strings.CutPrefix(r.subjectResource(), "service:"); ok {
		if resolved, set := ctx.Value(pushAppKey{}).(string); set {
			app = resolved
		}
		if app != "" {
			path = "/apps/" + url.PathEscape(app) + "/alerts"
		}
	}
	return PushLink{URL: path, Tag: pushTag("alert", r.ID, r.ResourceID)}
}

func deployPushLink(t DeployTarget, ev DeployOutcome) PushLink {
	path := "/apps/" + url.PathEscape(ev.AppName) + "/deploys"
	if ev.AttemptID != "" {
		path += "/" + url.PathEscape(ev.AttemptID) + "/logs"
	}
	return PushLink{URL: path, Tag: pushTag("deploy", t.ID, t.ChannelID, ev.AppName)}
}

// approvalPushLink carries only the approval id: deciding still needs a signed in, authorized user.
func approvalPushLink(approvalID string) PushLink {
	path := "/approvals?approval=" + url.QueryEscape(approvalID)
	return PushLink{
		URL: path, Tag: pushTag("approval", approvalID),
		ApproveURL: path + "&decide=approve", RejectURL: path + "&decide=reject",
	}
}

// withAck adds the acknowledge deep link of a firing rule; opening it writes nothing.
func withAck(l PushLink, ev Event) PushLink {
	if !ev.Resolved && ev.Rule.ID != "" {
		l.AckURL = l.URL + "?ack=" + url.QueryEscape(ev.Rule.ID)
	}
	return l
}

// alertPushBody is built from rule facts only: log lines, notices and templates may hold secrets.
func alertPushBody(ev Event) string {
	body := fmt.Sprintf("%s on %s", ev.Rule.Kind, ev.Rule.ResourceID)
	if ev.Headline == "" && ev.Rule.LastValue != nil {
		body += fmt.Sprintf(", value=%v", *ev.Rule.LastValue)
	}
	if n := len(ev.GroupNotices); n > 0 {
		body += fmt.Sprintf(" (%d alerts grouped)", n)
	}
	return body
}

// deployPushBody leaves out the error and log tail; the linked page shows them after sign in.
func deployPushBody(ev DeployOutcome) string {
	body := "Open to see the deploy."
	if !ev.Succeeded {
		body = "Open to see why it failed."
		if ev.AISummary != "" {
			body = ev.AISummary
		}
	}
	// A value with spaces is a free text message, not an image reference.
	if ev.Image != "" && !strings.ContainsFunc(ev.Image, unicode.IsSpace) {
		body = ev.Image + ". " + body
	}
	return body
}
