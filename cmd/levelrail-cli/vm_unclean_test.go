package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type uncleanRunner struct {
	after string
	calls []string
}

func (r *uncleanRunner) Run(_ context.Context, args ...string) ([]byte, error) {
	r.calls = append(r.calls, strings.Join(args, " "))
	if args[0] == "list" {
		return []byte(`{"name":"levelrail","status":"` + r.after + `"}`), nil
	}
	return nil, nil
}

func (r *uncleanRunner) Interactive(context.Context, ...string) error { return nil }

func TestRecoverUnclean(t *testing.T) {
	tests := []struct {
		name, pidFile, cmd, after, wantErr string
		listErr                            error
		stops                              bool
	}{
		{name: "leftover file", pidFile: "4242", after: "Stopped", stops: true},
		{name: "empty file", pidFile: "", after: "Stopped", stops: true},
		{name: "reused number", pidFile: "4242", cmd: "/usr/sbin/cupsd -l", after: "Stopped", stops: true},
		{name: "live helper", pidFile: "4242", cmd: "limactl hostagent --pidfile DIR/ha.pid levelrail", wantErr: "still running"},
		{name: "unclear owner", pidFile: "4242", cmd: "limactl hostagent other", wantErr: "cannot tell"},
		{name: "no process list", pidFile: "4242", listErr: errors.New("boom"), wantErr: "nothing was changed"},
		{name: "still broken", pidFile: "4242", after: vmStatusBroken, stops: true, wantErr: "still broken"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &uncleanRunner{after: tt.after}
			e := &vmEnv{runner: r, limaHome: t.TempDir()}
			pid := filepath.Join(e.instanceDir(), "ha.pid")
			if err := errors.Join(os.MkdirAll(e.instanceDir(), 0o700), os.WriteFile(pid, []byte(tt.pidFile), 0o600)); err != nil {
				t.Fatal(err)
			}
			e.processes = func(context.Context) (map[int]string, error) {
				procs := map[int]string{}
				if tt.cmd != "" {
					procs[4242] = strings.ReplaceAll(tt.cmd, "DIR", e.instanceDir())
				}
				return procs, tt.listErr
			}
			_, err := e.recoverUnclean(context.Background(), &vmInfo{Status: vmStatusBroken}, &bytes.Buffer{})
			if (err == nil) != (tt.wantErr == "") || (err != nil && !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			stopped := len(r.calls) > 0 && r.calls[0] == "stop --force levelrail"
			_, statErr := os.Stat(pid)
			if stopped != tt.stops || errors.Is(statErr, os.ErrNotExist) != tt.stops {
				t.Fatalf("calls %v, pid file err %v", r.calls, statErr)
			}
		})
	}
}

func TestParseProcesses(t *testing.T) {
	got := parseProcesses("    1 /sbin/launchd\n  42 /a b/limactl hostagent\n\n")
	if len(got) != 2 || got[42] != "/a b/limactl hostagent" {
		t.Fatalf("%v", got)
	}
}
