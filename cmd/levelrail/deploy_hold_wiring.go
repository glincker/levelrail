package main

import (
	"context"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/reconcile/application"
	ingressreconcile "github.com/glincker/levelrail/internal/reconcile/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// requestHolder applies the live hold settings each time a deploy stops a release.
type requestHolder struct {
	holds    *ingress.DeployHolds
	settings func() *runtimesettings.Service
}

func (h requestHolder) Begin(ctx context.Context, app string) {
	window, limit := h.settings().DeployHold(ctx)
	h.holds.Begin(app, window, limit)
}

func (h requestHolder) Stopped(app string) { h.holds.Stopped(app) }

func requestHolderOption(settings func() *runtimesettings.Service) application.Option {
	return application.WithRequestHolder(requestHolder{holds: ingress.DefaultDeployHolds(), settings: settings})
}

func deployHoldRouteOption(settings func() *runtimesettings.Service) ingressreconcile.Option {
	return ingressreconcile.WithDeployHold(ingress.DefaultDeployHolds(), func(ctx context.Context) bool {
		window, _ := settings().DeployHold(ctx)
		return window > 0
	})
}
