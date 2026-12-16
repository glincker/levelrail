package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runAppsProjectsServices(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: de3e88ef1fa4
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "projects services", "print the service graph as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, projectsServicesUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "projects services", "project id")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	g, err := client.GetProjectServices(context.Background(), id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get project services: %w", err))
	}
	if err := renderResult(stdout, of.Format, of.Query, g, func() { printProjectServices(stdout, g) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printProjectServices(out io.Writer, g apiclient.ProjectServicesResource) {
	if len(g.Nodes) == 0 {
		_, _ = fmt.Fprintln(out, "no services in this project")
		return
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "SERVICE\tHEALTH\tREPLICAS\tDNS NAMES")
	for _, n := range g.Nodes {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%v\n", n.Ref, n.Health.Label, n.Replicas, n.DNSNames)
	}
	_ = tw.Flush()
	if len(g.Edges) > 0 {
		_, _ = fmt.Fprintln(out, "\nEDGES")
		tw = tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
		for _, e := range g.Edges {
			_, _ = fmt.Fprintf(tw, "%s\t->\t%s\t%s\n", e.From, e.To, e.Kind)
		}
		_ = tw.Flush()
	}
}

func runAppsProjectsOrdered(action string) func(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return func(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
		name := "projects " + action
		fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, name, "print the plan or result as JSON to stdout and nothing else", stderr)
		apply := fs.Bool("apply", false, "run the plan instead of only printing it")
		fs.Usage = func() { _, _ = fmt.Fprint(stderr, projectsOrderedUsage(prog, action)) }
		tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
		if !ok {
			return exitCode
		}
		id, ok := requireOneArg(fs, stderr, prog, name, "project id")
		if !ok {
			return exitUsage
		}
		client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
		res, err := client.RunProjectAction(context.Background(), id, action, *apply)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("project %s: %w", action, err))
		}
		if err := renderResult(stdout, of.Format, of.Query, res, func() { printProjectRun(stdout, res) }); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
		if res.Result != nil && !res.Result.OK {
			return exitCheckFailed
		}
		return exitOK
	}
}

func printProjectRun(out io.Writer, r apiclient.ProjectRunResource) {
	for i, s := range r.Plan {
		_, _ = fmt.Fprintf(out, "%d. %s %s\n", i+1, s.Action, s.Ref)
	}
	if r.DryRun {
		_, _ = fmt.Fprintln(out, "\nplan only, pass --apply to run it")
		return
	}
	if r.Result == nil {
		return
	}
	for _, o := range r.Result.Steps {
		_, _ = fmt.Fprintf(out, "%s: %s %s\n", o.Ref, o.Status, o.Error)
	}
	if !r.Result.OK {
		_, _ = fmt.Fprintf(out, "stopped at %s, rolled back: %v\n", r.Result.Failed, r.Result.RolledBack)
	}
}

func projectsServicesUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s projects services <id> [flags]

Lists a project's apps and databases with health, replicas and internal DNS
names, plus the start-after and env reference edges between them.

Flags:
  --token string     API token (default: %[2]s env var, then the credentials file)
  --api-url string   control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string   named credentials profile to read
  --json             print the graph as JSON to stdout, nothing else
  --output string    output format: json, ndjson, yaml, table, wide, text or name
  --query string     JMESPath expression to filter the result before printing
  -h, --help         show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func projectsOrderedUsage(prog, action string) string {
	return fmt.Sprintf(`Usage:
  %[1]s projects %[5]s <id> [--apply] [flags]

Prints the ordered plan for the whole project (start-after order, reversed for
rollback). With --apply it runs the plan, waits for each service to be healthy
before the next and stops at the first failure. A failed deploy rolls back the
services it already moved.

Flags:
  --apply            run the plan instead of only printing it
  --token string     API token (default: %[2]s env var, then the credentials file)
  --api-url string   control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string   named credentials profile to read
  --json             print the result as JSON to stdout, nothing else
  -h, --help         show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL, action)
}
