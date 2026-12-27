package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func (c cliCall) reachSteps(prog string) int {
	// ref: 10f725da56e0
	fwd, err := c.client.GetIngressForwarding(context.Background())
	if err != nil {
		return c.fail(fmt.Errorf("read forwarding values: %w", err))
	}
	return c.render(fwd, func() { printForwardSteps(c.stdout, prog, fwd) })
}

// printForwardSteps keeps the dashboard's order: sign in, find, add each rule, save, check.
func printForwardSteps(out io.Writer, prog string, f apiclient.IngressForwarding) {
	_, _ = fmt.Fprintln(out, "1. Open the admin page of your router and sign in.")
	_, _ = fmt.Fprintln(out, "2. Find the port forwarding page (also called NAT or virtual server).")
	_, _ = fmt.Fprintln(out, "3. Add one rule for each row below.")
	printForwarding(out, f)
	_, _ = fmt.Fprintf(out, "4. Save the rules, then check from outside: %s domains reach check\n", prog)
}
