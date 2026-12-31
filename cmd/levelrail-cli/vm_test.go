package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"github.com/glincker/levelrail/internal/vmruntime/guest"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/vmruntime"
)

const fakeBoot = "boot-123"

type fakeLima struct {
	calls      []string
	status     string // limactl list status, empty means no instance
	isoResult  string
	bootID     string
	failStart  bool
	failScript bool // the script that changes the private host list fails
	hook       func(line string)
	recheck    string // result printed by a host run check, empty means pass; "broken" prints nothing
	listErr    bool
	token      string
	setup      string            // setup-token output, empty means the command fails
	version    string            // guest server version, empty means unreadable
	paths      map[string]string // answer for a guest test by path, "" fails the check
	binVersion string            // version of a given binary, "-" unreadable, empty means version
}

func (f *fakeLima) Run(_ context.Context, args ...string) ([]byte, error) {
	line := strings.Join(args, " ")
	f.calls = append(f.calls, line)
	if f.hook != nil {
		f.hook(line)
	}
	switch {
	case strings.Contains(line, "du -sbc"):
		return []byte("1048576\ttotal\n"), nil
	case strings.Contains(line, "-- sudo df -B1"):
		return []byte("Avail\n1099511627776\n"), nil
	case strings.Contains(line, "then echo yes"):
		return f.guestTest(args[len(args)-1])
	case strings.HasSuffix(line, vmGuestBin+" --version"):
		if f.version == "" {
			return nil, errors.New("exit 124")
		}
		return []byte(f.version + "\n"), nil
	case strings.HasSuffix(line, vmGuestCandidate+" --version"):
		v := cmp.Or(f.binVersion, f.version)
		if v == "" || v == "-" {
			return nil, errors.New("exit 124")
		}
		return []byte(v + "\n"), nil
	case strings.Contains(line, "@@lr-boot"):
		return f.probe(line), nil
	case f.failScript && strings.Contains(line, "-- sudo bash /tmp/lr-egress-"):
		return nil, errors.New("nft failed")
	case strings.Contains(line, "-- sudo bash /tmp/lr-host-recheck-"):
		if f.recheck == "broken" {
			return nil, errors.New("ssh: connection refused")
		}
		res := f.recheck
		if res == "" {
			res = "pass"
		}
		return []byte(`{"result":"` + res + `","checked_at":"2026-11-01T10:00:00Z","boot_id":"` + fakeBoot + `","checks":[{"name":"docker_socket","result":"pass","detail":"on"},{"name":"rules_loaded","result":"` + res + `","detail":""}]}` + "\n"), nil
	case strings.HasSuffix(line, "setup-token --plain"):
		if f.setup == "" {
			return []byte("an admin account already exists"), errors.New("exit 1")
		}
		return []byte(f.setup + "\n"), nil
	case strings.HasSuffix(line, "desktop-token"):
		if f.token == "" {
			return nil, errors.New("missing")
		}
		if strings.Contains(line, "test -f") {
			return nil, nil
		}
		return []byte(f.token + "\n"), nil
	case strings.Contains(line, "tar -C"):
		return []byte("TARDATA"), nil
	case args[0] == "list":
		if f.listErr {
			return nil, errors.New("limactl is broken")
		}
		if f.status == "" {
			return nil, nil
		}
		return []byte(`{"name":"levelrail","status":"` + f.status + `"}` + "\n"), nil
	case strings.Contains(line, "test -f"):
		return nil, errors.New("missing")
	case args[0] == "create":
		f.status = "Stopped"
	case args[0] == "start":
		if f.failStart {
			return nil, errors.New("boom")
		}
		f.status = "Running"
	case args[0] == "stop":
		f.status = "Stopped"
	case args[0] == "delete":
		f.status = ""
	case strings.HasSuffix(line, "/proc/sys/kernel/random/boot_id"):
		return []byte(fakeBoot + "\n"), nil
	}
	return nil, nil
}

// guestTest says the restore leftovers are absent and every other path exists, unless overridden.
func (f *fakeLima) guestTest(path string) ([]byte, error) {
	res, ok := f.paths[path]
	if !ok {
		res = "yes"
		if strings.HasSuffix(path, vmRestoreSuffix) || strings.HasSuffix(path, vmOldSuffix) {
			res = "no"
		}
	}
	if res == "" {
		return nil, errors.New("ssh: connection refused")
	}
	return []byte(res + "\n"), nil
}

// probe answers the combined status call from the same fields as the single reads.
func (f *fakeLima) probe(line string) []byte {
	res := f.isoResult
	if res == "" {
		res = "pass"
	}
	boot := f.bootID
	if boot == "" {
		boot = fakeBoot
	}
	out := "@@lr-boot\n" + fakeBoot + "\n@@lr-df\n"
	if strings.Contains(line, "df -h") {
		out += "Used Size Use%\n1G 30G 4%\n"
	}
	return []byte(out + "@@lr-status\n" + `{"result":"` + res + `","checked_at":"2026-11-01T10:00:00Z","boot_id":"` + boot + `","checks":[{"name":"egress","result":"` + res + `","detail":""}]}`)
}

