package main

import (
	"context"
	"errors"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/vmruntime"
)

func dns(e *vmEnv, ips ...string) {
	e.resolve = func(context.Context, string) ([]netip.Addr, error) {
		if len(ips) == 0 {
			return nil, errors.New("no such host")
		}
		var out []netip.Addr
		for _, ip := range ips {
			out = append(out, netip.MustParseAddr(ip))
		}
		return out, nil
	}
}

// networkVM is a running VM that records the content of every script sent to the guest.
func networkVM(t *testing.T) (*vmEnv, *fakeLima, *[]string) {
	t.Helper()
	e, f := runningVM(t)
	scripts := &[]string{}
	f.hook = func(line string) {
		if p := strings.Fields(line); p[0] == "copy" && strings.Contains(line, "lr-egress-") {
			b, _ := os.ReadFile(p[1]) //nolint:gosec // the fake reads the file the code under test copies
			*scripts = append(*scripts, string(b))
		}
	}
	return e, f, scripts
}

func TestVMEgressLivesOnTheHostAndAppliesLive(t *testing.T) {
	e, _, scripts := networkVM(t)
	dns(e, "10.0.0.5")
	code, _, errs := runVMCmd(e, nil, "egress", "add", "git.corp:443")
	if code != 0 || len(*scripts) != 1 || !strings.Contains((*scripts)[0], "allowed_hosts { 10.0.0.5 . 443 }") {
		t.Fatalf("add: %d %s %v", code, errs, *scripts)
	}
	if s, _ := e.load(); len(s.Pending()) != 0 {
		t.Fatalf("pending after a live apply: %v", s.Pending())
	}

	// A changed answer opens nothing until the user refreshes, and the old address is then cut off.
	dns(e, "10.0.0.9")
	if s, _ := e.load(); len(s.AllowedPairs()) != 1 || s.AllowedPairs()[0].String() != "10.0.0.5:443" {
		t.Fatalf("pairs %v", s.AllowedPairs())
	}
	code, out, _ := runVMCmd(e, nil, "egress", "refresh")
	last := (*scripts)[len(*scripts)-1]
	if code != 0 || !strings.Contains(out, "[10.0.0.5] -> [10.0.0.9]") || !strings.Contains(last, "allowed_hosts { 10.0.0.9 . 443 }") || !strings.Contains(last, "revoked_hosts { 10.0.0.5 . 443 }") {
		t.Fatalf("refresh: %d %s %s", code, out, last)
	}
	dns(e, "10.0.0.9", "127.0.0.1")
	if code, _, _ := runVMCmd(e, nil, "egress", "refresh"); code == 0 {
		t.Fatal("a rebinding answer was taken over")
	}
	if code, _, errs := runVMCmd(e, nil, "egress", "rm", "git.corp:443"); code != 0 {
		t.Fatal(errs)
	}
	last = (*scripts)[len(*scripts)-1]
	if strings.Contains(last, "add element inet lr_isolation allowed_hosts") || !strings.Contains(last, "revoked_hosts { 10.0.0.5 . 443, 10.0.0.9 . 443 }") {
		t.Fatalf("rm left something open: %s", last)
	}
}

func TestVMEgressFailedApplyKeepsTheWideRecord(t *testing.T) {
	e, f, scripts := networkVM(t)
	dns(e, "10.0.0.5")
	if code, _, errs := runVMCmd(e, nil, "egress", "add", "git.corp:443"); code != 0 {
		t.Fatal(errs)
	}
	f.failScript = true
	code, _, errs := runVMCmd(e, nil, "egress", "rm", "git.corp:443")
	s, _ := e.load()
	if code == 0 || !strings.Contains(errs, "may keep its old list") || len(s.PrivateHosts) != 0 || len(openPairs(s)) != 1 || len(s.Pending()) != 1 {
		t.Fatalf("%d %s %+v pending %v", code, errs, s.Applied.Network, s.Pending())
	}
	if code, _, errs := runVMCmd(e, nil, "upgrade", "--control-plane-bin", e.settingsPath); code == 0 || !strings.Contains(errs, "not certain") {
		t.Fatalf("upgrade with an unknown list: %d %s", code, errs)
	}
	if _, out, _ := runVMCmd(e, nil, "status"); !strings.Contains(out, "10.0.0.5:443 -> 10.0.0.5 (closing, removed)") {
		t.Fatalf("a removed host that may be open must stay visible: %s", out)
	}
	f.failScript = false
	if code, _, errs := runVMCmd(e, nil, "egress", "refresh"); code != 0 {
		t.Fatal(errs)
	}
	last := (*scripts)[len(*scripts)-1]
	if s, _ = e.load(); len(openPairs(s)) != 0 || len(s.Pending()) != 0 || !strings.Contains(last, "revoked_hosts { 10.0.0.5 . 443 }") {
		t.Fatalf("not closed by the retry: %+v %s", s.Applied.Network, last)
	}
}

