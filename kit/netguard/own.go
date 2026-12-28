package netguard

import (
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
)

// AllowServerAddressEnv lets outbound requests reach this server's own addresses.
const AllowServerAddressEnv = "APP_OUTBOUND_ALLOW_SERVER_ADDRESS"

// publicHostEnv covers a public address that is NATed and so on no interface.
const publicHostEnv = "APP_PUBLIC_HOST"

// interfaceAddrs is replaced by tests.
var interfaceAddrs = net.InterfaceAddrs

// serverAddress reports whether addr is this server's: a firewall that hides a port from
// outside does not filter a dial the server makes to itself.
func serverAddress(addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")
	if v4, ok := embeddedIPv4(addr); ok {
		addr = v4
	}
	if ip, err := netip.ParseAddr(strings.TrimSpace(os.Getenv(publicHostEnv))); err == nil && ip.Unmap() == addr {
		return true
	}
	addrs, err := interfaceAddrs()
	if err != nil {
		return false
	}
	return slices.ContainsFunc(addrs, func(a net.Addr) bool {
		n, ok := a.(*net.IPNet)
		if !ok {
			return false
		}
		ip, ok := netip.AddrFromSlice(n.IP)
		return ok && ip.Unmap() == addr
	})
}

// isOwnAddress is serverAddress unless the operator allowed it. Internal ranges are left to
// IsBlocked and its opt-ins.
func isOwnAddress(addr netip.Addr) bool {
	return !IsBlocked(addr) && !Allowed(AllowServerAddressEnv) && serverAddress(addr)
}
