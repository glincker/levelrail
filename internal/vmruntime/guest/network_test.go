package guest

import (
	"net/netip"
	"strings"
	"testing"
)

func networkOptions() Options {
	o := DefaultOptions()
	o.Network = Network{Allowed: []netip.AddrPort{netip.MustParseAddrPort("10.0.0.5:443")}, ProxyURL: NewSecret("http://u:pw123@proxy.corp:3128"), NoProxy: []string{".corp"}}
	return o
}

func TestBaselineFirewallHoldsNoException(t *testing.T) {
	plain, err := EgressRules(DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	named, err := EgressRules(networkOptions())
	if err != nil {
		t.Fatal(err)
	}
	// The file loaded at boot never carries a host, so a removed one cannot come back from disk.
	if plain != named || strings.Contains(plain, "elements") {
		t.Fatal("the boot rules must not depend on the allowed hosts")
	}
	for _, chain := range []string{"chain forward", "chain output"} {
		body := plain[strings.Index(plain, chain):]
		at := func(s string) int { return strings.Index(body, s) }
		if r, e, a, d := at("@revoked_hosts drop"), at("ct state established"), at("@allowed_hosts accept"), at("ip daddr 192.168.5.2 drop"); r < 0 || r >= e || e >= a || a >= d {
			t.Errorf("%s order: revoked=%d established=%d allowed=%d drop=%d", chain, r, e, a, d)
		}
	}
	script, err := ProvisionScript(DefaultOptions(), Sidecar{})
	if err != nil {
		t.Fatal(err)
	}
	for _, no := range []string{"add element", "HTTP_PROXY=", "Acquire::"} {
		if strings.Contains(script, no) {
			t.Errorf("default script contains %q", no)
		}
	}
}

func TestProvisionOpensNetworkBeforeTheFirstDownload(t *testing.T) {
	o := networkOptions()
	script, err := ProvisionScript(o, Sidecar{})
	if err != nil {
		t.Fatal(err)
	}
	apt := strings.Index(script, "apt-get update")
	for _, want := range []string{"HTTPS_PROXY=http://u:pw123@", ".localhost,169.254.0.0/16,", "Acquire::https::Proxy", "update-ca-certificates", "allowed_hosts { 10.0.0.5 . 443 }"} {
		if i := strings.Index(script, want); i < 0 || i > apt {
			t.Errorf("%q at %d must come before the first download at %d", want, i, apt)
		}
	}
	if strings.LastIndex(script, "allowed_hosts { 10.0.0.5") < strings.Index(script, "systemctl restart "+IsolationUnit) {
		t.Error("the list must be loaded again after the firewall restart")
	}
	// Tracing goes to the boot log, so it must be off for as long as the credentials are on screen.
	off, on := strings.Index(script, "{ set +x; }"), strings.Index(script, "\nset -x\n")
	if first, last := strings.Index(script, "pw123"), strings.LastIndex(script, "pw123"); off < 0 || off > first || on < last {
		t.Errorf("trace off=%d first=%d last=%d on=%d", off, first, last, on)
	}
	files, err := Files(o, Sidecar{})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.Contains(f.Content, "pw123") {
			t.Errorf("%s holds the proxy credentials", f.Path)
		}
	}
	if _, err := UserData(o, Sidecar{}); err == nil {
		t.Error("cloud-init user data must not carry these settings")
	}
}

func TestNetworkOptionsAreCheckedAtRender(t *testing.T) {
	for name, n := range map[string]Network{
		"gateway":     {Allowed: []netip.AddrPort{netip.MustParseAddrPort("192.168.5.2:22")}},
		"loopback":    {Allowed: []netip.AddrPort{netip.MustParseAddrPort("127.0.0.1:80")}},
		"metadata":    {Allowed: []netip.AddrPort{netip.MustParseAddrPort("169.254.169.254:80")}},
		"ipv6":        {Allowed: []netip.AddrPort{netip.MustParseAddrPort("[fd00::1]:80")}},
		"port":        {Allowed: []netip.AddrPort{netip.MustParseAddrPort("10.0.0.5:0")}},
		"proxy break": {ProxyURL: NewSecret("http://p:1\nLR_EOF_PROXY\nid")},
		"no proxy":    {NoProxy: []string{"a\nb"}},
		"ca":          {CACerts: []string{"LR_EOF_CA\nid\n"}},
	} {
		o := DefaultOptions()
		o.Network = n
		if _, err := ProvisionScript(o, Sidecar{}); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	o := networkOptions()
	if _, err := ApplyAllowedScript(o, o.Network.Allowed); err == nil {
		t.Error("a pair cannot be allowed and revoked")
	}
}
