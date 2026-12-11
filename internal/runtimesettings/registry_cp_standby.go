package runtimesettings

import (
	"context"
	"time"
)

// Keys for the control plane standby copy.
const (
	KeyCPStandbyTarget     = "cp_standby.target"
	KeyCPStandbyInterval   = "cp_standby.interval"
	KeyCPStandbyStaleAfter = "cp_standby.stale_after"
)

// CPStandby is the live configuration of the control plane standby copy.
type CPStandby struct {
	TargetID   string
	Interval   time.Duration
	StaleAfter time.Duration
}

// CPStandby resolves the live standby copy settings.
func (s *Service) CPStandby(ctx context.Context) CPStandby {
	// ref: f7de28cf3b09
	return CPStandby{
		TargetID:   s.String(ctx, KeyCPStandbyTarget),
		Interval:   s.Duration(ctx, KeyCPStandbyInterval),
		StaleAfter: s.Duration(ctx, KeyCPStandbyStaleAfter),
	}
}

func init() {
	Register(Definition{
		Key: KeyCPStandbyTarget, Category: CategoryRetention, Kind: KindString, Default: "",
		Env: "APP_CONTROL_PLANE_STANDBY_TARGET", Apply: ApplyLive,
		Title:       "Standby copy destination",
		Description: "Backup target id that keeps an encrypted standby copy of the control plane database. Empty turns the standby copy off. Copies already written to a previous target are not deleted.",
	})
	Register(Definition{
		Key: KeyCPStandbyInterval, Category: CategoryRetention, Kind: KindDuration, Default: "5m",
		Env: "APP_CONTROL_PLANE_STANDBY_INTERVAL", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, 24*time.Hour),
		Title:       "Standby copy interval",
		Description: "How often the standby copy is brought up to date. An upload happens only when the database changed.",
	})
	Register(Definition{
		Key: KeyCPStandbyStaleAfter, Category: CategoryRetention, Kind: KindDuration, Default: "30m",
		Env: "APP_CONTROL_PLANE_STANDBY_STALE_AFTER", Apply: ApplyLive, CheckValue: durationRangeCheck(2*time.Minute, 168*time.Hour),
		Title:       "Standby copy stale after",
		Description: "The standby copy is reported stale when it was not confirmed current for this long, and never sooner than two intervals.",
	})
}