func TestVMEgressOnUnrecordedRunningVMFailsLoudly(t *testing.T) {
	e, _, _ := networkVM(t)
	dns(e, "10.0.0.5")
	if code, _, errs := runVMCmd(e, nil, "egress", "add", "git.corp:443"); code != 0 {
		t.Fatal(errs)
	}
	if err := vmruntime.Update(e.settingsPath, func(s *vmruntime.Settings) error { s.Applied = nil; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, out, _ := runVMCmd(e, nil, "egress", "list"); !strings.Contains(out, "unknown, what the VM allows right now cannot be confirmed") || !strings.Contains(out, "(unknown, named)") {
		t.Fatalf("list: %s", out)
	}
	code, out, errs := runVMCmd(e, nil, "egress", "rm", "git.corp:443")
	if code == 0 || strings.Contains(out, "next") || !strings.Contains(errs, "NOT applied") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	// Nothing is stored any more, yet the host may still be open.
	if _, out, _ := runVMCmd(e, nil, "status", "--json"); !strings.Contains(out, `"unknown": true`) {
		t.Fatalf("status: %s", out)
	}
	if code, _, errs := runVMCmd(e, nil, "upgrade", "--control-plane-bin", e.settingsPath); code == 0 || !strings.Contains(errs, "not certain") {
		t.Fatalf("upgrade: %d %s", code, errs)
	}
}

func TestVMRemoveRevokesPairsNobodyRecorded(t *testing.T) {
	e, _, scripts := networkVM(t)
	if err := vmruntime.Update(e.settingsPath, func(s *vmruntime.Settings) error {
		s.PrivateHosts = []vmruntime.PrivateHost{{Host: "git.corp", Port: 443, Pins: []netip.Addr{netip.MustParseAddr("10.0.0.5")}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := runVMCmd(e, nil, "egress", "rm", "git.corp:443"); code != 0 || !strings.Contains((*scripts)[0], "revoked_hosts { 10.0.0.5 . 443 }") {
		t.Fatalf("%d %s %v", code, errs, *scripts)
	}
}

func TestVMWatchCutsOffAnAddressThatBecameThisComputers(t *testing.T) {
	for name, fail := range map[string]bool{"closed": false, "cannot be closed": true} {
		t.Run(name, func(t *testing.T) {
			e, f, scripts := networkVM(t)
			watches := 0
			e.startWatch = func() error { watches++; return nil }
			dns(e, "10.0.0.5")
			// The fake watcher never lives, so it is asked for before and again after the push.
			if code, _, errs := runVMCmd(e, nil, "egress", "add", "git.corp:443"); code != 0 || watches != 2 {
				t.Fatalf("%d watches, %s", watches, errs)
			}
			f.failScript = fail
			// The network changes while the watcher sleeps.
			rounds := 0
			e.sleep = func(time.Duration) {
				if rounds++; rounds == 2 {
					e.ownAddrs = func() ([]netip.Addr, error) { return []netip.Addr{netip.MustParseAddr("10.0.0.5")}, nil }
				}
				if rounds > 5 {
					t.Fatal("the watcher did not end")
				}
			}
			code, _, _ := runVMCmd(e, nil, "watch")
			if fail {
				if code == 0 || f.status != "Stopped" {
					t.Fatalf("the VM must be stopped: %d %s", code, f.status)
				}
				return
			}
			s, _ := e.load()
			last := (*scripts)[len(*scripts)-1]
			if rounds < 2 || f.status != "Running" || len(openPairs(s)) != 0 || !strings.Contains(last, "revoked_hosts { 10.0.0.5 . 443 }") {
				t.Fatalf("rounds %d status %s record %+v", rounds, f.status, s.Applied.Network)
			}
			if _, out, _ := runVMCmd(e, nil, "egress", "list"); !strings.Contains(out, egressBlocked) {
				t.Fatalf("list: %s", out)
			}
			// A later command must not open it again.
			if code, _, errs := runVMCmd(e, nil, "egress", "add", "10.0.0.9:22"); code != 0 {
				t.Fatal(errs)
			}
			if s, _ = e.load(); len(openPairs(s)) != 1 || openPairs(s)[0].String() != "10.0.0.9:22" {
				t.Fatalf("open: %v", openPairs(s))
			}
		})
	}
}

func TestVMUpgradeChecksAgainstWhatRuns(t *testing.T) {
	e, f, _ := networkVM(t)
	dns(e, "10.0.0.5")
	if code, _, errs := runVMCmd(e, nil, "egress", "add", "git.corp:443"); code != 0 {
		t.Fatal(errs)
	}
	// A proxy set afterwards waits for a restart, so the check may not count it yet.
	dns(e, "10.0.0.7")
	if code, _, errs := runVMCmd(e, nil, "set", "proxy", "http://proxy.corp:3128"); code != 0 {
		t.Fatal(errs)
	}
	var checks []string
	f.hook = func(line string) {
		if p := strings.Fields(line); p[0] == "copy" {
			b, _ := os.ReadFile(p[1]) //nolint:gosec // the fake reads the file the code under test copies
			for _, l := range strings.Split(string(b), "\n") {
				if strings.HasPrefix(l, "EXPECTED_HOSTS=") {
					checks = append(checks, l)
				}
			}
		}
	}
	if code, _, errs := runVMCmd(e, nil, "upgrade", "--control-plane-bin", e.settingsPath); code != 0 {
		t.Fatal(errs)
	}
	if len(checks) == 0 {
		t.Fatal("no check script was sent")
	}
	for _, c := range checks {
		if c != `EXPECTED_HOSTS="10.0.0.5:443"` {
			t.Errorf("check expects %s", c)
		}
	}
	if s, _ := e.load(); len(s.Pending()) != 1 || s.Pending()[0] != "proxy" {
		t.Errorf("pending %v", s.Pending())
	}
}

func TestVMStartWarnsOnDNSChangeAndRefusesOwnAddress(t *testing.T) {
	e, f, _ := networkVM(t)
	dns(e, "10.0.0.5")
	if code, _, errs := runVMCmd(e, nil, "egress", "add", "git.corp:443"); code != 0 {
		t.Fatal(errs)
	}
	f.status = "Stopped"
	dns(e, "10.0.0.9")
	code, out, errs := runVMCmd(e, nil, "start")
	yaml, _ := os.ReadFile(filepath.Join(e.instanceDir(), "lima.yaml"))
	if code != 0 || !strings.Contains(out, "egress refresh") || !strings.Contains(string(yaml), "10.0.0.5 . 443") || strings.Contains(string(yaml), "10.0.0.9") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if s, _ := e.load(); s.Applied.Network.Unconfirmed || len(s.Pending()) != 0 {
		t.Fatalf("a finished start must confirm the list: %+v", s.Applied.Network)
	}
	f.status = "Stopped"
	e.ownAddrs = func() ([]netip.Addr, error) { return []netip.Addr{netip.MustParseAddr("10.0.0.5")}, nil }
	if code, _, _ := runVMCmd(e, nil, "start"); code == 0 || f.status == "Running" {
		t.Fatal("started with this computer's own address open")
	}
}

func TestVMProxyCredentialsStayPrivate(t *testing.T) {
	const pw = "hunter2pw"
	e, _, _ := networkVM(t)
	dns(e, "10.0.0.7")
	code, out, errs := runVMCmd(e, nil, "set", "proxy", "http://me:"+pw+"@proxy.corp:3128")
	if code == 0 || strings.Contains(out+errs, pw) {
		t.Fatalf("a password argument must be refused without echo: %s%s", out, errs)
	}
	e.secretInput = func(io.Writer) (string, error) { return "http://me:" + pw + "@proxy.corp:3128\n", nil }
	code, out, errs = runVMCmd(e, nil, "set", "proxy", "-")
	if code != 0 {
		t.Fatal(errs)
	}
	_, status, _ := runVMCmd(e, nil, "status", "--json")
	settings, _ := os.ReadFile(e.settingsPath)
	if strings.Contains(out+errs+status+string(settings), pw) {
		t.Fatal("credentials leaked")
	}
	if !strings.Contains(status, `"proxy": "http://proxy.corp:3128"`) || !strings.Contains(status, `"proxy_authenticated": true`) {
		t.Fatalf("status: %s", status)
	}
	if fi, err := os.Stat(vmruntime.ProxyPath(e.dataDir)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("proxy file: %v %v", fi, err)
	}
	if code, _, errs := runVMCmd(e, nil, "set", "proxy", "off"); code != 0 || exists(vmruntime.ProxyPath(e.dataDir)) {
		t.Fatalf("off: %d %s", code, errs)
	}
}

func TestVMInitSeedsNetworkButNeverTheHostProxy(t *testing.T) {
	e, _ := testVM(t)
	dns(e, "10.0.0.5")
	env := map[string]string{"HTTP_PROXY": "http://hostonly.corp:1", "HTTPS_PROXY": "http://hostonly.corp:1", "APP_VM_PRIVATE_HOSTS": "git.corp:443"}
	if code, _, errs := runVMCmd(e, env, "init", "--no-start"); code != 0 {
		t.Fatal(errs)
	}
	s, _ := e.load()
	yaml, _ := os.ReadFile(filepath.Join(e.dataDir, "levelrail.yaml"))
	if s.Proxy != nil || strings.Contains(string(yaml), "hostonly") || len(s.AllowedPairs()) != 1 {
		t.Fatalf("settings %+v", s)
	}
}

func TestVMUpgradeRestoresPrivateHostsAfterFirewallRestart(t *testing.T) {
	e, f, scripts := networkVM(t)
	dns(e, "10.0.0.5")
	if code, _, errs := runVMCmd(e, nil, "egress", "add", "git.corp:443"); code != 0 {
		t.Fatal(errs)
	}
	f.calls, *scripts = nil, nil
	bin := filepath.Join(t.TempDir(), "cp")
	if err := os.WriteFile(bin, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := runVMCmd(e, nil, "upgrade", "--control-plane-bin", bin); code != 0 {
		t.Fatal(errs)
	}
	calls := strings.Join(f.calls, "\n")
	restart, load := strings.Index(calls, "systemctl restart lr-isolation.service"), strings.Index(calls, "sudo bash /tmp/lr-egress-")
	if restart < 0 || load < restart || len(*scripts) != 1 || !strings.Contains((*scripts)[0], "10.0.0.5 . 443") {
		t.Fatalf("restart=%d load=%d scripts=%d", restart, load, len(*scripts))
	}
}

func TestVMEgressWithoutAGuardOnlyNarrows(t *testing.T) {
	broken := errors.New("no guard")
	for name, brk := range map[string]func(*vmEnv){
		"addresses": func(e *vmEnv) { e.ownAddrs = func() ([]netip.Addr, error) { return nil, broken } },
		"watcher":   func(e *vmEnv) { e.startWatch = func() error { return broken } },
		"watcher is going": func(e *vmEnv) {
			n := 0
			e.startWatch = func() error {
				if n++; n > 1 {
					return broken
				}
				return nil
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, _, scripts := networkVM(t)
			for _, h := range []string{"10.0.0.5:443", "10.0.0.6:443"} {
				if code, _, errs := runVMCmd(e, nil, "egress", "add", h); code != 0 {
					t.Fatal(errs)
				}
			}
			// Stored but not open yet, so it must stay closed while nothing guards the list.
			if err := vmruntime.Update(e.settingsPath, func(s *vmruntime.Settings) error {
				s.PrivateHosts = append(s.PrivateHosts, vmruntime.PrivateHost{Host: "10.0.0.7", Port: 443, Pins: []netip.Addr{netip.MustParseAddr("10.0.0.7")}})
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			brk(e)
			code, _, errs := runVMCmd(e, nil, "egress", "rm", "10.0.0.5:443")
			s, _ := e.load()
			last := (*scripts)[len(*scripts)-1]
			if code == 0 || !strings.Contains(errs, "no guard") || len(openPairs(s)) != 1 || openPairs(s)[0].String() != "10.0.0.6:443" || !strings.Contains(last, "10.0.0.5 . 443") || !strings.Contains(last, "allowed_hosts { 10.0.0.6 . 443 }") {
				t.Fatalf("%d %s open %v\n%s", code, errs, openPairs(s), last)
			}
		})
	}
}

func TestVMWatchStaysForAHostOpenedMeanwhile(t *testing.T) {
	e, f, _ := networkVM(t)
	dns(e, "10.0.0.5")
	record := f.hook
	lists, rounds := 0, 0
	f.hook = func(line string) {
		record(line)
		if strings.HasPrefix(line, "list") {
			if lists++; lists == 1 {
				// Opened after the watcher read the settings of this round.
				if err := vmruntime.Update(e.settingsPath, func(s *vmruntime.Settings) error {
					s.Applied.Network = &vmruntime.AppliedNetwork{Hosts: []netip.AddrPort{netip.MustParseAddrPort("10.0.0.5:443")}}
					return nil
				}); err != nil {
					t.Error(err)
				}
			}
		}
	}
	e.sleep = func(time.Duration) {
		if rounds++; rounds == 3 {
			f.status = "Stopped"
		}
	}
	if code, _, errs := runVMCmd(e, nil, "watch"); code != 0 || rounds != 3 {
		t.Fatalf("the watcher left after %d rounds: %s", rounds, errs)
	}
}

func TestVMEgressUnknownIsNeverAllBlocked(t *testing.T) {
	unconfirmed := vmruntime.Settings{Applied: &vmruntime.Applied{Network: &vmruntime.AppliedNetwork{Unconfirmed: true}}}
	for name, n := range map[string]vmNetworkStatus{
		"unconfirmed":   networkStatus(unconfirmed, true, nil),
		"lookup failed": networkStatus(vmruntime.Settings{}, false, errors.New("limactl")),
	} {
		out := strings.Join(n.lines(), "\n")
		if !n.Unknown || !strings.Contains(out, "unknown") || strings.Contains(out, "blocked") {
			t.Errorf("%s: %s", name, out)
		}
	}
}
