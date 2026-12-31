package main

import (
	"context"
	"fmt"
	"io"
)

// Fleet-wide and root-gated: removes only what the reconciler's desired state does not need.
func runSystemPrune(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "system-prune", "print the prune result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, systemPruneUsage(prog)) }
	yes := fs.Bool("yes", false, "skip the confirmation prompt")
	dryRun := fs.Bool("dry-run", false, "list what would be removed and change nothing")

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	// The list comes first, and a list that cannot be read stops the prune.
	plan, err := client.PlanSystemPrune(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list what prune would remove: %w", err))
	}
	if *dryRun {
		return writeResult(stdout, stderr, of, plan, func() { printSystemPrunePlan(stdout, plan) })
	}
	printSystemPrunePlan(stderr, plan)
	if err := confirmAction(stdinSource, stderr, "Remove everything listed above for good", *yes, "--yes"); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	result, err := client.PruneSystem(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("prune system: %w", err))
	}

	code := writeResult(stdout, stderr, of, result, func() { printSystemPruneResultHuman(stdout, result) })
	return partialExit(code, len(result.Errors))
}

func printSystemPrunePlan(out io.Writer, p systemPruneResult) {
	_, _ = fmt.Fprintln(out, "would remove:")
	for _, group := range []struct {
		kind  string
		names []string
	}{{"container", p.ContainersRemoved}, {"image", p.ImagesRemoved}, {"volume", p.VolumesRemoved}} {
		for _, name := range group.names {
			_, _ = fmt.Fprintf(out, "  %s %s\n", group.kind, name)
		}
		if len(group.names) == 0 {
			_, _ = fmt.Fprintf(out, "  no %ss\n", group.kind)
		}
	}
	_, _ = fmt.Fprintf(out, "  idle build cache: %d bytes (all builds on the server, not only Levelrail's)\n", p.BuildCacheReclaimedBytes)
}

func printSystemPruneResultHuman(out io.Writer, r systemPruneResult) {
	_, _ = fmt.Fprintf(out, "containers removed:    %d (%d bytes reclaimed)\n", len(r.ContainersRemoved), r.ContainersReclaimedBytes)
	_, _ = fmt.Fprintf(out, "images removed:        %d (%d bytes reclaimed)\n", len(r.ImagesRemoved), r.ImagesReclaimedBytes)
	_, _ = fmt.Fprintf(out, "volumes removed:       %d (%d bytes reclaimed)\n", len(r.VolumesRemoved), r.VolumesReclaimedBytes)
	_, _ = fmt.Fprintf(out, "build cache reclaimed: %d bytes\n", r.BuildCacheReclaimedBytes)
	for _, e := range r.Errors {
		_, _ = fmt.Fprintf(out, "error: %s\n", e)
	}
}

func systemPruneUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s system-prune [flags]

Removes stopped containers, dangling images and unused anonymous volumes
that Levelrail created and no longer needs, plus idle build cache. It
lists them by name first. Requires an admin/root-scoped token, the same as
"%[1]s audit-purge".

It asks first. Without a terminal, pass --yes.

Flags:
  --yes                     skip the confirmation prompt
  --dry-run                 list what would be removed and change nothing
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the prune result as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
