package store

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

const (
	egressMaxPortSpanEnv     = "LEVELRAIL_EGRESS_MAX_PORT_SPAN"
	egressDefaultMaxPortSpan = 1024
)

// EgressMaxPortSpan is the widest port range one allow entry may cover. Each port becomes
// one ipset member per resolved address, so the cap keeps the set small.
func EgressMaxPortSpan() int {
	if n, err := strconv.Atoi(os.Getenv(egressMaxPortSpanEnv)); err == nil && n >= 1 {
		return n
	}
	return egressDefaultMaxPortSpan
}

// PortSpec renders the port part of an allow entry: "443" or "8000-8100".
func (a ServiceEgressAllow) PortSpec() string {
	if a.PortEnd > a.Port {
		return strconv.Itoa(a.Port) + "-" + strconv.Itoa(a.PortEnd)
	}
	return strconv.Itoa(a.Port)
}

// ValidatePorts checks Port and PortEnd. PortEnd 0 means a single port.
func (a ServiceEgressAllow) ValidatePorts() error {
	if a.Port < 1 || a.Port > 65535 {
		return fmt.Errorf("port must be between 1 and 65535")
	}
	if a.PortEnd == 0 {
		return nil
	}
	if a.PortEnd < a.Port || a.PortEnd > 65535 {
		return fmt.Errorf("port range end must be between the start port and 65535")
	}
	if span := EgressMaxPortSpan(); a.PortEnd-a.Port+1 > span {
		return fmt.Errorf("port range covers more than %d ports", span)
	}
	return nil
}

// ParseEgressPortSpec parses "443" or "8000-8100" into a start and end (end 0 for a single port).
func ParseEgressPortSpec(s string) (port, portEnd int, err error) {
	lo, hi, isRange := strings.Cut(s, "-")
	if port, err = strconv.Atoi(lo); err != nil {
		return 0, 0, fmt.Errorf("port %q is not a number or a range", s)
	}
	if isRange {
		if portEnd, err = strconv.Atoi(hi); err != nil {
			return 0, 0, fmt.Errorf("port %q is not a number or a range", s)
		}
	}
	if err := (ServiceEgressAllow{Port: port, PortEnd: portEnd}).ValidatePorts(); err != nil {
		return 0, 0, err
	}
	return port, portEnd, nil
}
