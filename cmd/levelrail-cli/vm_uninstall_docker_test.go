package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestVMUninstallAndResetDockerContext(t *testing.T) {
	const rm, use = "context rm levelrail", "context use default"
	for _, sub := range []string{"uninstall", "reset"} {
		for _, tc := range []struct {
			name, host, current, env string
			inspectErr               error
			want                     []string
		}{
			{name: "ours, not selected", current: "other", want: []string{rm}},
			{name: "ours, selected", current: "levelrail", want: []string{use, rm}},
			{name: "selected by env", current: "levelrail", env: "levelrail"},
			{name: "points elsewhere", host: "unix:///var/run/docker.sock", current: "levelrail"},
			{name: "another VM", host: "unix:///other/lima/levelrail/sock/docker.sock", current: "levelrail"},
			{name: "no docker CLI", inspectErr: errDockerCLIMissing},
			{name: "no such context", inspectErr: errors.New("exit status 1")},
		} {
			t.Run(sub+" "+tc.name, func(t *testing.T) {
				t.Setenv("DOCKER_CONTEXT", tc.env)
				e, _ := runningVM(t)
				host := tc.host
				if host == "" {
					host = "unix://" + e.dockerSocketPath()
				}
				var changes []string
				e.docker = func(_ context.Context, args ...string) ([]byte, error) {
					switch args[1] {
					case "inspect":
						return []byte("WARNING: noise\n" + host + "\n"), tc.inspectErr
					case "show":
						return []byte(tc.current + "\n"), nil
					}
					changes = append(changes, strings.Join(args, " "))
					return nil, nil
				}
				code, out, errs := runVMCmd(e, nil, sub, "--yes")
				if code != exitOK || !slices.Equal(changes, tc.want) {
					t.Fatalf("code=%d changes=%v err=%q", code, changes, errs)
				}
				if tc.inspectErr != nil && strings.Contains(out+errs, "docker context") {
					t.Fatalf("not silent: %q %q", out, errs)
				}
			})
		}
	}
}
