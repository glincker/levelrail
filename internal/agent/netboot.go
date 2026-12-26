package agent

import (
	"net"
	"net/netip"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/nodepreflight"
)

// Docker names user networks br-<12 hex>; other br- bridges are the operator's own.
var dockerBridge = regexp.MustCompile(`^br-[0-9a-f]{12}$`)

type hostInterface struct {
	name  string
	addrs []string
}

func readNetBoot(read func(string) ([]byte, error), goos string, list func() ([]hostInterface, error), now time.Time) *nodepreflight.NetBoot {
	// ref: ea5e499e27e8
	var n nodepreflight.NetBoot
	if goos == "linux" {
		if raw, err := read("/proc/stat"); err == nil {
			n.BootUnixSeconds = parseBootTime(string(raw))
		}
	}
	if ifs, err := list(); err == nil {
		n.Interfaces = hostAddresses(ifs, inContainer(read))
	}
	return n.Sanitized(now)
}

func parseBootTime(stat string) int64 {
	for _, line := range strings.Split(stat, "\n") {
		if v, ok := strings.CutPrefix(line, "btime "); ok {
			s, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			if err != nil {
				return 0
			}
			return s
		}
	}
	return 0
}

func inContainer(read func(string) ([]byte, error)) bool {
	for _, marker := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := read(marker); err == nil {
			return true
		}
	}
	return false
}

func containerPlumbing(name string) bool {
	return strings.HasPrefix(name, "veth") || name == "docker0" || name == "docker_gwbridge" || dockerBridge.MatchString(name)
}

// hostAddresses skips Docker's own interfaces. A containerized agent that sees none
// of them has its own network namespace, so the host's addresses are unknown.
func hostAddresses(ifs []hostInterface, containerized bool) []nodepreflight.NetworkInterface {
	var (
		out      []nodepreflight.NetworkInterface
		seesHost bool
	)
	for _, i := range ifs {
		if containerPlumbing(i.name) {
			seesHost = true
			continue
		}
		out = append(out, nodepreflight.NetworkInterface{Name: i.name, Addresses: i.addrs})
	}
	if containerized && !seesHost {
		return nil
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	return out
}

func systemInterfaces() ([]hostInterface, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	out := make([]hostInterface, 0, len(ifs))
	for _, i := range ifs {
		if i.Flags&net.FlagLoopback != 0 || i.Flags&net.FlagUp == 0 {
			continue
		}
		h := hostInterface{name: i.Name}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if p, err := netip.ParsePrefix(a.String()); err == nil {
				h.addrs = append(h.addrs, p.Addr().String())
			}
		}
		sort.Strings(h.addrs)
		out = append(out, h)
	}
	return out, nil
}

func hostNetBoot(goos string) *nodepreflight.NetBoot {
	return readNetBoot(os.ReadFile, goos, systemInterfaces, time.Now())
}

func netBootToPB(n *nodepreflight.NetBoot, out *agentpb.OnboardingReport) {
	if n == nil {
		return
	}
	out.BootUnixSeconds = n.BootUnixSeconds
	for _, i := range n.Interfaces {
		out.Interfaces = append(out.Interfaces, &agentpb.NetworkInterface{Name: i.Name, Addresses: i.Addresses})
	}
}

func netBootFromPB(p *agentpb.OnboardingReport) *nodepreflight.NetBoot {
	n := nodepreflight.NetBoot{BootUnixSeconds: p.GetBootUnixSeconds()}
	for _, i := range p.GetInterfaces() {
		n.Interfaces = append(n.Interfaces, nodepreflight.NetworkInterface{Name: i.GetName(), Addresses: i.GetAddresses()})
	}
	return n.Sanitized(time.Now())
}
