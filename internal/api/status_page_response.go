package api

import (
	"context"

	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/statuspage"
	"github.com/glincker/levelrail/internal/store"
)

// statusResponsePoints caps the samples drawn per component.
const statusResponsePoints = 120

type statusProbeStore interface {
	ListAppProbeResults(ctx context.Context, app string, limit int) ([]store.ProbeResult, error)
}

// statusResponseCharts returns the chart block for the public page, or nil when
// the operator has not turned it on. Only component display names are published.
func (rt *Router) statusResponseCharts(ctx context.Context, v statuspage.View) []byte {
	// ref: e9e2acf8f181
	ps, ok := rt.statusPage.(statusProbeStore)
	if !ok || rt.runtimeSettings == nil || !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyStatusResponseChart) {
		return nil
	}
	comps, err := rt.statusPage.ListStatusComponents(ctx)
	if err != nil {
		rt.logger.Warn("api: public status: response chart components failed", "error", err.Error())
		return nil
	}
	apps := make(map[string]string, len(comps))
	for _, c := range comps {
		if c.Kind == statuspage.KindApp {
			apps[c.ID] = c.Target
		}
	}
	var series []statuspage.ResponseSeries
	for _, c := range v.Components {
		app := apps[c.ID]
		if app == "" {
			continue
		}
		rows, err := ps.ListAppProbeResults(ctx, app, statusResponsePoints)
		if err != nil {
			rt.logger.Warn("api: public status: response chart history failed", "error", err.Error())
			return nil
		}
		s := statuspage.ResponseSeries{Name: c.Name}
		for _, r := range rows {
			if r.Kind == application.ProbeKindLiveness && r.Outcome == application.ProbePass {
				s.Points = append(s.Points, statuspage.ResponsePoint{At: r.At, LatencyMS: r.LatencyMS})
			}
		}
		series = append(series, s)
	}
	body, err := statuspage.RenderResponseCharts(series)
	if err != nil {
		rt.logger.Warn("api: public status: response chart render failed", "error", err.Error())
		return nil
	}
	return body
}