func (f *fakeLima) Interactive(_ context.Context, args ...string) error {
	f.calls = append(f.calls, "interactive "+strings.Join(args, " "))
	return nil
}

func (f *fakeLima) did(prefix string) bool {
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

func testVM(t *testing.T) (*vmEnv, *fakeLima) {
	t.Helper()
	dir := t.TempDir()
	f := &fakeLima{version: "v9.0.0"}
	return &vmEnv{
		runner:       f,
		settingsPath: filepath.Join(dir, "vm", "settings.json"),
		dataDir:      filepath.Join(dir, "vm"),
		homeDir:      filepath.Join(dir, "home"),
		hostMemMiB:   16384,
		hostCPUs:     8,
		arch:         "aarch64",
		portFree:     func(int) bool { return true },
		v6: func(context.Context, int) v6State {
			if f.status == "Running" {
				return v6Forward
			}
			return v6Unheld
		},
		startWatch: func() error { return nil },
		docker:     func(context.Context, ...string) ([]byte, error) { return nil, errDockerCLIMissing },
		probe:      func(context.Context, int) error { return nil },
		sleep:      func(time.Duration) {},
		ownAddrs:   func() ([]netip.Addr, error) { return []netip.Addr{netip.MustParseAddr("192.168.1.20")}, nil },
		needsSetup: func(context.Context, int) (bool, error) { return true, nil },
	}, f
}

func vmEnvMap(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func runVMCmd(e *vmEnv, env map[string]string, args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := vmDispatch(context.Background(), e, "cli", args, &out, &errb, vmEnvMap(env))
	return code, out.String(), errb.String()
}

func TestVMTurnedOff(t *testing.T) {
	var out, errb bytes.Buffer
	if code := runVM("cli", []string{"status"}, &out, &errb, vmEnvMap(map[string]string{"APP_VM_ENABLED": "off"})); code != exitUsage || !strings.Contains(errb.String(), "APP_VM_ENABLED") {
		t.Fatalf("code=%d err=%q", code, errb.String())
	}
}

func TestVMPlatformStubError(t *testing.T) {
	if !strings.Contains(errVMUnsupported.Error(), "not supported on this platform yet") {
		t.Fatal(errVMUnsupported)
	}
	if runtime.GOOS != "darwin" {
		if _, err := newVMEnv(vmEnvMap(nil)); !errors.Is(err, errVMUnsupported) {
			t.Fatalf("err = %v", err)
		}
	}
}

func TestVMInitSeedsFromEnvAndStarts(t *testing.T) {
	e, f := testVM(t)
	bin := filepath.Join(t.TempDir(), "levelrail-linux")
	_ = os.WriteFile(bin, []byte("x"), 0o600)
	code, out, errs := runVMCmd(e, map[string]string{"APP_VM_MEMORY_MIB": "4096", "APP_VM_CPUS": "3"}, "init", "--control-plane-bin", bin)
	if code != 0 {
		t.Fatalf("code=%d err=%s", code, errs)
	}
	s, err := vmruntime.Load(e.settingsPath)
	if err != nil || s.MemoryMiB != 4096 || s.CPUs != 3 || s.DiskGiB != 30 || s.DashboardPort == 0 || s.IngressPort == s.DashboardPort {
		t.Fatalf("settings %+v err %v", s, err)
	}
	if s.Applied == nil {
		t.Fatal("applied not recorded")
	}
	if !f.did("create --tty=false --name=levelrail") || !f.did("start") || !f.did("copy "+bin) {
		t.Fatalf("calls %v", f.calls)
	}
	if !strings.Contains(out, "http://levelrail.localhost:") || strings.Contains(out, "desktop-token") {
		t.Fatalf("out %q", out)
	}
	if _, err := os.Stat(e.adminPath()); err == nil || f.did("copy "+e.adminPath()) {
		t.Fatalf("a new VM must not pre-create an admin: %v", f.calls)
	}
	if f.did("shell levelrail -- sudo env") || strings.Contains(out, "#setup=") || !strings.Contains(out, "No account yet") {
		t.Fatalf("captured output must explain registration without the code: %q", out)
	}
	yaml, _ := os.ReadFile(filepath.Join(e.dataDir, "levelrail.yaml"))
	if !strings.Contains(string(yaml), "APP_DESKTOP_ALLOWED_PORTS") {
		t.Fatal("sidecar unit lacks allowed ports")
	}
	for _, want := range []string{"APP_INGRESS_HTTPS_ADDR=127.0.0.1:", "APP_AGENT_ADDR=127.0.0.1:", "APP_NETWORK_POOL=" + guest.DefaultAppNetworkPool, "EnvironmentFile=-" + vmGuestEnvFile} {
		if !strings.Contains(string(yaml), want) {
			t.Fatalf("sidecar unit lacks %q", want)
		}
	}
}

const fakeSetupToken = "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_abcde" //nolint:gosec // test fixture

func TestVMRegistrationLink(t *testing.T) {
	oldTTY, oldCI := stdoutIsTerminal, ciMode
	defer func() { stdoutIsTerminal, ciMode = oldTTY, oldCI }()
	for _, c := range []struct {
		name          string
		tty, ci, flag bool
		claimed, link bool
		setup         string
	}{
		{name: "terminal", tty: true, link: true, setup: fakeSetupToken},
		{name: "captured", setup: fakeSetupToken},
		{name: "ci", tty: true, ci: true, setup: fakeSetupToken},
		{name: "deprecated flag", flag: true, link: true, setup: fakeSetupToken},
		{name: "claimed", tty: true, claimed: true, setup: fakeSetupToken},
		{name: "unexpected output", tty: true, setup: "open: http://x"},
		{name: "command fails", tty: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, f := testVM(t)
			f.setup = c.setup
			e.needsSetup = func(context.Context, int) (bool, error) { return !c.claimed, nil }
			stdoutIsTerminal, ciMode = func(io.Writer) bool { return c.tty }, c.ci
			bin := filepath.Join(t.TempDir(), "levelrail-linux")
			_ = os.WriteFile(bin, []byte("x"), 0o600)
			args := []string{"init", "--control-plane-bin", bin}
			if c.flag {
				args = append(args, "--print-password")
			}
			code, out, errs := runVMCmd(e, nil, args...)
			if code != 0 {
				t.Fatalf("code=%d err=%s", code, errs)
			}
			if got := strings.Contains(out, "/login#setup="+fakeSetupToken); got != c.link {
				t.Fatalf("link shown=%v want %v: %q", got, c.link, out)
			}
			if strings.Contains(out, "in a terminal") {
				t.Fatalf("captured output must not send the user to a terminal: %q", out)
			}
			if !c.link && (strings.Contains(out+errs, fakeSetupToken) || strings.Contains(out, "open: http://x")) {
				t.Fatalf("guest output leaked: %q %q", out, errs)
			}
			if c.claimed && (strings.Contains(out, "No account") || f.did("shell levelrail -- sudo env")) {
				t.Fatalf("claimed VM must stay quiet: %q", out)
			}
		})
	}
}

func TestVMInitHeadlessAdminFromEnv(t *testing.T) {
	e, f := testVM(t)
	bin := filepath.Join(t.TempDir(), "levelrail-linux")
	_ = os.WriteFile(bin, []byte("x"), 0o600)
	pw := `fixture "pass" \ word` //nolint:gosec // test fixture
	code, out, errs := runVMCmd(e, map[string]string{envAdminPassword: pw}, "init", "--control-plane-bin", bin)
	if code != 0 || strings.Contains(out+errs, "fixture") || strings.Contains(strings.Join(f.calls, "\n"), "fixture") {
		t.Fatalf("code=%d or password leaked: %q %q %v", code, out, errs, f.calls)
	}
	creds, _ := os.ReadFile(e.adminPath())
	want := "APP_ADMIN_USERNAME=\"admin\"\nAPP_ADMIN_PASSWORD=\"fixture \\\"pass\\\" \\\\ word\"\n"
	if st, _ := os.Stat(e.adminPath()); st == nil || st.Mode().Perm() != 0o600 || string(creds) != want {
		t.Fatalf("credentials file wrong: %q", creds)
	}
	if !f.did("copy "+e.adminPath()) || strings.Contains(out, "No account") {
		t.Fatalf("admin env not installed in the guest: %v %q", f.calls, out)
	}
	e2, _ := testVM(t)
	if code, _, _ := runVMCmd(e2, map[string]string{envAdminPassword: "a\nAPP_X=1"}, "init", "--no-start"); code == 0 { //nolint:gosec // test fixture
		t.Fatal("a multi line password must be refused")
	}
}

func TestVMStoredValueWinsOverEnv(t *testing.T) {
	e, _ := testVM(t)
	_ = vmruntime.Save(e.settingsPath, vmruntime.Settings{MemoryMiB: 3072, CPUs: 2, DiskGiB: 30, DashboardPort: 9000, IngressPort: 9001})
	_, out, _ := runVMCmd(e, map[string]string{"APP_VM_MEMORY_MIB": "5000"}, "status", "--json")
	var r map[string]any
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err, out)
	}
	if r["memory_mib"].(float64) != 3072 || len(r["env_differs"].([]any)) != 1 {
		t.Fatalf("report %v", r)
	}
	if r["dashboard_url"] != "http://levelrail.localhost:9000/" {
		t.Fatalf("url %v", r["dashboard_url"])
	}
}

