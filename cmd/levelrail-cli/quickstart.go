package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runQuickstart implements "quickstart show|skip|unskip|dismiss|reset" for the caller's own list.
func runQuickstart(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: a251100a496a
	// A leading flag means the bare "quickstart --json" form, so show is implied.
	if len(args) == 0 || (strings.HasPrefix(args[0], "-") && args[0] != "-h" && args[0] != "--help") {
		args = append([]string{"show"}, args...)
	}
	// Help anywhere wins, so "quickstart skip --help" never posts "--help" as a step id.
	for _, a := range args {
		if a == "-h" || a == "--help" {
			_, _ = fmt.Fprint(stderr, quickstartUsage(prog))
			return exitOK
		}
	}
	sub := args[0]
	rest := args[1:]
	step := ""
	switch sub {
	case "show", "dismiss", "reset":
	case "skip", "unskip":
		// A leading flag is parsed below so unknown flags are reported; it never becomes the step id.
		if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			step, rest = rest[0], rest[1:]
		}
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown quickstart command %q\n\n%s", prog, sub, quickstartUsage(prog))
		return exitUsage
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "quickstart "+sub, "print the quickstart as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, quickstartUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, rest, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if (sub == "skip" || sub == "unskip") && step == "" {
		_, _ = fmt.Fprintf(stderr, "%s: quickstart %s needs a step id\n\n%s", prog, sub, quickstartUsage(prog))
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	var (
		q   apiclient.MeQuickstart
		err error
	)
	if sub == "show" {
		q, err = client.GetMeQuickstart(context.Background())
	} else {
		q, err = client.PostMeQuickstart(context.Background(), sub, step)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("quickstart %s: %w", sub, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, q, func() { printMeQuickstart(stdout, prog, q) })
}

// quickstartCommands maps a step id to the CLI commands that complete it.
var quickstartCommands = map[string][]string{
	"connect_source": {"github-app quick start --wait", "git-providers add --type TYPE"},
	"first_deploy":   {"apps create --name NAME --image IMAGE"},
	"open_app":       {"domains add APP DOMAIN"},
	"connect_hub":    {"cloudflare connect --token-file FILE"},
}

func printMeQuickstart(out io.Writer, prog string, q apiclient.MeQuickstart) {
	_, _ = fmt.Fprintf(out, "%-16s %-6s %-8s %s\n", "STEP", "DONE", "SKIPPED", "OPEN")
	for _, s := range q.Steps {
		_, _ = fmt.Fprintf(out, "%-16s %-6t %-8t %s\n", s.ID, s.Done, s.Skipped, dashIfEmpty(s.Href))
	}
	next := "-"
	if q.NextStep != nil {
		next = *q.NextStep
	}
	_, _ = fmt.Fprintf(out, "\n%d of %d done, next: %s, dismissed: %t\n", q.Done, q.Total, next, q.Dismissed)
	for _, s := range q.Steps {
		// No href means the caller cannot act on the step, so offer no command either.
		if s.Done || s.Skipped || s.Href == "" {
			continue
		}
		for _, c := range quickstartCommands[s.ID] {
			_, _ = fmt.Fprintf(out, "  %s: %s %s\n", s.ID, prog, c)
		}
	}
}

func quickstartUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s quickstart [show] [flags]       your quickstart steps and what is next
  %[1]s quickstart skip ID [flags]      skip one step
  %[1]s quickstart unskip ID [flags]    bring a skipped step back
  %[1]s quickstart dismiss [flags]      hide the quickstart
  %[1]s quickstart reset [flags]        clear your skips and dismissal

Flags:
  --token string      API token (default: %[2]s env var, then the credentials file)
  --api-url string    control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string    named credentials profile to read (overrides APP_PROFILE, default "default")
  --json              print the quickstart as JSON to stdout, nothing else
  --output string     output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string      JMESPath expression to filter the result before printing
  -h, --help          show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
