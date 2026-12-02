package store

import (
	"fmt"
	"strconv"
	"strings"
)

// PortSpec renders the port part of an allow entry: "443" or "8000-8100".
func (a ServiceEgressAllow) PortSpec() string {
	if a.PortEnd > a.Port {
		return strconv.Itoa(a.Port) + "-" + strconv.Itoa(a.PortEnd)
	}
	return strconv.Itoa(a.Port)
}

// ValidatePorts checks Port and PortEnd. PortEnd 0 means a single port. maxSpan is the
// dns.egress_max_port_span setting, since each port becomes one ipset member per address.
func (a ServiceEgressAllow) ValidatePorts(maxSpan int) error {
	if a.Port < 1 || a.Port > 65535 {
		return fmt.Errorf("port must be between 1 and 65535")
	}
	if a.PortEnd == 0 {
		return nil
	}
	if a.PortEnd < a.Port || a.PortEnd > 65535 {
		return fmt.Errorf("port range end must be between the start port and 65535")
	}
	if a.PortEnd-a.Port+1 > maxSpan {
		return fmt.Errorf("port range covers more than %d ports", maxSpan)
	}
	return nil
}

// ParseEgressPortSpec parses "443" or "8000-8100" into a start and end (end 0 for a single port).
func ParseEgressPortSpec(s string, maxSpan int) (port, portEnd int, err error) {
	lo, hi, isRange := strings.Cut(s, "-")
	if port, err = strconv.Atoi(lo); err != nil {
		return 0, 0, fmt.Errorf("port %q is not a number or a range", s)
	}
	if isRange {
		if portEnd, err = strconv.Atoi(hi); err != nil {
			return 0, 0, fmt.Errorf("port %q is not a number or a range", s)
		}
	}
	if err := (ServiceEgressAllow{Port: port, PortEnd: portEnd}).ValidatePorts(maxSpan); err != nil {
		return 0, 0, err
	}
	return port, portEnd, nil
}
