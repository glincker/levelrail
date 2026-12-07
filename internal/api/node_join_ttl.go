package api

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// Join token lifetime settings, in minutes. The constants are only the seed defaults.
const (
	KeyNodesJoinTokenTTLMinutes     = "nodes.join_token_ttl_minutes"
	KeyNodesJoinTokenLongTTLMinutes = "nodes.join_token_long_ttl_minutes"

	minJoinTTLMinutes = 1
	maxJoinTTLMinutes = 1440
)

func joinTTLMinutesCheck(v string) error {
	n, err := strconv.Atoi(v)
	if err != nil || n < minJoinTTLMinutes || n > maxJoinTTLMinutes {
		return fmt.Errorf("must be a whole number of minutes from %d to %d", minJoinTTLMinutes, maxJoinTTLMinutes)
	}
	return nil
}

// longJoinTTLMinutesCheck keeps the provision token alive past the provision timeout.
func longJoinTTLMinutesCheck(v string) error {
	if err := joinTTLMinutesCheck(v); err != nil {
		return err
	}
	if n, _ := strconv.Atoi(v); time.Duration(n)*time.Minute <= defaultNodeProvisionTimeout {
		return fmt.Errorf("must be longer than the %d minute provision timeout", int(defaultNodeProvisionTimeout/time.Minute))
	}
	return nil
}

func init() {
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyNodesJoinTokenTTLMinutes, Category: runtimesettings.CategoryDeploys, Kind: runtimesettings.KindInt,
		Default: strconv.Itoa(int(nodeJoinTokenTTL / time.Minute)), Env: "APP_NODE_JOIN_TOKEN_TTL_MINUTES", Apply: runtimesettings.ApplyLive,
		CheckValue:  joinTTLMinutesCheck,
		Title:       "Join token lifetime",
		Description: "Minutes a node join or re-enrollment token stays redeemable, from 1 to 1440. Applies to tokens minted after the change.",
	})
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyNodesJoinTokenLongTTLMinutes, Category: runtimesettings.CategoryDeploys, Kind: runtimesettings.KindInt,
		Default: strconv.Itoa(int(nodeProvisionJoinTokenTTL / time.Minute)), Env: "APP_NODE_JOIN_TOKEN_LONG_TTL_MINUTES", Apply: runtimesettings.ApplyLive,
		CheckValue:  longJoinTTLMinutesCheck,
		Title:       "Provisioned node join token lifetime",
		Description: "Minutes the join token minted for a cloud provision stays redeemable, from 1 to 1440. Keep it longer than the provision timeout. Applies to tokens minted after the change.",
	})
}

// joinTokenTTLFor reads the live lifetime; long is the cloud provision token.
func (rt *Router) joinTokenTTLFor(ctx context.Context, long bool) time.Duration {
	ttl := rt.configuredJoinTokenTTL(ctx, long)
	if long {
		// The provision token must outlive the provision timeout, and no operator handles it.
		return ttl
	}
	// Tokens already issued keep their own expiry; only new ones are capped.
	return min(ttl, rt.pairingMaxTTL(ctx))
}

func (rt *Router) configuredJoinTokenTTL(ctx context.Context, long bool) time.Duration {
	if rt.runtimeSettings == nil {
		if long {
			return nodeProvisionJoinTokenTTL
		}
		return rt.effectiveJoinTokenTTL()
	}
	key, def := KeyNodesJoinTokenTTLMinutes, nodeJoinTokenTTL
	if long {
		key, def = KeyNodesJoinTokenLongTTLMinutes, nodeProvisionJoinTokenTTL
	}
	d := time.Duration(rt.runtimeSettings.Int(ctx, key)) * time.Minute
	if d < time.Duration(minJoinTTLMinutes)*time.Minute || d > time.Duration(maxJoinTTLMinutes)*time.Minute {
		return def
	}
	// The startup option only seeds the value while nothing is saved.
	if !long && rt.runtimeSettings.Source(ctx, key) == runtimesettings.SourceDefault && rt.joinTokenTTL > 0 {
		return rt.joinTokenTTL
	}
	return d
}
