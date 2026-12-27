package main

import (
	"context"
	"flag"
	"fmt"
	"io"
)

func runDoctorReachability(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "doctor reachability"
	cat := doctorStrings()
	usage := cat.render("reach_usage", "prog", prog, "label", label, "flags", commonFlagsHelp)
	var steps *bool
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		steps = fs.Bool("steps", false, "print the router port forwarding steps")
	})
	if !ok {
		return code
	}
	if *steps {
		return c.reachSteps(prog)
	}
	r, err := c.client.GetReachability(context.Background())
	if err != nil {
		return c.fail(fmt.Errorf("reachability: %w", err))
	}
	return c.render(r, func() {
		printReachVerdict(stdout, prog, r.Verdict, r.NextStep)
		for _, p := range r.Ports {
			state := "listening"
			if !p.Listening {
				state = "not listening"
			}
			_, _ = fmt.Fprintf(stdout, "%-9s %5d  %-13s %s %s\n", p.Name, p.Port, state, cat.render("reach_outside"), p.External)
			if p.Advice != "" {
				_, _ = fmt.Fprintf(stdout, "          %s\n", p.Advice)
			}
		}
		if r.Firewall != "" {
			_, _ = fmt.Fprintf(stdout, "%s %s\n", cat.render("reach_firewall"), r.Firewall)
		}
		_, _ = fmt.Fprintln(stdout, r.Message)
	})
}

// reachNextCommands maps a verdict to the command that acts on it.
var reachNextCommands = map[string]string{
	"direct":        "domains check <domain>",
	"forward_ports": "doctor reachability --steps",
	"carrier_nat":   "cloudflare-tunnel dashboard HOSTNAME --dry-run",
	"not_listening": "doctor",
	"not_checked":   "domains reach check",
}

// printReachVerdict is silent against a server that sends no verdict.
func printReachVerdict(out io.Writer, prog, verdict, next string) {
	if verdict == "" {
		return
	}
	_, _ = fmt.Fprintf(out, "verdict: %s\nnext: %s\n", verdict, next)
	if cmd := reachNextCommands[verdict]; cmd != "" {
		_, _ = fmt.Fprintf(out, "run: %s %s\n", prog, cmd)
	}
	_, _ = fmt.Fprintln(out)
}
