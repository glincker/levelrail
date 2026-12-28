package alerting

import (
	"context"
	"log/slog"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// appContextMaxLinks keeps an alert short; the app page lists the rest.
const appContextMaxLinks = 3

// AppContextSource reads who owns an app and where its links point.
type AppContextSource interface {
	GetResourceNotes(ctx context.Context, kind, name string) (store.ResourceNotes, error)
	ListAppLinks(ctx context.Context, app string) ([]store.AppLink, error)
}

// SetAppContext adds the app's owner and links to its firing alerts.
func (e *Engine) SetAppContext(src AppContextSource) { e.appContext = src }

func (e *Engine) attachAppContext(ctx context.Context, ev *Event) {
	// ref: 1b29870dcdd1
	if e.appContext == nil || ev.Resolved {
		return
	}
	app, ok := strings.CutPrefix(ev.Rule.target(), "service:")
	if !ok || app == "" {
		return
	}
	n, err := e.appContext.GetResourceNotes(ctx, store.LabelKindApp, app)
	if err != nil {
		slog.WarnContext(ctx, "alerting: read app owner", slog.String("app", app), slog.Any("err", err))
	}
	ev.Owner = n.Owner
	links, err := e.appContext.ListAppLinks(ctx, app)
	if err != nil {
		slog.WarnContext(ctx, "alerting: read app links", slog.String("app", app), slog.Any("err", err))
		return
	}
	for _, l := range links[:min(len(links), appContextMaxLinks)] {
		ev.AppLinks = append(ev.AppLinks, l.Label+": "+l.URL)
	}
}

// appContextSuffix names who to ask and where to look; it stays off resolved messages.
func appContextSuffix(ev Event) string {
	if ev.Resolved {
		return ""
	}
	var b strings.Builder
	if ev.Owner != "" {
		b.WriteString("\nOwner: " + neutralizeNotice(ev.Rule.NotifyKind, ev.Owner))
	}
	for _, l := range ev.AppLinks {
		b.WriteString("\n" + neutralizeNotice(ev.Rule.NotifyKind, l))
	}
	return b.String()
}
