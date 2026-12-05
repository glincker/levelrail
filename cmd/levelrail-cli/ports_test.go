package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/localmode"
	"github.com/glincker/levelrail/internal/vmruntime"
)

// Port commands never look at the real machine from a test unless a test swaps this out itself.
func init() {
	hostPorts.probe = func(context.Context, int) localmode.PortState { return localmode.PortFreeState }
	hostPorts.holder = func(context.Context, int) string { return "" }
	hostPorts.input = func(io.Writer) io.Reader { return nil }
	hostPorts.vm = func(func(string) (string, bool)) (*vmEnv, error) { return nil, errVMUnsupported }
	hostPorts.vmSettings = func() (string, error) { return "", errVMUnsupported }
}

type fakePorts struct {
	states  map[int]localmode.PortState
	holders map[int]string
}

func (f fakePorts) install(t *testing.T) {
	t.Helper()
	old := hostPorts
	t.Cleanup(func() { hostPorts = old })
	hostPorts.probe = func(_ context.Context, p int) localmode.PortState {
		if s, ok := f.states[p]; ok {
			return s
		}
		return localmode.PortFreeState
	}
	hostPorts.holder = func(_ context.Context, p int) string { return f.holders[p] }
}

func runPortsCmd(env map[string]string, args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := runPorts("cli", args, &out, &errb, vmEnvMap(env))
	return code, out.String(), errb.String()
}

func TestPortsMachineReport(t *testing.T) {
	fakePorts{states: map[int]localmode.PortState{8080: localmode.PortInUse, 80: localmode.PortDenied}, holders: map[int]string{8080: "ssh"}}.install(t)
	dir := t.TempDir()
	code, out, errs := runPortsCmd(nil, "--data-dir", dir, "--json")
	if code != exitOK {
		t.Fatalf("code=%d err=%s", code, errs)
	}
	var rep portsReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatal(err, out)
	}
	got := map[string]portRow{}
	for _, r := range rep.Roles {
		got[r.Role] = r
	}
	if d := got[localmode.RoleDashboard]; d.State != localmode.PortInUse || d.Holder != "ssh" || d.Recommended != 8080+1 && d.Recommended == 0 {
		t.Fatalf("dashboard %+v", d)
	}
	if h := got[localmode.RoleHTTP]; h.State != localmode.PortDenied || h.Recommended < 8081 {
		t.Fatalf("http %+v", h)
	}
	if !strings.Contains(strings.Join(rep.Notes, " "), "certificates do not apply") {
		t.Fatalf("notes %v", rep.Notes)
	}
	_, human, _ := runPortsCmd(nil, "--data-dir", dir)
	for _, want := range []string{"ssh", "not allowed", "port 8080 is used by ssh", "RECOMMENDED"} {
		if !strings.Contains(human, want) {
			t.Fatalf("output lacks %q:\n%s", want, human)
		}
	}
	for _, bad := range [][]string{{"set", "--dashboard", "9000"}, {"set", "--runtime", "dev"}, {"--runtime", "vm", "--https", "9"}, {"--dashboard", "70000"}} {
		if code, _, _ := runPortsCmd(map[string]string{vmruntime.EnvExperimental: "on"}, bad...); code != exitUsage {
			t.Errorf("%v: code=%d", bad, code)
		}
	}
}

func TestAskPorts(t *testing.T) {
	env := localmode.PortEnv{Min: 1, Scan: 5, Probe: func(_ context.Context, p int) localmode.PortState {
		if p == 7000 {
			return localmode.PortInUse
		}
		return localmode.PortFreeState
	}}
	reports := []localmode.RoleReport{{Role: localmode.RoleDashboard, Label: "Dashboard", Requested: 8081, Recommended: 8081}, {Role: localmode.RoleHTTP, Label: "App HTTP", Requested: 80, Recommended: 8082}}
	var out bytes.Buffer
	got, err := askPorts(context.Background(), strings.NewReader("7000\n8082\n\n"), &out, env, reports)
	if err != nil || got[localmode.RoleDashboard] != 8082 || got[localmode.RoleHTTP] == 8082 || got[localmode.RoleHTTP] == 0 {
		t.Fatalf("got %v err %v\n%s", got, err, out.String())
	}
	if _, err := askPorts(context.Background(), strings.NewReader("x\n7000\n0\n"), &out, env, reports); err == nil {
		t.Fatal("three unusable answers must fail")
	}
}

