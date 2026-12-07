package main

import (
	"net"
	"slices"
	"strconv"
)

// tunnelOriginPorts keeps the ports of listeners the tunnel connector could reach.
func tunnelOriginPorts(addrs ...string) []int {
	// ref: 42925b7c54cc
	var ports []int
	for _, addr := range addrs {
		if !httpAddrExposed(addr) {
			continue
		}
		_, p, err := net.SplitHostPort(addr)
		if err != nil {
			continue
		}
		if n, err := strconv.Atoi(p); err == nil && n > 0 && !slices.Contains(ports, n) {
			ports = append(ports, n)
		}
	}
	return ports
}
