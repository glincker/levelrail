package main

import (
	"context"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// liveLogReadLimits reads the engine log read limits on every call, so a change applies without a restart.
func liveLogReadLimits(settings func() *runtimesettings.Service) func() docker.LogReadLimits {
	// ref: 88674fa724d4
	return func() docker.LogReadLimits {
		c, rs := context.Background(), settings()
		secs := func(k string) time.Duration { return time.Duration(rs.Limit(c, k)) * time.Second }
		return docker.LogReadLimits{Idle: secs(runtimesettings.KeyDockerLogReadIdle), Max: secs(runtimesettings.KeyDockerLogReadMax)}
	}
}
