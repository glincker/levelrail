package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func networkPortsUsage(prog string) string {
	// ref: 8cec8cffb3f9
	return fmt.Sprintf(`Usage:
  %[1]s network-devices ports [status|open|close] [--yes] [flags]

status shows the router forwards. open asks the router to forward the web ports
(prints the plan without --yes). close removes them.
`, prog)
}

func runNetworkPorts(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var yes bool
	return runAPICmd(prog, apiCmd{label: "network-devices ports", usage: networkPortsUsage, args: 1,
		setup: func(fs *flag.FlagSet) { fs.BoolVar(&yes, "yes", false, "apply instead of previewing") },
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			var got apiclient.PortMapping
			var err error
			switch pos[0] {
			case "status":
				got, err = c.GetPortMapping(ctx)
			case "open":
				got, err = c.SetPortMapping(ctx, yes)
			case "close":
				got, err = c.DeletePortMapping(ctx)
			default:
				return nil, nil, newValidationError("unknown action %q: use status, open or close", pos[0])
			}
			if err != nil {
				return nil, nil, err
			}
			return got, func(w io.Writer) { printPortMapping(w, got) }, nil
		}}, args, stdout, stderr, lookupEnv)
}

func printPortMapping(w io.Writer, got apiclient.PortMapping) {
	if got.Enabled {
		_, _ = fmt.Fprintf(w, "forwarding %v to %s over %s\n", got.Ports, got.InternalIP, got.Method)
	} else {
		_, _ = fmt.Fprintf(w, "off. wanted %v to %s\n", got.Wanted, got.InternalIP)
	}
	if got.Found != "" && !got.Applied {
		_, _ = fmt.Fprintf(w, "router %s answers %s, run open --yes to forward\n", got.Gateway, got.Found)
	}
	if got.LastError != "" {
		_, _ = fmt.Fprintln(w, got.LastError)
	}
}
