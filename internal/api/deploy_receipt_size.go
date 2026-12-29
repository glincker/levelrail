package api

import (
	"context"

	"github.com/glincker/levelrail/internal/deployreceipt"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type deployImageSizeStore interface {
	DeployImageSizes(ctx context.Context, id string) (store.DeployImageSizes, error)
}

// receiptImageSize is always non-nil; on an error it says unknown.
func (rt *Router) receiptImageSize(ctx context.Context, id string) (*deployreceipt.ImageSize, error) {
	// ref: 260cec7d4af1
	var sizes store.DeployImageSizes
	var err error
	if s, ok := rt.deployAttempts.(deployImageSizeStore); ok {
		sizes, err = s.DeployImageSizes(ctx, id)
	}
	if err != nil {
		sizes = store.DeployImageSizes{}
	}
	pct := rt.runtimeSettings.Limit(ctx, runtimesettings.KeyImageGrowthWarnPercent)
	return deployreceipt.CompareImageSize(sizes.Bytes, sizes.PreviousBytes, sizes.PreviousDeployID, pct), err
}
