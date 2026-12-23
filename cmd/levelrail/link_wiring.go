package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/link"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// linkRole shows the supervised link process to the link package, which does not know the engine.
type linkRole struct{ *core.LinkSupervisor }

func (r linkRole) SetBackend(b link.Backend) { r.LinkSupervisor.SetBackend(b) }

func (r linkRole) Health() (bool, string) {
	switch r.Status().State {
	case core.StateReady, core.StateIdle, core.StateStarting, core.StateRestarting:
		return true, ""
	case core.StateDisabled, core.StateAbsent:
		return false, "the decision engine is off or not installed"
	case core.StateUpdateNeeded, core.StateIncompatible:
		return false, "the decision engine must be updated"
	case core.StateNotIsolated:
		return false, "the link process cannot be isolated on this server, see the server log"
	case core.StateUnsupported:
		return false, "linking is not supported on this platform"
	}
	return false, "the decision engine could not be verified"
}

// startLinking connects stored links to the link process. While the setting is off a tick only reads the setting.
func startLinking(ctx context.Context, logger *slog.Logger, db *store.DB, sm *secrets.Manager, rs *runtimesettings.Service, install func(*link.Connector)) {
	// ref: 524409f866e3
	svc := &link.Service{DB: db, Limits: link.LoadLimits(os.Getenv), Logger: logger}
	// A nil manager must stay a nil interface, which makes pairing unavailable.
	if sm != nil {
		svc.Sealer = sm
	}
	name, err := os.Hostname()
	if err != nil {
		name = ""
	}
	conn := &link.Connector{
		Service: svc, Role: linkRole{core.LinkRole()}, LocalName: name,
		Enabled: func(ctx context.Context) (bool, error) {
			v, err := rs.StringChecked(ctx, runtimesettings.KeyLinkingEnabled)
			if err != nil || v != "true" {
				return false, err
			}
			// The emergency lock stops the link process as well, so no connection survives it.
			lock, err := db.EmergencyLockState(ctx)
			return err == nil && !lock.Locked, err
		},
	}
	conn.Attach()
	install(conn)
	footprint.ScheduleNow(ctx, "server links", liveSettingsEvery, logger, conn.Tick)
}
