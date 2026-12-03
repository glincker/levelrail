package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/vmruntime"
)

// shortHome keeps the socket path under the unix limit, which long test temp folders exceed.
func shortHome(t *testing.T, e *vmEnv) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "lr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	e.limaHome = dir
}

// dockerVM is a started VM with host Docker access on.
func dockerVM(t *testing.T) (*vmEnv, *fakeLima, *int) {
	t.Helper()
	e, f := testVM(t)
	shortHome(t, e)
	watches := 0
	e.startWatch = func() error { watches++; return nil }
	if code, _, errs := runVMCmd(e, nil, "init", "--no-start"); code != exitOK {
		t.Fatal(errs)
	}
	if code, out, errs := runVMCmd(e, nil, "set", "docker-socket", "on"); code != exitOK || !strings.Contains(out, "ISOLATION IS REDUCED") {
		t.Fatalf("set: %d %s %s", code, out, errs)
	}
	if code, out, errs := runVMCmd(e, nil, "start", "--control-plane-bin", "/bin/x"); code != exitOK || !strings.Contains(out, "isolation reduced") {
		t.Fatalf("start: %d %s %s", code, out, errs)
	}
	return e, f, &watches
}

func dockerStatusOf(t *testing.T, e *vmEnv) vmStatusReport {
	t.Helper()
	_, out, errs := runVMCmd(e, nil, "status", "--json")
	var r vmStatusReport
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err, out, errs)
	}
	return r
}

func TestVMDockerSocketOffByDefault(t *testing.T) {
	e, f := testVM(t)
	watched := false
	e.startWatch = func() error { watched = true; return nil }
	bin := filepath.Join(t.TempDir(), "levelrail-linux")
	_ = os.WriteFile(bin, []byte("x"), 0o600)
	if code, _, errs := runVMCmd(e, nil, "init", "--control-plane-bin", bin); code != exitOK {
		t.Fatal(errs)
	}
	raw, _ := os.ReadFile(filepath.Join(e.dataDir, "levelrail.yaml"))
	if watched || strings.Contains(string(raw), "hostSocket") || !strings.Contains(string(raw), "plain: true") {
		t.Fatalf("socket must be off: watched=%v", watched)
	}
	if r := dockerStatusOf(t, e); r.DockerSocket.Enabled || r.DockerSocket.Active || strings.Contains(strings.Join(r.Notes, " "), "isolation reduced") {
		t.Fatalf("status %+v", r.DockerSocket)
	}
	if code, _, _ := runVMCmd(e, nil, "docker-context"); code == exitOK {
		t.Fatal("docker-context needs the setting")
	}
	f.recheck = "fail"
	if code, out, _ := runVMCmd(e, nil, "recheck"); code != exitOK || !strings.Contains(out, "not active") || f.did("stop") {
		t.Fatalf("recheck while off: %d %s", code, out)
	}
	for _, bad := range [][]string{{"set", "docker-socket", "maybe"}, {"set", "isolation-recheck", "5"}} {
		if code, _, _ := runVMCmd(e, nil, bad...); code == exitOK {
			t.Errorf("%v must fail", bad)
		}
	}
}

func TestVMDockerSocketStartStatusAndContext(t *testing.T) {
	e, f, watches := dockerVM(t)
	if *watches != 1 {
		t.Fatalf("watcher started %d times", *watches)
	}
	if fi, err := os.Stat(filepath.Dir(e.dockerSocketPath())); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("socket folder: %v %v", fi, err)
	}
	r := dockerStatusOf(t, e)
	if !r.DockerSocket.Enabled || !r.DockerSocket.Active || r.DockerSocket.HostPath != e.dockerSocketPath() || r.DockerSocket.RecheckSec != 300 || r.DockerSocket.Stale || !strings.Contains(strings.Join(r.Notes, " "), "isolation reduced") {
		t.Fatalf("status %+v %v", r.DockerSocket, r.Notes)
	}
	var calls [][]string
	e.docker = func(_ context.Context, args ...string) ([]byte, error) { calls = append(calls, args); return nil, nil }
	if code, out, _ := runVMCmd(e, nil, "docker-context"); code != exitOK || len(calls) != 0 || !strings.Contains(out, "docker context create levelrail --docker 'host=unix://") {
		t.Fatalf("print: %s", out)
	}
	if code, _, errs := runVMCmd(e, nil, "docker-context", "--apply"); code != exitOK || len(calls) != 1 || strings.Join(calls[0], " ") != "context create levelrail --docker host=unix://"+e.dockerSocketPath() {
		t.Fatalf("apply: %v %s", calls, errs)
	}
	e.docker = func(context.Context, ...string) ([]byte, error) { return nil, errDockerCLIMissing }
	if code, _, errs := runVMCmd(e, nil, "docker-context", "--apply"); code == exitOK || !strings.Contains(errs, "not found") {
		t.Fatalf("missing docker: %s", errs)
	}
	// Turning it off waits for a restart and keeps the rechecks meanwhile.
	if code, _, errs := runVMCmd(e, nil, "set", "docker-socket", "off"); code != exitOK {
		t.Fatal(errs)
	}
	if r := dockerStatusOf(t, e); !r.DockerSocket.Active || r.DockerSocket.Enabled || !strings.Contains(strings.Join(r.Pending, ","), "docker-socket") {
		t.Fatalf("pending off: %+v %v", r.DockerSocket, r.Pending)
	}
	if code, _, errs := runVMCmd(e, nil, "upgrade", "--control-plane-bin", os.Args[0]); code == exitOK || !strings.Contains(errs, "changed since the last start") {
		t.Fatalf("upgrade: %s", errs)
	}
	f.calls = nil
	if code, out, errs := runVMCmd(e, nil, "recheck"); code != exitOK || !strings.Contains(out, "passed") || f.did("stop") {
		t.Fatalf("recheck: %d %s %s %v", code, out, errs, f.calls)
	}
}

