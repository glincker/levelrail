package runtimesettings

import (
	"context"
	"time"
)

// KeyPairingMaxTTL caps how long any pairing credential stays redeemable.
const KeyPairingMaxTTL = "pairing.max_ttl"

const (
	pairingMaxTTLDefault = 15 * time.Minute
	pairingMaxTTLFloor   = 5 * time.Minute
	pairingMaxTTLCeil    = 60 * time.Minute
)

func init() {
	// ref: 33a29f9d6627
	Register(Definition{
		Key: KeyPairingMaxTTL, Category: CategorySecurity, Kind: KindDuration, Default: "15m",
		Apply: ApplyLive, CheckValue: durationRangeCheck(pairingMaxTTLFloor, pairingMaxTTLCeil),
		Title:       "Pairing code lifetime cap",
		Description: "Longest a CLI, mobile or node enrollment code stays redeemable, from 5m to 60m. Codes are single use. Applies to codes minted after the change; earlier ones keep their own expiry. Cloud and SSH provisioning join tokens are exempt because the install runs unattended.",
	})
}

// PairingMaxTTL returns the live pairing lifetime cap, clamped to its bounds; a nil service serves the default.
func (s *Service) PairingMaxTTL(ctx context.Context) time.Duration {
	d := s.Duration(ctx, KeyPairingMaxTTL)
	if d < pairingMaxTTLFloor || d > pairingMaxTTLCeil {
		return pairingMaxTTLDefault
	}
	return d
}
