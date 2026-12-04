package alerting

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"unicode"
)

// PushLink is where a click on a push goes and which earlier push it replaces.
type PushLink struct {
	// URL is a dashboard path on the same origin, never an absolute URL.
	URL string
	// Tag groups pushes of one rule and target; empty keeps the default.
	Tag string
}

type pushLinkKey struct{}

// WithPushLink attaches the link of the push about to be sent.
func WithPushLink(ctx context.Context, l PushLink) context.Context {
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

func alertPushLink(r Rule) PushLink {
	path := "/alerts"
	if app, ok := strings.CutPrefix(r.ResourceID, "service:"); ok && app != "" {
		path = "/apps/" + url.PathEscape(app) + "/alerts"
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
	}
	// A value with spaces is a free text message, not an image reference.
	if ev.Image != "" && !strings.ContainsFunc(ev.Image, unicode.IsSpace) {
		body = ev.Image + ". " + body
	}
	return body
}
