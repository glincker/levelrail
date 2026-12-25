package main

import (
	"context"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/telemetry"
)

// secretLeakDetector wires secret detection on the app log path to the store, the inbox and live settings.
func (s *bootState) secretLeakDetector() *telemetry.LeakDetector {
	// ref: cfa47dcac165
	rs := func() *runtimesettings.Service { return s.apiRouter.RuntimeSettings() }
	recorder := api.NewSecretLeakRecorder(s.db, s.alertingDB, func(ctx context.Context) time.Duration {
		return rs().Duration(ctx, runtimesettings.KeySecretLeakWindow)
	}, s.logger)
	detector := telemetry.NewLeakDetector(recorder, func(ctx context.Context) telemetry.LeakConfig {
		v := rs()
		return telemetry.LeakConfig{
			Alerts:     v.Bool(ctx, runtimesettings.KeySecretLeakAlerts),
			Shapes:     v.Bool(ctx, runtimesettings.KeySecretLeakShapes),
			ScanBytes:  v.Limit(ctx, runtimesettings.KeySecretLeakScanBytes),
			MaxPending: v.Limit(ctx, runtimesettings.KeySecretLeakMaxPending),
			PerApp:     v.Limit(ctx, runtimesettings.KeySecretLeakPerApp),
			FlushEvery: v.Duration(ctx, runtimesettings.KeySecretLeakFlushEvery),
		}
	}, s.logger)
	s.apiRouter.SetSecretLeakChecker(detector)
	return detector
}