func TestDevStartPorts(t *testing.T) {
	fakePorts{states: map[int]localmode.PortState{8080: localmode.PortInUse}, holders: map[int]string{8080: "node"}}.install(t)
	dir := t.TempDir()
	var out bytes.Buffer
	p, err := hostPorts.startPorts(context.Background(), devOptions{dataDir: dir}, &out, vmEnvMap(nil))
	if err != nil || p.Dashboard == 8080 || p.HTTP != 80 || p.Agent != 9443 || !strings.Contains(out.String(), "used by node") {
		t.Fatalf("ports %+v err %v\n%s", p, err, out.String())
	}
	if _, err := hostPorts.startPorts(context.Background(), devOptions{dataDir: dir, port: 8080}, &out, vmEnvMap(nil)); err == nil || !strings.Contains(err.Error(), "--port") {
		t.Fatalf("a taken --port must fail: %v", err)
	}
	saved := localmode.Ports{Dashboard: 9100, HTTP: 9101, HTTPS: 9102, Agent: 9103}
	if err := localmode.SavePorts(dir, saved); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if p, err = hostPorts.startPorts(context.Background(), devOptions{dataDir: dir}, &out, vmEnvMap(nil)); err != nil || p != saved || out.Len() != 0 {
		t.Fatalf("saved ports must win quietly: %+v %v %q", p, err, out.String())
	}
}

// changeVM is a running VM whose dashboard answers only on the ports in healthy.
func changeVM(t *testing.T, healthy ...int) (*vmEnv, *fakeLima) {
	t.Helper()
	e, f := runningVM(t)
	s, _ := vmruntime.Load(e.settingsPath)
	s.Applied = &vmruntime.Applied{MemoryMiB: s.MemoryMiB, CPUs: s.CPUs, DiskGiB: s.DiskGiB, DashboardPort: s.DashboardPort, IngressPort: s.IngressPort}
	if err := vmruntime.Save(e.settingsPath, s); err != nil {
		t.Fatal(err)
	}
	e.probe = func(_ context.Context, p int) error {
		for _, h := range healthy {
			if h == p {
				return nil
			}
		}
		return errors.New("no answer")
	}
	e.portFree = func(p int) bool { return p != 18080 && p != 18880 && p != 19999 }
	// Stopping the VM releases what its forward held.
	f.hook = func(line string) {
		if strings.HasPrefix(line, "stop") {
			e.portFree = func(p int) bool { return p != 19999 }
		}
	}
	old := hostPorts
	t.Cleanup(func() { hostPorts = old })
	hostPorts.vm = func(func(string) (string, bool)) (*vmEnv, error) { return e, nil }
	return e, f
}

func TestVMPortsSet(t *testing.T) {
	env := map[string]string{vmruntime.EnvExperimental: "on", "APP_VM_BOOT_TIMEOUT": "60ms"}
	set := []string{"set", "--runtime", "vm", "--dashboard", "19000", "--json"}
	cases := []struct {
		name                       string
		healthy                    []int
		args                       []string
		code                       int
		dashboard                  int
		restarted, restored, alive bool
		msg                        string
	}{
		{"needs confirmation", []int{18080}, set, exitUsage, 18080, false, false, false, "--yes"},
		{"taken port", []int{18080}, []string{"set", "--runtime", "vm", "--dashboard", "19999", "--yes", "--json"}, exitValidation, 18080, false, false, false, "nothing was changed"},
		{"below the runtime minimum", []int{18080}, []string{"set", "--runtime", "vm", "--http", "80", "--yes", "--json"}, exitValidation, 18080, false, false, false, "nothing was changed"},
		{"applied", []int{19000}, append(set, "--yes"), exitOK, 19000, true, false, true, "Ports changed"},
		{"swap of own ports", []int{18880}, []string{"set", "--runtime", "vm", "--dashboard", "18880", "--http", "18080", "--yes", "--json"}, exitOK, 18880, true, false, true, "Ports changed"},
		{"restored", []int{18080}, append(set, "--yes"), exitValidation, 18080, true, true, true, "restored"},
		{"restore fails", nil, append(set, "--yes"), exitValidation, 18080, true, false, false, "also failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, f := changeVM(t, tc.healthy...)
			code, out, errs := runPortsCmd(env, tc.args...)
			var res portChange
			if err := json.Unmarshal([]byte(out), &res); err != nil {
				t.Fatal(err, out, errs)
			}
			s, _ := vmruntime.Load(e.settingsPath)
			if code != tc.code || s.DashboardPort != tc.dashboard || res.Restarted != tc.restarted || res.Restored != tc.restored || res.Healthy != tc.alive || !strings.Contains(res.Message, tc.msg) {
				t.Fatalf("code=%d stored=%d res=%+v err=%s", code, s.DashboardPort, res, errs)
			}
			if !tc.restarted && f.did("stop") {
				t.Fatalf("the VM must not be touched: %v", f.calls)
			}
		})
	}
}

