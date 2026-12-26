package runtimesettings

import (
	"context"
	"time"
)

const keyAssetWarrantyLead = "assets.warranty_warning_lead"

func init() {
	// ref: a71e4268d5cd
	Register(Definition{
		Key: keyAssetWarrantyLead, Category: CategoryObservability, Kind: KindDuration, Default: "720h",
		Env: "APP_ATTENTION_WARRANTY_LEAD", Apply: ApplyLive, CheckValue: durationRangeCheck(24*time.Hour, 8760*time.Hour),
		Title:       "Asset records: warranty warning lead",
		Description: "How long before a warranty ends it is listed on Status, from 24h to 8760h.",
	})
}

// AssetWarrantyLead is how early an ending warranty is raised.
func (s *Service) AssetWarrantyLead(ctx context.Context) time.Duration {
	return s.Duration(ctx, keyAssetWarrantyLead)
}
