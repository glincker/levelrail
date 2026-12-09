package runtimesettings

import (
	"context"
	"time"
)

// KeySetupTokenTTL is how long an unclaimed first-admin setup token stays valid.
const KeySetupTokenTTL = "setup.token_ttl" //nolint:gosec // setting key name, not a credential

const (
	setupTokenTTLDefault = 24 * time.Hour
	setupTokenTTLFloor   = 15 * time.Minute
	setupTokenTTLCeil    = 30 * 24 * time.Hour
)

func init() {
	// ref: 5a2677d87283
	Register(Definition{
		Key: KeySetupTokenTTL, Category: CategorySecurity, Kind: KindDuration, Default: "24h",
		Apply: ApplyLive, CheckValue: durationRangeCheck(setupTokenTTLFloor, setupTokenTTLCeil),
		Title:       "Setup token lifetime",
		Description: "How long the first-admin setup token works on a server with no account yet, from 15m to 720h. An expired token is replaced on the next restart or with setup-token --rotate.",
	})
}

// SetupTokenTTL returns the live setup token lifetime, clamped to its bounds; a nil service serves the default.
func (s *Service) SetupTokenTTL(ctx context.Context) time.Duration {
	d := s.Duration(ctx, KeySetupTokenTTL)
	if d < setupTokenTTLFloor || d > setupTokenTTLCeil {
		return setupTokenTTLDefault
	}
	return d
}
