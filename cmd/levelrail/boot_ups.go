package main

import (
	"context"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/startorder"
	"github.com/glincker/levelrail/internal/ups"
)

// upsWorkloads stops and starts through the API router and observes through the start-after resolver.
type upsWorkloads struct {
	router   *api.Router
	resolver application.StartAfterResolver
}

func (w upsWorkloads) SetSuspended(ctx context.Context, ref startorder.Ref, suspended bool) error {
	// ref: cc8706a96c9e
	return w.router.SetWorkloadSuspended(ctx, ref, suspended)
}

func (w upsWorkloads) Running(ctx context.Context, ref startorder.Ref) (bool, error) {
	return w.resolver.Running(ctx, ref)
}

func (w upsWorkloads) Ready(ctx context.Context, ref startorder.Ref) (bool, error) {
	pending, err := w.resolver.Pending(ctx, []startorder.Ref{ref})
	return len(pending) == 0, err
}

// startUPS runs the UPS monitor; it does nothing until ups.enabled is on.
func startUPS(ctx context.Context, router *api.Router, deps dynamicSourceDeps) {
	monitor := &ups.Monitor{
		Settings: router.RuntimeSettings(),
		Password: router.UPSPassword,
		Stopper: &ups.Stopper{
			Store:     deps.db,
			Workloads: upsWorkloads{router: router, resolver: startAfterResolver(deps)},
		},
		Logger: deps.logger,
	}
	router.SetUPS(monitor)
	go monitor.Run(ctx)
}
