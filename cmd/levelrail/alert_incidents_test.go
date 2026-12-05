package main

import (
	"log/slog"
	"testing"
)

func TestStartAlertIncidentsInvalidEnvWithoutAlerting(t *testing.T) {
	t.Setenv("APP_INCIDENT_OPEN_MAX", "nope")
	// The old code exited the process here.
	(&bootState{logger: slog.New(slog.DiscardHandler)}).startAlertIncidents()
}