func TestVMStartFailingIsolationStopsVM(t *testing.T) {
	e, f := testVM(t)
	_ = vmruntime.Save(e.settingsPath, vmruntime.Settings{MemoryMiB: 3072, CPUs: 2, DiskGiB: 30, DashboardPort: 9000, IngressPort: 9001})
	_ = os.MkdirAll(e.instanceDir(), 0o700)
	f.status, f.isoResult = "Stopped", "fail"
	code, _, errs := runVMCmd(e, nil, "start")
	if code == 0 || !f.did("stop --force") || !strings.Contains(errs, "isolation") {
		t.Fatalf("code=%d calls=%v err=%s", code, f.calls, errs)
	}
}

func TestVMStartStaleStatusFailsClosed(t *testing.T) {
	e, f := testVM(t)
	_ = vmruntime.Save(e.settingsPath, vmruntime.Settings{MemoryMiB: 3072, CPUs: 2, DiskGiB: 30, DashboardPort: 9000, IngressPort: 9001, Applied: &vmruntime.Applied{}})
	_ = os.MkdirAll(e.instanceDir(), 0o700)
	f.status, f.bootID = "Stopped", "old-boot"
	if code, _, _ := runVMCmd(e, map[string]string{"APP_VM_BOOT_TIMEOUT": "50ms"}, "start"); code == 0 || !f.did("stop --force") {
		t.Fatalf("code=%d calls=%v", code, f.calls)
	}
}

