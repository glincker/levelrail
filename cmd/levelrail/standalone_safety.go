package main

import (
	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/standalone"
)

// standaloneSafety lists this instance's own listeners: a standalone domain
// may target the dashboard or agent port only after explicit confirmation,
// and never the ingress admin API.
func standaloneSafety() api.StandaloneSafety {
	ports := []standalone.ControlPort{
		{Port: ingressPortFromAddr(httpAddr()), Label: "dashboard and API"},
		{Port: ingressPortFromAddr(agentAddr()), Label: "agent gRPC listener"},
	}
	// The managed admin endpoint is a socket without a port; only a configured address has one to block.
	if port := ingressPortFromAddr(ingressAdminAddr()); port > 0 {
		ports = append([]standalone.ControlPort{{Port: port, Label: "ingress admin API", AlwaysBlock: true}}, ports...)
	}
	return api.StandaloneSafety{
		ControlPorts: ports,
		IngressPorts: []int{ingressPortFromAddr(ingressHTTPAddr()), ingressPortFromAddr(ingressHTTPSAddr())},
	}
}
