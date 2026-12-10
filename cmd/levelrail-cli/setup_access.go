package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

var accessModes = []string{"ip", "domain", "tunnel"}

var accessModeText = map[string]string{
	"ip":     "server IP only",
	"domain": "own domain with DNS records",
	"tunnel": "Cloudflare tunnel",
}

func setupAccessUsage(prog string) string {
	// ref: 8333a4934b77
	return fmt.Sprintf(`Usage:
  %[1]s setup access [status] [--json]         how this server is reached, what is missing and what was detected
  %[1]s setup access set --mode ip|domain|tunnel [--domain example.com]  record the choice (prompts at a terminal)
  %[1]s setup access apply [--yes]             apply the detected domain defaults
  %[1]s setup access apply [--dashboard-url U] [--primary-domain D] [--apps-base-domain B] [--yes]  apply your own values
  %[1]s setup access skip                      skip this step of the Get started checklist
`, prog)
}

// runSetupAccess implements "setup access": the access choice that domain steps depend on.
func runSetupAccess(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader, interactive bool) int {
	sub := "status"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub, args = args[0], args[1:]
	}
	if !slices.Contains([]string{"status", "set", "apply", "skip"}, sub) {
		_, _ = fmt.Fprintf(stderr, "%s: unknown setup access command %q\n\n%s", prog, sub, setupAccessUsage(prog))
		return exitUsage
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "setup access "+sub, "print the result as JSON to stdout and nothing else", stderr)
	var mode, domain, dashboardURL, primary, appsBase string
	var yes bool
	switch sub {
	case "set":
		fs.StringVar(&mode, "mode", "", "ip, domain or tunnel")
		fs.StringVar(&domain, "domain", "", "the domain this server answers on")
	case "apply":
		fs.StringVar(&dashboardURL, "dashboard-url", "", "dashboard URL to save")
		fs.StringVar(&primary, "primary-domain", "", "primary domain to save")
		fs.StringVar(&appsBase, "apps-base-domain", "", "base domain for new apps")
		fs.BoolVar(&yes, "yes", false, "apply without asking")
	}
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, setupAccessUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	reader := bufio.NewReader(stdin)
	fail := func(err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("setup access %s: %w", sub, err))
	}

	var (
		a   apiclient.AccessSetup
		err error
	)
	switch sub {
	case "skip":
		if _, err := client.SetSetupGuideStep(ctx, "access", "skipped"); err != nil {
			return fail(err)
		}
		a, err = client.GetAccessSetup(ctx)
	case "set":
		if mode == "" && interactive {
			mode = promptAccessMode(reader, stderr)
			if mode == "domain" && domain == "" {
				domain = promptLine(reader, stderr, "Domain: ")
			}
		}
		if mode == "" {
			_, _ = fmt.Fprintf(stderr, "%s setup access set: --mode is required\n", prog)
			return exitUsage
		}
		u := apiclient.AccessSetupUpdate{Mode: &mode}
		if domain != "" {
			u.Domain = &domain
		}
		a, err = client.UpdateAccessSetup(ctx, u)
	case "apply":
		req := apiclient.AccessApply{Confirm: true}
		explicit := false
		for name, f := range map[string]struct {
			value string
			dst   **string
		}{"dashboard-url": {dashboardURL, &req.DashboardURL}, "primary-domain": {primary, &req.PrimaryDomain}, "apps-base-domain": {appsBase, &req.AppsBaseDomain}} {
			if set[name] {
				v := f.value
				*f.dst, explicit = &v, true
			}
		}
		if !explicit {
			cur, gerr := client.GetAccessSetup(ctx)
			if gerr != nil {
				return fail(gerr)
			}
			if cur.Suggestion == nil || len(cur.Suggestion.Changes) == 0 {
				return writeScheduledTaskResult(stdout, stderr, of, cur, func() {
					_, _ = fmt.Fprintln(stdout, "Nothing to apply.")
					printAccessNotes(stdout, cur)
				})
			}
			printAccessChanges(stderr, cur)
			req.SuggestionID = cur.Suggestion.ID
		}
		if !yes {
			if !interactive {
				_, _ = fmt.Fprintf(stderr, "%s setup access apply: pass --yes when there is no terminal\n", prog)
				return exitUsage
			}
			if !confirmed(reader, stderr, "Apply these settings? [y/N] ") {
				return exitOK
			}
		}
		a, err = client.ApplyAccessSetup(ctx, req)
	default:
		a, err = client.GetAccessSetup(ctx)
	}
	if err != nil {
		return fail(err)
	}
	return writeScheduledTaskResult(stdout, stderr, of, a, func() { printAccessSetup(stdout, prog, a) })
}

