package runtimesettings

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// KeyFirewallSSHPorts lists the SSH ports the host firewall switch must keep open.
const KeyFirewallSSHPorts = "firewall.ssh_ports"

const maxFirewallSSHPorts = 16

func portCheck(item string) error {
	// ref: 082336748d20
	if p, err := strconv.Atoi(item); err != nil || p < 1 || p > 65535 || strconv.Itoa(p) != item {
		return fmt.Errorf("%q must be a port from 1 to 65535", item)
	}
	return nil
}

// An empty list would let the firewall lock SSH out.
func sshPortListCheck(canonical string) error {
	switch n := len(listOf(canonical)); {
	case n == 0:
		return errors.New("list at least one SSH port, or the firewall could lock you out")
	case n > maxFirewallSSHPorts:
		return fmt.Errorf("at most %d ports are allowed, got %d", maxFirewallSSHPorts, n)
	}
	return nil
}

// sshPortsFromEnv keeps the valid ports of a comma separated value, and errors when none is left.
func sshPortsFromEnv(raw string) (string, error) {
	var ports []string
	for _, part := range strings.Split(raw, ",") {
		if part = strings.TrimSpace(part); portCheck(part) == nil {
			ports = append(ports, part)
		}
	}
	if len(ports) == 0 {
		return "", errors.New("no valid port")
	}
	b, err := json.Marshal(ports)
	if err != nil {
		return "", fmt.Errorf("encode ports: %w", err)
	}
	return string(b), nil
}

func init() {
	Register(Definition{
		Key: KeyFirewallSSHPorts, Category: CategorySecurity, Kind: KindStringList, Default: "22",
		Env: "APP_FIREWALL_SSH_PORTS", Apply: ApplyLive, Risk: RiskWeakensSecurity, ReplaceIsWeaker: true,
		EnvConvert: sshPortsFromEnv, CheckItem: portCheck, CheckValue: sshPortListCheck,
		Title:       "Firewall: SSH ports",
		Description: "TCP ports SSH listens on, which the host firewall switch keeps open and no app or restriction may take. Add the new port before you move SSH, and remove the old one after. Every change asks for confirmation, because a wrong port can lock you out. An active firewall gets the new ports the next time it is turned on.",
	})
}
