package api

import (
	"net"
	"testing"
)

func TestIPKindVia(t *testing.T) {
	cases := []struct{ host, kind, via string }{
		{"192.168.1.20", accessKindLAN, viaIP},
		{"100.64.0.1", accessKindLAN, viaTailnet},
		{"100.127.255.254", accessKindLAN, viaTailnet},
		{"100.128.0.1", accessKindPublic, viaIP},
		{"203.0.113.7", accessKindPublic, viaIP},
		{"host.example.com", accessKindPublic, viaIP},
	}
	for _, c := range cases {
		if kind, via := ipKindVia(c.host); kind != c.kind || via != c.via {
			t.Errorf("%s: got %s/%s want %s/%s", c.host, kind, via, c.kind, c.via)
		}
	}
}

func TestHostPortAddressesTailnetNeverPublic(t *testing.T) {
	got := hostPortAddresses(3333, true, "0.0.0.0", []net.IP{net.ParseIP("100.101.1.2").To4()}, "100.101.1.3", true)
	for _, a := range got {
		if a.Kind == accessKindPublic {
			t.Fatalf("tailnet row labelled public: %+v", a)
		}
	}
}

func TestDomainVia(t *testing.T) {
	cases := []struct{ host, want string }{
		{"web.apps.example.com", viaAppsDomain},
		{"web.home.example.com", viaLANDomain},
		{"web.local", viaLANName},
		{"web.localhost", viaLocalhost},
		{"box.tail1234.ts.net", viaTailnet},
		{"shop.example.org", viaCustomDomain},
	}
	for _, c := range cases {
		if got := domainVia(c.host, "apps.example.com", "home.example.com"); got != c.want {
			t.Errorf("%s: got %s want %s", c.host, got, c.want)
		}
	}
}

func TestNextAction(t *testing.T) {
	lan := appAccessAddress{Kind: accessKindLAN, URL: "http://192.168.1.20:3333", Via: viaIP}
	auto := appAccessAddress{Kind: accessKindDomain, Via: viaAutoDNS}
	own := appAccessAddress{Kind: accessKindDomain, Via: viaCustomDomain}
	cases := []struct {
		name string
		in   nextActionInput
		want string
	}{
		{"stopped", nextActionInput{Addresses: []appAccessAddress{own}}, nextStartApp},
		{"has domain", nextActionInput{Running: true, Addresses: []appAccessAddress{own}}, ""},
		{"vps without base", nextActionInput{Running: true, PublicServer: true, Addresses: []appAccessAddress{auto}}, nextSetAppsDomain},
		{"vps with base", nextActionInput{Running: true, PublicServer: true, HasBase: true}, nextAddDomain},
		{"tunnel", nextActionInput{Running: true, TunnelOn: true, Addresses: []appAccessAddress{lan}}, nextPublishTunnel},
		{"home", nextActionInput{Running: true, Addresses: []appAccessAddress{lan}}, ""},
		{"home closed", nextActionInput{Running: true, Addresses: []appAccessAddress{{Kind: accessKindLAN, ReachableHint: hintBoundLocalhost}}}, nextOpenOnNetwork},
		{"remote with auto name", nextActionInput{Running: true, RemoteNode: true, Addresses: []appAccessAddress{auto}}, ""},
		{"nothing", nextActionInput{Running: true}, nextAddDomain},
		{"lan name skipped", nextActionInput{Running: true, PublicServer: true, LANNameSkipped: true}, nextTurnOnNames},
		{"own domain beats skipped lan name", nextActionInput{Running: true, LANNameSkipped: true, Addresses: []appAccessAddress{own}}, ""},
	}
	for _, c := range cases {
		if got := nextAction(c.in); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}