func TestVMDockerRecheckFailureStopsVM(t *testing.T) {
	for _, result := range []string{"fail", "broken"} {
		e, f, _ := dockerVM(t)
		f.recheck, f.calls = result, nil
		code, _, errs := runVMCmd(e, nil, "recheck")
		if code == exitOK || !f.did("stop --force levelrail") || !strings.Contains(errs, "the VM was stopped") {
			t.Fatalf("%s: code=%d calls=%v err=%s", result, code, f.calls, errs)
		}
		s, err := vmruntime.Load(e.settingsPath)
		if err != nil || s.LastRecheck == nil || s.LastRecheck.Result != "fail" {
			t.Fatalf("%s: %+v %v", result, s.LastRecheck, err)
		}
		if _, out, _ := runVMCmd(e, nil, "status"); !strings.Contains(out, "Recheck:    fail") {
			t.Fatalf("status after stop: %s", out)
		}
	}
}

func TestVMStatusStopsOnGuestReportedFailure(t *testing.T) {
	e, f, _ := dockerVM(t)
	f.isoResult, f.calls = "fail", nil
	// A start in progress has its own check, so status must leave it alone.
	if err := e.markStarting(time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	dockerStatusOf(t, e)
	if f.did("stop") {
		t.Fatal("stopped during a start")
	}
	e.clearStarting()
	if r := dockerStatusOf(t, e); r.State != "stopped" || r.DockerSocket.Active || !f.did("stop --force levelrail") {
		t.Fatalf("report %+v calls %v", r, f.calls)
	}
}

func TestVMDockerStartFailsWithoutWatcher(t *testing.T) {
	e, f := testVM(t)
	shortHome(t, e)
	e.startWatch = func() error { return errors.New("no fork") }
	_ = vmruntime.Save(e.settingsPath, vmruntime.Settings{MemoryMiB: 3072, CPUs: 2, DiskGiB: 30, DashboardPort: 9000, IngressPort: 9001, DockerSocket: true})
	_ = os.MkdirAll(e.instanceDir(), 0o700)
	f.status = "Stopped"
	if code, _, errs := runVMCmd(e, nil, "start", "--control-plane-bin", "/bin/x"); code == exitOK || !f.did("stop --force") || !strings.Contains(errs, "watcher") {
		t.Fatalf("code=%d err=%s", code, errs)
	}
}

func TestVMWatchRechecksUntilFailureOrReplacement(t *testing.T) {
	e, f, _ := dockerVM(t)
	var naps []time.Duration
	e.sleep = func(d time.Duration) {
		naps = append(naps, d)
		if len(naps) == 2 {
			f.recheck = "fail"
		}
	}
	err := e.watch(context.Background(), io.Discard, vmEnvMap(nil))
	if err == nil || len(naps) != 2 || naps[0] != 300*time.Second || !f.did("stop --force levelrail") {
		t.Fatalf("err=%v naps=%v", err, naps)
	}
	e, f, _ = dockerVM(t)
	f.recheck = "fail"
	e.sleep = func(time.Duration) { _ = os.WriteFile(filepath.Join(e.dataDir, vmWatchOwner), []byte("newer"), 0o600) }
	if err := e.watch(context.Background(), io.Discard, vmEnvMap(nil)); err != nil || f.did("stop --force") {
		t.Fatalf("a replaced watcher must exit quietly: %v", err)
	}
}
