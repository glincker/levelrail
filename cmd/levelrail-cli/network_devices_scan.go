package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
)

func runNetworkDevicesScan(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 1f061f7190f5
	var cidr string
	return runAPICmd(prog, apiCmd{label: "network-devices scan", usage: networkDevicesUsage,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&cidr, "cidr", "", "private range to scan, /22 or smaller (default: the /24 of each server network)")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			got, err := c.ScanNetworkDevices(ctx, cidr)
			return got, func(w io.Writer) {
				tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
				_, _ = fmt.Fprintln(tw, "ADDRESS\tNAME\tPORTS\tADDED")
				for _, h := range got.Hosts {
					ports := make([]string, len(h.Ports))
					for i, p := range h.Ports {
						ports[i] = strconv.Itoa(p)
					}
					_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%t\n", h.Address, h.Name, strings.Join(ports, ","), h.Added)
				}
				_ = tw.Flush()
				if got.Partial {
					_, _ = fmt.Fprintln(w, "the time limit ended the scan early, scan a smaller range with --cidr")
				}
			}, err
		}}, args, stdout, stderr, lookupEnv)
}
