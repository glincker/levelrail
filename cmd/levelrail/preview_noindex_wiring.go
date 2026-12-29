package main

import (
	"context"

	ingressreconcile "github.com/glincker/levelrail/internal/reconcile/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

func previewNoindexOption(settings func() *runtimesettings.Service) ingressreconcile.Option {
	// ref: 6dd992e66fa6
	return ingressreconcile.WithPreviewNoindex(func(ctx context.Context) bool {
		return settings().Bool(ctx, runtimesettings.KeyPreviewNoindex)
	})
}
