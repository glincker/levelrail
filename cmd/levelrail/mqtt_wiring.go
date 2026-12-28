package main

import (
	"context"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// startMQTT starts the state publisher only once MQTT is switched on and has a broker.
func startMQTT(ctx context.Context, router *api.Router) {
	// ref: 111c4787eee7
	every := func() time.Duration {
		return router.RuntimeSettings().Duration(ctx, runtimesettings.KeyMQTTInterval)
	}
	startWhenConfiguredLive(ctx, every, router.MQTTNeeded, func() { go router.RunMQTT(ctx) })
}
