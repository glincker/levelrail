package main

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/vmruntime"
)

func TestHeldByForward(t *testing.T) {
	ours := "p10\ncssh\nf7\nn127.0.0.1:9000\nf8\nn[::1]:9000\n"
	for name, c := range map[string]struct {
		out  string
		want bool
	}{
		"our ssh":                    {ours, true},
		"plus a wildcard bystander":  {ours + "p11\ncnode\nf3\nn*:9000\n", true},
		"foreign on v6":              {"p10\ncssh\nn127.0.0.1:9000\np11\ncnode\nn[::1]:9000\n", false},
		"foreign ssh tunnel on v6":   {"p10\ncssh\nn127.0.0.1:9000\np11\ncssh\nn[::1]:9000\n", false},
		"foreign holds both":         {"p11\ncnode\nn127.0.0.1:9000\nn[::1]:9000\n", false},
		"two holders":                {ours + "p11\ncnode\nn[::1]:9000\n", false},
		"invisible other user":       {"p10\ncssh\nn127.0.0.1:9000\n", false},
		"nothing listed":             {"", false},
		"another port is not enough": {"p10\ncssh\nn127.0.0.1:9000\nn[::1]:9001\n", false},
	} {
		if got := heldByForward(c.out, 9000); got != c.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestVMPortFreeAndForeignListener(t *testing.T) {
	for _, network := range []struct{ name, addr string }{{"tcp4", "127.0.0.1:0"}, {"tcp6", "[::1]:0"}} {
		l, err := (&net.ListenConfig{}).Listen(context.Background(), network.name, network.addr)
		if err != nil {
			t.Logf("no %s here: %v", network.name, err)
			continue
		}
		port := l.Addr().(*net.TCPAddr).Port
		if vmPortFree(port) {
			t.Errorf("%s listener on %d not seen", network.name, port)
		}
		if network.name == "tcp6" && hostV6State(context.Background(), port) != v6Foreign {
			t.Error("a listener that is not our forward must read as foreign")
		}
		_ = l.Close()
		if network.name == "tcp6" && hostV6State(context.Background(), port) != v6Unheld {
			t.Error("a closed port must read as unheld")
		}
	}
}

func TestVMForeignIPv6ListenerWithholdsLinks(t *testing.T) {
	oldTTY, oldCI := stdoutIsTerminal, ciMode
	defer func() { stdoutIsTerminal, ciMode = oldTTY, oldCI }()
	stdoutIsTerminal, ciMode = func(io.Writer) bool { return true }, false
	e, f := testVM(t)
	f.setup, f.token = fakeSetupToken, "tok"
	e.v6 = func(context.Context, int) v6State { return v6Foreign }
	bin := filepath.Join(t.TempDir(), "levelrail-linux")
	_ = os.WriteFile(bin, []byte("x"), 0o600)
	code, out, errs := runVMCmd(e, nil, "init", "--control-plane-bin", bin, "--print-password")
	if code == 0 || strings.Contains(out+errs, "levelrail.localhost") || strings.Contains(out+errs, fakeSetupToken) || !strings.Contains(errs, "[::1]") {
		t.Fatalf("code=%d out=%q err=%q", code, out, errs)
	}
	for _, args := range [][]string{{"status"}, {"status", "--json"}} {
		_, out, _ := runVMCmd(e, nil, args...)
		if strings.Contains(out, "levelrail.localhost:") || !strings.Contains(out, "[::1]") {
			t.Fatalf("%v printed the address: %s", args, out)
		}
	}
	if code, _, _ := runVMCmd(e, nil, "token", "--exchange", "--cookie-jar", filepath.Join(t.TempDir(), "jar")); code == 0 || f.did("shell levelrail -- sudo cat "+vmGuestToken) {
		t.Fatalf("exchange must refuse before reading the token: %v", f.calls)
	}
	var buf strings.Builder
	e.printRegistration(context.Background(), 9000, true, &buf)
	if strings.Contains(buf.String(), "#setup=") || strings.Contains(buf.String(), "http://") {
		t.Fatalf("registration link leaked: %s", buf.String())
	}
	// A stopped VM holds nothing, so even an ssh pair there is someone else.
	f.status = "Stopped"
	e.v6 = func(context.Context, int) v6State { return v6Forward }
	if _, out, _ := runVMCmd(e, nil, "status"); !strings.Contains(out, "withheld") {
		t.Fatalf("stopped status: %s", out)
	}
}

func TestVMShareReplacedFolderBlocksStart(t *testing.T) {
	e, f := testVM(t)
	if code, _, errs := runVMCmd(e, nil, "init", "--no-start"); code != exitOK {
		t.Fatal(errs)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir, other := filepath.Join(root, "work"), filepath.Join(root, "private")
	for _, d := range []string{dir, other} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if code, _, errs := runVMCmd(e, nil, "share", "add", dir); code != exitOK {
		t.Fatal(errs)
	}
	swap := func() {
		if err := os.Rename(dir, dir+".old"); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(other, dir); err != nil {
			t.Fatal(err)
		}
	}
	// Swapped while limactl boots: the VM is stopped again.
	f.hook = func(line string) {
		if strings.HasPrefix(line, "start ") {
			swap()
		}
	}
	if code, _, errs := runVMCmd(e, nil, "start", "--control-plane-bin", "/bin/x"); code == exitOK || !f.did("stop --force") || !strings.Contains(errs, "not the folder that was shared") {
		t.Fatalf("code=%d calls=%v err=%s", code, f.calls, errs)
	}
	// Still swapped on the next start: limactl never starts.
	f.hook, f.calls = nil, nil
	if code, _, _ := runVMCmd(e, nil, "start"); code == exitOK || f.did("start") {
		t.Fatalf("start must fail before limactl start: %v", f.calls)
	}
	s, err := vmruntime.Load(e.settingsPath)
	if err != nil || len(s.Shares) != 1 || s.Shares[0].Identity == "" {
		t.Fatalf("settings: %v %+v", err, s.Shares)
	}
}

func TestVMRunningUnheldIPv6WithholdsLinks(t *testing.T) {
	e, f := testVM(t)
	f.setup = fakeSetupToken
	e.v6 = func(context.Context, int) v6State { return v6Unheld }
	code, out, errs := runVMCmd(e, nil, "init", "--control-plane-bin", "/bin/x", "--print-password")
	if code == 0 || strings.Contains(out+errs, "levelrail.localhost:") || !strings.Contains(errs, "vm restart") {
		t.Fatalf("code=%d out=%q err=%q", code, out, errs)
	}
	if _, out, _ := runVMCmd(e, nil, "status"); !strings.Contains(out, "withheld") {
		t.Fatalf("running status: %s", out)
	}
	var buf strings.Builder
	e.printRegistration(context.Background(), 9000, true, &buf)
	if strings.Contains(buf.String(), "http://") || !strings.Contains(buf.String(), "withheld") {
		t.Fatalf("registration: %s", buf.String())
	}
	// Stopped and unheld is the normal state before a boot.
	f.status = "Stopped"
	if _, out, _ := runVMCmd(e, nil, "status"); strings.Contains(out, "withheld") {
		t.Fatalf("stopped status: %s", out)
	}
}

func TestVMShareWithoutIdentityIsAdoptedOnce(t *testing.T) {
	e, f := testVM(t)
	if code, _, errs := runVMCmd(e, nil, "init", "--no-start"); code != exitOK {
		t.Fatal(errs)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir, link := filepath.Join(root, "work"), filepath.Join(root, "link")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	legacy := func(path string) {
		if err := e.updateSettings(func(s *vmruntime.Settings) {
			s.Shares = []vmruntime.Share{{HostPath: path, GuestPath: "/mnt/shares/work"}}
		}); err != nil {
			t.Fatal(err)
		}
	}
	legacy(link)
	if code, _, errs := runVMCmd(e, nil, "start", "--control-plane-bin", "/bin/x"); code == exitOK || f.did("start") || !strings.Contains(errs, "symlink") {
		t.Fatalf("code=%d err=%s", code, errs)
	}
	if s, _ := e.load(); s.Shares[0].Identity != "" {
		t.Fatal("a refused share must not be recorded")
	}
	legacy(dir)
	if code, _, errs := runVMCmd(e, nil, "start", "--control-plane-bin", "/bin/x"); code != exitOK {
		t.Fatal(errs)
	}
	s, _ := e.load()
	if s.Shares[0].Identity == "" || len(s.Pending()) != 0 {
		t.Fatalf("%+v pending %v", s.Shares, s.Pending())
	}
	// A running VM that was started before identities can still be upgraded.
	if err := e.updateSettings(func(s *vmruntime.Settings) { s.Shares[0].Identity, s.Applied.Shares[0].Identity = "", "" }); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := runVMCmd(e, nil, "upgrade", "--control-plane-bin", os.Args[0]); code != exitOK {
		t.Fatal(errs)
	}
}

func TestVMInterruptedStartStopsVM(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no signals to send")
	}
	e, f := testVM(t)
	if code, _, errs := runVMCmd(e, nil, "init", "--no-start"); code != exitOK {
		t.Fatal(errs)
	}
	f.hook = func(line string) {
		if !strings.HasPrefix(line, "start ") {
			return
		}
		p, err := os.FindProcess(os.Getpid())
		if err == nil {
			err = p.Signal(os.Interrupt)
		}
		if err != nil {
			t.Error(err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if code, _, errs := runVMCmd(e, nil, "start", "--control-plane-bin", "/bin/x"); code == exitOK || !f.did("stop --force levelrail") || !strings.Contains(errs, "interrupted") {
		t.Fatalf("code=%d calls=%v err=%s", code, f.calls, errs)
	}
}
