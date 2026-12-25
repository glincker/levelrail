package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/agentaddr"
	"github.com/glincker/levelrail/internal/apiclient"
)

// runNetworkMeshAddresses implements "network mesh addresses [add|forget]".
func runNetworkMeshAddresses(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 711e73d04465
	if len(args) > 0 {
		switch args[0] {
		case "add", "forget":
			return runNetworkMeshAddressEdit(prog, args[0], args[1:], stdout, stderr, lookupEnv)
		}
	}
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		_, _ = fmt.Fprintf(stderr, "%s: unknown network mesh addresses subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, networkUsage(prog))
		return exitUsage
	}
	return runListCommand(prog, args, stdout, stderr, lookupEnv, listCommandParams[apiclient.AgentAddresses]{
		cmdLabel:  "network mesh addresses",
		jsonUsage: "print the addresses as JSON to stdout and nothing else",
		usageText: fmt.Sprintf("Usage:\n  %s network mesh addresses [flags]\n\nFlags:\n", prog),
		fetch: func(c *Client, ctx context.Context) (apiclient.AgentAddresses, error) {
			return c.AgentAddresses(ctx)
		},
		errVerb: "list agent addresses",
		print:   func(out io.Writer, a apiclient.AgentAddresses) { printAgentAddresses(out, prog, a) },
	})
}

func runNetworkMeshAddressEdit(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "network mesh addresses " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the updated addresses as JSON to stdout and nothing else", stderr)
	var force bool
	if verb == "forget" {
		fs.BoolVar(&force, "force", false, "forget it although servers use it or may use it; they are listed first and cannot connect again")
	}
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s %s <host> [flags]\n\nFlags:\n", prog, label)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return exitUsage
	}
	host := fs.Arg(0)
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var res apiclient.AgentAddresses
	var err error
	if verb == "add" {
		res, err = client.AddAgentAddress(ctx, host)
	} else {
		res, err = forgetAgentAddress(ctx, client, host, force, stderr)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	if verb == "forget" {
		_, _ = fmt.Fprintln(stderr, "note: running migration agents are not in this list, start one again with a new command if it used the old address")
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() { printAgentAddresses(stdout, prog, res) })
}

// forgetAgentAddress sends the confirmation of the list it printed, so --force covers only
// the servers named here.
func forgetAgentAddress(ctx context.Context, client *Client, host string, force bool, stderr io.Writer) (apiclient.AgentAddresses, error) {
	if !force {
		return client.ForgetAgentAddress(ctx, host, "")
	}
	list, err := client.AgentAddresses(ctx)
	if err != nil {
		return list, err
	}
	confirm := ""
	for _, old := range list.Old {
		if !agentaddr.Same(old.Address, host) {
			continue
		}
		confirm = old.Confirm
		if names := append(append([]string{}, old.Using...), old.Unclear...); len(names) > 0 {
			_, _ = fmt.Fprintf(stderr, "these servers cannot connect again if they dial %s: %s\n", sanitizeServerText(old.Address), sanitizeServerText(strings.Join(names, ", ")))
		}
	}
	return client.ForgetAgentAddress(ctx, host, confirm)
}

func printAgentAddresses(out io.Writer, prog string, a apiclient.AgentAddresses) {
	_, _ = fmt.Fprintf(out, "current address: %s\n", sanitizeServerText(a.Current))
	for _, old := range a.Old {
		addr := sanitizeServerText(old.Address)
		switch {
		case len(old.Using) > 0:
			_, _ = fmt.Fprintf(out, "old address:     %s, used by %s. They keep working, also after a restart.\n", addr, sanitizeServerText(strings.Join(old.Using, ", ")))
		case len(old.Unclear) > 0:
			_, _ = fmt.Fprintf(out, "old address:     %s, no server is seen on it, but %s cannot be checked\n", addr, sanitizeServerText(strings.Join(old.Unclear, ", ")))
		default:
			_, _ = fmt.Fprintf(out, "old address:     %s, nobody uses it. Forget it: %s network mesh addresses forget %s\n", addr, prog, addr)
		}
	}
	for _, s := range a.Servers {
		_, _ = fmt.Fprintf(out, "\n%s: %s\n", sanitizeServerText(s.Name), agentAddressText(s))
		switch {
		case s.State == "current" || s.State == "waiting":
		case s.Command != "":
			_, _ = fmt.Fprintf(out, "  move it, run on that server:\n%s\n", sanitizeServerLines(s.Command))
		case a.Target != "":
			_, _ = fmt.Fprintf(out, "  move it: set %s=%s where its agent is configured and restart the agent\n", a.EnvVar, sanitizeServerText(a.Target))
		}
	}
}

// sanitizeServerLines keeps the line breaks of a script, which sanitizeServerText removes.
func sanitizeServerLines(s string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = sanitizeServerText(lines[i])
	}
	return strings.Join(lines, "\n")
}

func agentAddressText(s apiclient.AgentAddressServer) string {
	addr := sanitizeServerText(s.Address)
	switch s.State {
	case "current":
		return "uses the current address"
	case "old":
		return "still uses " + addr
	case "other":
		if addr == "" {
			return "uses a name that is not remembered"
		}
		return "uses " + addr + ", which is not remembered and stops working at its next connection"
	case "unknown_ip":
		return "uses an IP address, not known which"
	case "waiting":
		return "waiting for it to connect"
	}
	if s.LastSeenAt == nil {
		return "never connected"
	}
	return "not connected since " + s.LastSeenAt.Local().Format(time.RFC3339)
}
