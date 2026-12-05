package modedetect

import (
	"net"
	"net/netip"
	"os"
	"strings"
)

// Virtual interfaces say nothing about where the machine sits.
var virtualPrefixes = []string{"docker", "br-", "veth", "virbr", "cni", "flannel", "cali", "cilium", "wg", "tailscale", "utun", "lr"}

// Firmware strings cloud providers set. Read from the local DMI table, never from a metadata service.
var cloudVendors = []string{"amazon ec2", "google", "digitalocean", "hetzner", "oraclecloud", "linode", "akamai", "vultr", "scaleway", "upcloud", "alibaba cloud", "openstack", "7783-7084-3265-9085-8269-3286-77"}

var dmiFiles = []string{"/sys/class/dmi/id/sys_vendor", "/sys/class/dmi/id/product_name", "/sys/class/dmi/id/chassis_asset_tag"}

var (
	homeRange = netip.MustParsePrefix("192.168.0.0/16")
	cgnat     = netip.MustParsePrefix("100.64.0.0/10")
)

// Interface is one network interface name with its addresses.
type Interface struct {
	Name  string
	Addrs []netip.Addr
}

// HostInterfaces reads the local interface table.
func HostInterfaces() []Interface {
	// ref: 109e881fb653
	list, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []Interface
	for _, i := range list {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		item := Interface{Name: i.Name}
		for _, a := range addrs {
			if p, err := netip.ParsePrefix(a.String()); err == nil {
				item.Addrs = append(item.Addrs, p.Addr().Unmap())
			}
		}
		out = append(out, item)
	}
	return out
}

func virtual(name string) bool {
	for _, p := range virtualPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// Network fills the address facts. Only IPv4 counts: home machines often hold public IPv6.
func (f *Facts) Network(ifaces []Interface) {
	home, other := false, false
	for _, i := range ifaces {
		if virtual(i.Name) {
			continue
		}
		for _, a := range i.Addrs {
			switch {
			case !a.Is4() || !a.IsGlobalUnicast() || cgnat.Contains(a):
			case homeRange.Contains(a):
				home = true
			case a.IsPrivate():
				other = true
			default:
				f.PublicIPv4 = true
			}
		}
	}
	f.HomeLAN = home && !other && !f.PublicIPv4
}

// Firmware fills CloudHost from the DMI files, read with read (nil means os.ReadFile).
func (f *Facts) Firmware(read func(string) ([]byte, error)) {
	if read == nil {
		read = os.ReadFile
	}
	for _, p := range dmiFiles {
		raw, err := read(p)
		if err != nil {
			continue
		}
		v := strings.ToLower(string(raw))
		for _, vendor := range cloudVendors {
			if strings.Contains(v, vendor) {
				f.CloudHost = true
				return
			}
		}
	}
}
