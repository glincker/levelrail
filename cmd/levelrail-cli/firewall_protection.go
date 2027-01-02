package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runFirewallProtection implements "firewall protection": one view of what guards the install.
func runFirewallProtection(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 1f9d197e2bd0
	label := "firewall protection"
	usage := fmt.Sprintf("Usage:\n  %s %s [flags]\n%s", prog, label, commonFlagsHelp)
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	p, err := c.client.GetFirewallProtection(context.Background())
	if err != nil {
		return c.fail(fmt.Errorf("%s: %w", label, err))
	}
	return c.render(p, func() { printFirewallProtection(stdout, p) })
}

func printFirewallProtection(out io.Writer, p apiclient.FirewallProtection) {
	onOff := map[bool]string{true: "on", false: "off"}
	h := p.HostFirewall
	host := "not supported on this host"
	if h.Supported {
		host = onOff[h.Active]
		if h.Backend != "" {
			host += " (" + h.Backend + ")"
		}
	}
	_, _ = fmt.Fprintf(out, "host firewall:   %s\n", host)
	_, _ = fmt.Fprintf(out, "rules enabled:   %d\n", p.RulesEnabled)
	_, _ = fmt.Fprintf(out, "bot protection:  %s\n", onOff[p.BotProtection])
	_, _ = fmt.Fprintf(out, "automatic bans:  %s\n", onOff[p.AutoBans])
	_, _ = fmt.Fprintf(out, "attack mode:     %s\n", onOff[p.AttackMode])
	_, _ = fmt.Fprintf(out, "open ports:      %d\n", p.OpenPorts)
}