func TestVMStopAndShell(t *testing.T) {
	e, f := testVM(t)
	f.status = "Running"
	if code, _, _ := runVMCmd(e, nil, "stop"); code != 0 || !f.did("stop levelrail") {
		t.Fatalf("stop calls %v", f.calls)
	}
	if code, _, _ := runVMCmd(e, nil, "shell"); code == 0 {
		t.Fatal("shell on a stopped VM must fail")
	}
	f.status = "Running"
	if code, _, _ := runVMCmd(e, nil, "shell"); code != 0 || !f.did("interactive shell levelrail") {
		t.Fatalf("shell calls %v", f.calls)
	}
}

func TestVMSetValidation(t *testing.T) {
	e, _ := testVM(t)
	_ = vmruntime.Save(e.settingsPath, vmruntime.Settings{MemoryMiB: 3072, CPUs: 2, DiskGiB: 30, DashboardPort: 9000, IngressPort: 9001})
	for _, c := range []struct {
		k, v string
		ok   bool
	}{{"memory", "1024", false}, {"memory", "9000", false}, {"memory", "4096", true}, {"disk", "20", false}, {"disk", "40", true}, {"cpus", "99", false}, {"bogus", "1", false}} {
		code, _, errs := runVMCmd(e, nil, "set", c.k, c.v)
		if (code == 0) != c.ok {
			t.Errorf("set %s %s: code=%d err=%s", c.k, c.v, code, errs)
		}
	}
	s, _ := vmruntime.Load(e.settingsPath)
	if s.MemoryMiB != 4096 || s.DiskGiB != 40 {
		t.Fatalf("stored %+v", s)
	}
}

func TestVMSettingsFilePermsAndAtomic(t *testing.T) {
	p := filepath.Join(t.TempDir(), "d", "settings.json")
	if err := vmruntime.Save(p, vmruntime.Settings{MemoryMiB: 3072, CPUs: 2, DiskGiB: 30}); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
	if err := vmruntime.Save(p, vmruntime.Settings{MemoryMiB: 4096, CPUs: 2, DiskGiB: 30}); err != nil {
		t.Fatal(err)
	}
	ents, _ := os.ReadDir(filepath.Dir(p))
	if len(ents) != 1 {
		t.Fatalf("temp files left: %v", ents)
	}
}

func TestVMRefusesLimaConfigDir(t *testing.T) {
	e, _ := testVM(t)
	cfg := filepath.Join(e.dataDir, "lima", "_config")
	_ = os.MkdirAll(cfg, 0o700)
	// Lima's own generated keys are allowed.
	_ = os.WriteFile(filepath.Join(cfg, "user.pub"), []byte("k"), 0o600)
	if err := e.checkLimaHome(); err != nil {
		t.Fatalf("generated keys must not block: %v", err)
	}
	_ = os.WriteFile(filepath.Join(cfg, "override.yaml"), []byte("x"), 0o600)
	if code, _, errs := runVMCmd(e, nil, "init"); code == 0 || !strings.Contains(errs, "_config") {
		t.Fatalf("code=%d err=%s", code, errs)
	}
}
