package main

import (
	"context"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// setHelperRemoveTimeout makes a saved change apply to the next helper removal.
func setHelperRemoveTimeout(settings func() *runtimesettings.Service) {
	// ref: b6aecdc6479b
	docker.SetHelperRemoveTimeout(func() time.Duration {
		return time.Duration(settings().Limit(context.Background(), runtimesettings.KeyDockerHelperRemoveTimeout)) * time.Second
	})
}
