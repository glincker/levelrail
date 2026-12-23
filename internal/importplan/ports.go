package importplan

import (
	"fmt"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/spec"
)

// routedTCP is the container port ingress routes: the first TCP one not listed for publishing.
func routedTCP(ports []PortMapping, listed []int) int {
	for _, p := range ports {
		if p.Protocol != spec.PortProtocolUDP && !slices.Contains(listed, p.Container) {
			return p.Container
		}
	}
	return 0
}

// applyPorts records what each mapping will really do and warns about every one not honoured.
func applyPorts(p *DeploymentPlan) {
	for i := range p.Services {
		s := &p.Services[i]
		switch {
		case len(s.Ports) == 0:
		case p.Deploy == DeployApp:
			p.Warnings = append(p.Warnings, appPorts(s)...)
		case p.Deploy == DeployCompose:
			p.Warnings = append(p.Warnings, stackPorts(s, p.Source == SourceDockerRun)...)
		}
	}
}

// appPorts pins the routed port's host number and publishes the other mappings that name one.
func appPorts(s *ServicePlan) []Warning {
	var sent, dropped []string
	for _, m := range s.Ports {
		udp := m.Protocol == spec.PortProtocolUDP
		switch {
		case !udp && m.Container == s.Port && s.HostPort == 0:
			if m.Host == 0 {
				continue
			}
			s.HostPort = m.Host
		case m.Host == 0:
			dropped = append(dropped, portName(m))
			continue
		default:
			pp := spec.PublishedPort{ContainerPort: m.Container, HostPort: m.Host, Protocol: spec.PortProtocolTCP, Bind: spec.PortBindPrivate}
			if udp {
				pp.Protocol, pp.Bind = spec.PortProtocolUDP, ""
			}
			s.PublishedPorts = append(s.PublishedPorts, pp)
		}
		sent = append(sent, fmt.Sprintf("%d to %s", m.Host, portName(m)))
	}
	return portWarnings(sent, dropped, "Use -p HOST:CONTAINER, or make it a Compose app and list the port in x-levelrail-published-ports.")
}

// stackPorts follows the Compose deploy: first TCP port routed, listed TCP and all UDP published.
func stackPorts(s *ServicePlan, generated bool) []Warning {
	routed := routedTCP(s.Ports, s.publishedTCP)
	if generated {
		for _, m := range s.Ports {
			if m.Protocol != spec.PortProtocolUDP && m.Container != routed && m.Host > 0 && !slices.Contains(s.publishedTCP, m.Container) {
				s.publishedTCP = append(s.publishedTCP, m.Container)
			}
		}
	}
	var sent, dropped []string
	var out []Warning
	done := map[int]bool{}
	for _, m := range s.Ports {
		udp := m.Protocol == spec.PortProtocolUDP
		listed := !udp && slices.Contains(s.publishedTCP, m.Container)
		switch {
		case (udp || listed && !done[m.Container]) && m.Host > 0:
			done[m.Container] = done[m.Container] || listed
			sent = append(sent, fmt.Sprintf("%d to %s", m.Host, portName(m)))
		case !udp && m.Container == routed && !done[m.Container]:
			done[m.Container] = true
			if m.Host > 0 {
				out = append(out, Warning{Code: "host_port", Message: fmt.Sprintf("%s: host port %d is not applied; a Compose app reaches container port %d through ingress only", s.Name, m.Host, m.Container)})
			}
		default:
			name := portName(m)
			if m.Host > 0 {
				name = fmt.Sprintf("%d to %s", m.Host, name)
			}
			dropped = append(dropped, name)
		}
	}
	fix := "In this Compose app give each a host port in ports and list TCP container ports in x-levelrail-published-ports."
	return append(out, portWarnings(sent, dropped, fix)...)
}

// composePorts renders mappings, leaving out those a Compose deploy would reject.
func composePorts(s ServicePlan) []string {
	var out []string
	seen := map[int]bool{}
	for _, m := range s.Ports {
		udp := m.Protocol == spec.PortProtocolUDP
		if udp && m.Host == 0 || !udp && seen[m.Container] && slices.Contains(s.publishedTCP, m.Container) {
			continue
		}
		v := fmt.Sprintf("%d", m.Container)
		if m.Host > 0 {
			v = fmt.Sprintf("%d:%d", m.Host, m.Container)
		}
		if udp {
			v += "/udp"
		} else {
			seen[m.Container] = true
		}
		out = append(out, v)
	}
	return out
}

func portName(m PortMapping) string {
	proto := m.Protocol
	if proto == "" {
		proto = spec.PortProtocolTCP
	}
	return fmt.Sprintf("%d/%s", m.Container, proto)
}

func portWarnings(sent, dropped []string, fix string) []Warning {
	var out []Warning
	if len(sent) > 0 {
		out = append(out, Warning{Code: "published_ports", Message: "published on the server's loopback address only: " + strings.Join(sent, ", ")})
	}
	if len(dropped) > 0 {
		out = append(out, Warning{Code: "extra_ports", Message: "not published: " + strings.Join(dropped, ", ") + ". " + fix})
	}
	return out
}
