package runtimesettings

import (
	"fmt"
	"net/netip"
)

// LAN domain settings. The feature is off while ingress.lan_domain is empty.
const (
	KeyIngressLANDomain  = "ingress.lan_domain"
	KeyIngressLANAddress = "ingress.lan_address"
)

// Shared address space (RFC 6598), used by overlay networks such as Tailscale.
var cgnatPrefix = netip.MustParsePrefix("100.64.0.0/10")

// IsLANAddress reports whether s is an IPv4 address only reachable on a private network.
func IsLANAddress(s string) bool {
	// ref: 077413f8985a
	a, err := netip.ParseAddr(s)
	return err == nil && a.Is4() && (a.IsPrivate() || cgnatPrefix.Contains(a))
}

func lanAddressCheck(canonical string) error {
	if canonical == "" || IsLANAddress(canonical) {
		return nil
	}
	return fmt.Errorf("%q is not a private IPv4 address such as 192.168.1.10", canonical)
}

func init() {
	Register(Definition{
		Key: KeyIngressLANDomain, Category: CategoryNetworking, Kind: KindString, Default: "",
		Env: "APP_INGRESS_LAN_DOMAIN", Apply: ApplyLive, CheckValue: previewDomainCheck,
		Title:       "LAN domain",
		Description: "A subdomain (for example home.example.com) whose names resolve to this server's private address and share one wildcard certificate issued over DNS-01, so no port needs to be open to the internet. Empty turns the feature off.",
	})
	Register(Definition{
		Key: KeyIngressLANAddress, Category: CategoryNetworking, Kind: KindString, Default: "",
		Env: "APP_INGRESS_LAN_ADDRESS", Apply: ApplyLive, CheckValue: lanAddressCheck,
		Title:       "LAN address",
		Description: "The private IPv4 address that LAN domain records point at. Empty detects it from this host's network interfaces.",
	})
}
