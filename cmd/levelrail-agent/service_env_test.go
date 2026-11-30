package main

import (
	"slices"
	"testing"
)

func TestServiceEnvironmentKeepsAgentSettingsOnly(t *testing.T) {
	abs := func(p string) (string, error) { return "/abs/" + p, nil }
	got := serviceEnvironment([]string{
		"APP_CONTROL_PLANE_ADDR=cp.example:7443",
		"APP_JOIN_TOKEN=secret-join",
		"APP_REENROLL_TOKEN=secret-reenroll",
		"APP_API_TOKEN=secret-api",
		"APP_ADMIN_PASSWORD=secret-admin",
		"APP_AGENT_SECRET_THING=secret",
		"APP_MESH_ENABLED=1",
		"APP_AGENT_IDENTITY_FILE=state/id.json",
		"PATH=/usr/bin",
		"malformed",
	}, abs)
	want := []string{
		"APP_CONTROL_PLANE_ADDR=cp.example:7443",
		"APP_MESH_ENABLED=1",
		"APP_AGENT_IDENTITY_FILE=/abs/state/id.json",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("serviceEnvironment() = %v, want %v", got, want)
	}
	if !hasEnv(got, "APP_CONTROL_PLANE_ADDR") || hasEnv(got, "APP_JOIN_TOKEN") {
		t.Fatalf("hasEnv gave the wrong answer for %v", got)
	}
}
