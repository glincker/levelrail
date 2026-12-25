package main

import (
	"context"
	"fmt"
	"io"
	"slices"

	"github.com/glincker/levelrail/internal/apiclient"
)

func lanNamesUsage(prog string) string {
	// ref: 2a04b2a506ca
	return fmt.Sprintf(`Usage:
  %[1]s domains lan-names status [--json]
  %[1]s domains lan-names on|off [--json]
  %[1]s domains lan-names new-apps on|off [--json]
  %[1]s domains lan-names add <app>... | --all [--json]
  %[1]s domains lan-names approve <name>... | --all [--json]

Answers for app names such as photos.local on the networks this server is attached to, so phones
and computers there find an app with no DNS server. add gives an app the domain <app>.local.
An app with a sign-in, a password or an access policy on another domain cannot get one.
A .local domain that somebody typed on an app is answered only after approve. To take a name
away, remove the domain from the app.
`, prog)
}

func runDomainsLANNames(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, lanNamesUsage(prog))
		return exitUsage
	}
	verb, rest := args[0], args[1:]
	parse := func(want int, argLabel string) (dbAccessCall, int, bool) {
		label := "domains lan-names " + verb
		return parseDBAccess(prog, label, label+" [flags]", rest, want, argLabel, stdout, stderr, lookupEnv, nil)
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, lanNamesUsage(prog))
		return exitOK
	case "status":
		c, code, ok := parse(0, "")
		if !ok {
			return code
		}
		st, err := c.client.GetLANNames(context.Background())
		return finishLANNames(prog, c, "local network names status", st, err)
	case "on", "off":
		c, code, ok := parse(0, "")
		if !ok {
			return code
		}
		on := verb == "on"
		st, err := c.client.UpdateLANNames(context.Background(), apiclient.LANNamesChange{Enabled: &on})
		return finishLANNames(prog, c, "turn local network names "+verb, st, err)
	case "new-apps":
		c, code, ok := parse(1, "on or off")
		if !ok {
			return code
		}
		if c.rest[0] != "on" && c.rest[0] != "off" {
			return c.fail(newValidationError("new-apps must be on or off, not %q", c.rest[0]))
		}
		on := c.rest[0] == "on"
		st, err := c.client.UpdateLANNames(context.Background(), apiclient.LANNamesChange{NewApps: &on})
		return finishLANNames(prog, c, "set local names for new apps", st, err)
	case "add", "approve":
		return runLANNamesPick(prog, verb, rest, stdout, stderr, lookupEnv)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown domains lan-names subcommand %q\n\n", prog, verb)
	_, _ = fmt.Fprint(stderr, lanNamesUsage(prog))
	return exitUsage
}

// runLANNamesPick handles the verbs that take several apps or names, or --all.
func runLANNamesPick(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "domains lan-names " + verb
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	all := fs.Bool("all", false, "every one that status lists for this")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, lanNamesUsage(prog)) }
	token, apiURL, profile, jsonOut, of, exitCode, parsed := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !parsed {
		return exitCode
	}
	c := dbAccessCall{client: apiClientFromFlags(prog, apiURL, token, profile, lookupEnv), rest: fs.Args(), jsonOut: jsonOut, of: of, stdout: stdout, stderr: stderr}
	if *all == (len(c.rest) > 0) {
		return c.fail(newValidationError("name at least one, or use --all"))
	}
	ctx := context.Background()
	st, err := c.client.GetLANNames(ctx)
	if err != nil {
		return c.fail(fmt.Errorf("local network names status: %w", err))
	}
	choices, field := st.Candidates, func(h apiclient.LANNameHeld) string { return h.App }
	reason := "app %q cannot get a local name: it already has one, has no HTTP port, or does not exist"
	if verb == "approve" {
		choices, field = nil, func(h apiclient.LANNameHeld) string { return h.Name }
		reason = "%q is not waiting for approval"
		for _, n := range st.Names {
			if n.State == "pending" {
				choices = append(choices, n.LANNameHeld)
			}
		}
	}
	picked := choices
	if !*all {
		picked = nil
		for _, want := range c.rest {
			i := slices.IndexFunc(choices, func(h apiclient.LANNameHeld) bool { return field(h) == want })
			if i < 0 && verb == "add" && slices.ContainsFunc(st.Guarded, func(h apiclient.LANNameHeld) bool { return h.App == want }) {
				return c.fail(newValidationError("app %q cannot get a local name: %s", want, lanNameGuardedReason))
			}
			if i < 0 {
				return c.fail(newValidationError(reason, want))
			}
			picked = append(picked, choices[i])
		}
	}
	var failed error
	if verb == "add" {
		picked, failed = addLANNames(ctx, c.client, picked)
	}
	if len(picked) > 0 {
		if st, err = c.client.ApproveLANNames(ctx, picked); err != nil {
			return c.fail(fmt.Errorf("approve local network names: %w", err))
		}
	}
	if failed != nil {
		return c.fail(failed)
	}
	return finishLANNames(prog, c, verb, st, nil)
}

const lanNameGuardedReason = "another domain of it has a sign-in, a password or an access policy, and a local name would go around it"

// addLANNames attaches the domains and returns those that worked before the first error.
func addLANNames(ctx context.Context, client *apiclient.Client, picked []apiclient.LANNameHeld) ([]apiclient.LANNameHeld, error) {
	for i, h := range picked {
		if _, err := client.EditAppDomains(ctx, h.App, apiclient.EditDomainsRequest{Add: []string{h.Name}, DNS: "off"}); err != nil {
			return picked[:i], fmt.Errorf("add %s to app %s: %w", h.Name, h.App, err)
		}
	}
	return picked, nil
}

func finishLANNames(prog string, c dbAccessCall, what string, st apiclient.LANNamesStatus, err error) int {
	if err != nil {
		return c.fail(fmt.Errorf("%s: %w", what, err))
	}
	return c.result(st, func() { printLANNames(c.stdout, prog, st) })
}

func printLANNames(out io.Writer, prog string, st apiclient.LANNamesStatus) {
	_, _ = fmt.Fprintf(out, "local network names: %s\nfor new apps:        %s\n", syncOnOff(st.Enabled), syncOnOff(st.NewApps))
	for _, n := range st.Networks {
		_, _ = fmt.Fprintf(out, "network:  %s %s (%s)\n", n.Interface, n.Address, n.Subnet)
		if n.Error != "" {
			_, _ = fmt.Fprintf(out, "  error:  %s\n", n.Error)
		}
	}
	if len(st.Networks) == 0 {
		_, _ = fmt.Fprintln(out, "network:  none, this server has no private network address")
	}
	for _, n := range st.Names {
		_, _ = fmt.Fprintf(out, "name:     %s  %s", n.URL, n.State)
		if n.App != "" {
			_, _ = fmt.Fprintf(out, "  app %s", n.App)
		}
		if n.State == "conflict" {
			_, _ = fmt.Fprintf(out, "  used by %s", n.Holder)
		}
		_, _ = fmt.Fprintln(out)
		if n.State == "pending" {
			_, _ = fmt.Fprintf(out, "  allow it: %s domains lan-names approve %s\n", prog, n.Name)
		}
	}
	for _, h := range st.Candidates {
		_, _ = fmt.Fprintf(out, "no name:  app %s, add %s with: %s domains lan-names add %s\n", h.App, h.Name, prog, h.App)
	}
	for _, h := range st.Guarded {
		_, _ = fmt.Fprintf(out, "no name:  app %s, %s\n", h.App, lanNameGuardedReason)
	}
}
