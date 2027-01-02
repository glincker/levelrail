package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Shows the compose networks an app declares and whether its containers joined them.
func runAppsNetworks(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 9007f51cb2ef
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps networks", "print the networks as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps networks <name> [flags]\n\nShows the compose networks an app declares (subnet, aliases, address),\nwhether its running containers joined them, and why one is blocked.\n\nFlags:\n", prog))

	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps networks", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}

	networks, err := client.ListAppNetworks(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list networks for app %q: %w", name, err))
	}
	return writeResult(stdout, stderr, of, networks, func() { printAppNetworksHuman(stdout, networks) })
}

func printAppNetworksHuman(out io.Writer, networks apiclient.AppNetworks) {
	if len(networks.Networks) == 0 {
		_, _ = fmt.Fprintln(out, "no declared networks")
		return
	}
	_, _ = fmt.Fprintf(out, "%-20s  %-8s  %-18s  %-15s  %-20s  %s\n", "NETWORK", "STATUS", "SUBNET", "ADDRESS", "ALIASES", "CONTAINERS")
	for _, n := range networks.Networks {
		joined := make([]string, 0, len(n.Attachments))
		for _, a := range n.Attachments {
			if a.Detached {
				joined = append(joined, a.Container+" (not joined)")
				continue
			}
			joined = append(joined, a.Container+"="+a.IP)
		}
		_, _ = fmt.Fprintf(out, "%-20s  %-8s  %-18s  %-15s  %-20s  %s\n", n.Name, n.Status,
			cmp.Or(n.Subnet, "-"), cmp.Or(n.IPv4Address, "-"), cmp.Or(strings.Join(n.Aliases, ","), "-"), cmp.Or(strings.Join(joined, ","), "-"))
	}
	if networks.BlockedReason != "" {
		_, _ = fmt.Fprintf(out, "\nBlocked: %s\n", networks.BlockedReason)
	}
}
