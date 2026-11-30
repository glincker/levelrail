//go:build !windows

package main

import (
	"context"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/nodepreflight"
)

// hostDoctorChecks has nothing extra outside Windows; the shared checks cover Linux.
func hostDoctorChecks(context.Context, *docker.Client) []nodepreflight.Check { return nil }