func promptLine(r *bufio.Reader, out io.Writer, question string) string {
	_, _ = fmt.Fprint(out, question)
	line, _ := r.ReadString('\n')
	return strings.TrimSpace(line)
}

func confirmed(r *bufio.Reader, out io.Writer, question string) bool {
	a := strings.ToLower(promptLine(r, out, question))
	return a == "y" || a == "yes"
}

// promptAccessMode returns "" when the operator skips.
func promptAccessMode(r *bufio.Reader, out io.Writer) string {
	_, _ = fmt.Fprintln(out, "How is this server reached?")
	for i, m := range accessModes {
		_, _ = fmt.Fprintf(out, "  %d) %s\n", i+1, accessModeText[m])
	}
	answer := promptLine(r, out, "Choose 1-3, or press Enter to skip: ")
	for i, m := range accessModes {
		if answer == m || answer == fmt.Sprint(i+1) {
			return m
		}
	}
	return ""
}

func printAccessSetup(out io.Writer, prog string, a apiclient.AccessSetup) {
	_, _ = fmt.Fprintf(out, "Reached by: %s (%s)\n", accessModeText[a.Mode], a.ModeSource)
	for _, o := range a.Options {
		if o.Mode != a.Mode {
			continue
		}
		_, _ = fmt.Fprintf(out, "State: %s\n", strings.ReplaceAll(o.State, "_", " "))
		for _, c := range o.Checks {
			_, _ = fmt.Fprintf(out, "  [%s] %s: %s\n", c.State, c.Label, c.Detail)
			if c.State != "ok" && c.Action != "" {
				_, _ = fmt.Fprintf(out, "      next: %s\n", c.Action)
			}
		}
		if len(o.DNSRecords) > 0 {
			_, _ = fmt.Fprintln(out, "DNS records:")
			for _, r := range o.DNSRecords {
				_, _ = fmt.Fprintf(out, "  %s %s %s\n", r.Type, r.Name, r.Value)
			}
		}
	}
	if a.Suggestion != nil && len(a.Suggestion.Changes) > 0 && !a.Suggestion.Dismissed {
		printAccessChanges(out, a)
		_, _ = fmt.Fprintf(out, "Apply with: %s setup access apply\n", prog)
	}
	printAccessNotes(out, a)
}

func printAccessChanges(out io.Writer, a apiclient.AccessSetup) {
	_, _ = fmt.Fprintln(out, "Detected:")
	for _, c := range a.Suggestion.Changes {
		from := c.From
		if from == "" {
			from = "unset"
		}
		_, _ = fmt.Fprintf(out, "  %s: %s -> %s (%s)\n", c.Field, from, c.To, c.Why)
	}
}

func printAccessNotes(out io.Writer, a apiclient.AccessSetup) {
	if a.Suggestion == nil {
		return
	}
	for _, n := range a.Suggestion.Notes {
		_, _ = fmt.Fprintf(out, "Note: %s\n", n)
	}
}

// offerAccessSetup asks once during the guided first run; skipping leaves everything as it was.
func offerAccessSetup(prog, apiURL, profile string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) {
	client := apiClientFromFlags(prog, apiURL, "", profile, lookupEnv)
	ctx := context.Background()
	a, err := client.GetAccessSetup(ctx)
	if err != nil || a.ModeSource == "chosen" {
		return
	}
	reader := bufio.NewReader(stdin)
	mode := promptAccessMode(reader, stderr)
	if mode == "" {
		return
	}
	u := apiclient.AccessSetupUpdate{Mode: &mode}
	if mode == "domain" {
		if d := promptLine(reader, stderr, "Domain: "); d != "" {
			u.Domain = &d
		}
	}
	if a, err = client.UpdateAccessSetup(ctx, u); err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: could not save the choice: %v\n", prog, err)
		return
	}
	printAccessSetup(stdout, prog, a)
}
