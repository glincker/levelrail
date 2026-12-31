package main

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/glincker/levelrail/internal/localbuild"
	"github.com/glincker/levelrail/internal/localmode"
)

// missingHelpers is one line per Docker sign-in helper that is configured but not installed.
func missingHelpers(lookupEnv func(string) (string, bool)) []string {
	// ref: b92225051fca
	helpers, err := localmode.MissingCredentialHelpers(lookupEnv, os.ReadFile, exec.LookPath)
	if err != nil {
		return []string{err.Error()}
	}
	return helpers
}

// localEngineChecks reports only problems, so a working setup sees nothing new.
func localEngineChecks(ctx context.Context, lookupEnv func(string) (string, bool)) []doctorCheckResource {
	var out []doctorCheckResource
	warn := func(code, name, message, fix string) {
		out = append(out, doctorCheckResource{Code: code, Name: name, Group: localDoctorGroupHost, Status: "warn", Message: message, Fix: fix})
	}
	if bin, err := dockerCLI(); err == nil && !localbuild.HasBuildx(ctx, bin) {
		warn("docker_buildx", "Local builds", "deploy --build-local needs the buildx plugin", localbuild.BuildxHelp)
	}
	if helpers := missingHelpers(lookupEnv); len(helpers) > 0 {
		warn("docker_credential_helper", "Docker sign-in", "image downloads can fail", strings.Join(helpers, " "))
	}
	if sock, err := localmode.DetectDocker(localmode.RealDockerEnv(runtime.GOOS)); err == nil {
		if small := engineSizeWarning(ctx, sock, lookupEnv); small != "" {
			warn("engine_size", "Engine size", strings.TrimPrefix(small, "warning: "), "")
		}
	}
	if gone := loginItemBroken(); gone != "" {
		warn("vm_autostart_broken", "Start at login", "the VM will not start at login", autostartBrokenLine(gone))
	}
	return out
}