func TestVMInitPortChoice(t *testing.T) {
	e, _ := testVM(t)
	e.portFree = func(p int) bool { return p != 8080 }
	e.holder = func(context.Context, int) string { return "node" }
	code, out, errs := runVMCmd(e, nil, "init", "--no-start")
	if code != 0 || !strings.Contains(out, "used by node") || !strings.Contains(out, "Using dashboard 8081 and app HTTP 8880.") {
		t.Fatalf("code=%d out=%s err=%s", code, out, errs)
	}
	e2, f2 := testVM(t)
	e2.portFree = e.portFree
	if code, _, errs := runVMCmd(e2, nil, "init", "--no-start", "--dashboard-port", "8080"); code == 0 || f2.did("create") || !strings.Contains(errs, "recommended 8081") {
		t.Fatalf("an explicit taken port must fail: code=%d %s", code, errs)
	}
	e3, _ := testVM(t)
	e3.input = func(io.Writer) io.Reader { return strings.NewReader("9300\n\n") }
	if code, _, errs := runVMCmd(e3, nil, "init", "--no-start"); code != 0 {
		t.Fatal(errs)
	}
	if s, _ := vmruntime.Load(e3.settingsPath); s.DashboardPort != 9300 || s.IngressPort != 8880 {
		t.Fatalf("stored %+v", s)
	}
}

const (
	envFakeControlPlane = "LR_TEST_FAKE_CONTROL_PLANE"
	envFakeBrokenPorts  = "LR_TEST_FAKE_BROKEN_PORTS"
)

// serveFakeControlPlane stands in for the server binary: it answers on its dashboard
// address, or exits when told that port is broken.
func serveFakeControlPlane() int {
	addr := os.Getenv("APP_HTTP_ADDR")
	_, port, _ := net.SplitHostPort(addr)
	for _, bad := range strings.Split(os.Getenv(envFakeBrokenPorts), ",") {
		if bad == port {
			return 1
		}
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	srv := &http.Server{Addr: addr, ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })}
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	select {
	case <-stop:
		_ = srv.Close()
		return 0
	case err := <-failed:
		_, _ = os.Stderr.WriteString(err.Error() + "\n")
		return 1
	}
}

func ephemeralPorts(t *testing.T, n int) []int {
	t.Helper()
	var out []int
	for range n {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = l.Close() }()
		out = append(out, l.Addr().(*net.TCPAddr).Port)
	}
	return out
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// TestDevPortsSetLive drives a real supervisor and a stand-in control plane on ephemeral ports.
func TestDevPortsSetLive(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("signals the child with an interrupt")
	}
	p := ephemeralPorts(t, 6)
	start := localmode.Ports{Dashboard: p[0], HTTP: p[1], HTTPS: p[2], Agent: p[3]}
	good, broken := p[4], p[5]
	t.Setenv(envFakeControlPlane, "1")
	t.Setenv(envFakeBrokenPorts, strconv.Itoa(broken))
	old := hostPorts
	t.Cleanup(func() { hostPorts = old })
	hostPorts.probe = hostPortState

	dir := t.TempDir()
	var log lockedBuffer
	sup := &devSupervisor{prog: "cli", opts: devOptions{dataDir: dir, noOpen: true}, bin: os.Args[0], ports: start, probe: hostPortState, stdout: &log, stderr: &log}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() { done <- sup.run(ctx) }()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Error("supervisor did not stop")
		}
	}()
	waitFor := func() {
		t.Helper()
		for range 200 {
			if st, ok, _ := localmode.ReadState(dir); ok && st.PortChange {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("not ready: %s", log.String())
	}
	waitFor()
	env := map[string]string{envPortChangeTimeout: "60s"}
	change := func(port int) (int, portChange, string) {
		t.Helper()
		code, out, errs := runPortsCmd(env, "set", "--runtime", "dev", "--data-dir", dir, "--dashboard", strconv.Itoa(port), "--yes", "--json")
		var res portChange
		if err := json.Unmarshal([]byte(out), &res); err != nil {
			t.Fatal(err, out, errs, log.String())
		}
		return code, res, errs
	}
	code, res, errs := change(good)
	if code != exitOK || !res.Healthy || res.Dashboard != good {
		t.Fatalf("code=%d res=%+v err=%s\n%s", code, res, errs, log.String())
	}
	code, res, errs = change(broken)
	if code != exitValidation || !res.Restored || !res.Healthy || res.Dashboard != good || !strings.Contains(res.Message, "restored") {
		t.Fatalf("code=%d res=%+v err=%s\n%s", code, res, errs, log.String())
	}
	if saved, _, _ := localmode.LoadPorts(dir); saved.Dashboard != good {
		t.Fatalf("saved %+v", saved)
	}
	if _, err := os.Stat(filepath.Join(dir, "ports-request.json")); err == nil {
		t.Fatal("request left behind")
	}
}
