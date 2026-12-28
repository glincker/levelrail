package ingress

import (
	"context"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

// WithPreviewNoindex asks search engines to stay away from preview and branch deploy hosts while on returns true.
func WithPreviewNoindex(on func(context.Context) bool) Option {
	// ref: bc7e791d18eb
	return func(c *Controller) { c.previewNoindex = on }
}

// noindexSet holds the preview and branch deploy app ids.
type noindexSet map[string]string

func (c *Controller) noindexPreviewSet(ctx context.Context) (noindexSet, error) {
	st, ok := c.store.(previewGateStore)
	if !ok || c.previewNoindex == nil || !c.previewNoindex(ctx) {
		return nil, nil
	}
	return previewParentApps(ctx, st)
}

func (n noindexSet) hide(svc store.DesiredService, hosts []string, hidden map[string]bool) {
	_, byName := n[svc.Name]
	_, byApp := n[svc.AppID]
	if !byName && !byApp {
		return
	}
	for _, h := range hosts {
		hidden[h] = true
	}
}

// hideStatic marks a static preview's routes; its site is named after the preview app.
func (n noindexSet) hideStatic(site string, routes []ingress.StaticRoute) {
	if _, ok := n[site]; !ok {
		return
	}
	for i := range routes {
		routes[i].Hidden = true
	}
}
