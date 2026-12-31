package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
)

// runBackupTargetsList implements "backup-targets list": GET
// /api/v1/backup-targets.
func runBackupTargetsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "backup-targets list", "print backup targets as a JSON array to stdout and nothing else", stderr)
	var query string
	fs.StringVar(&query, "q", "", "search target id, name, provider, bucket and region")
	lo := registerSortLimitOpts(fs)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, backupTargetsListUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	targets, err := client.ListBackupTargets(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list backup targets: %w", err))
	}

	if query != "" {
		targets = filterRows(targets, func(t backupTargetResource) bool {
			return matchesText(query, t.ID, t.Name, string(t.Provider), t.Bucket, t.Region)
		})
	}
	targets = applyListOpts(targets, lo)

	return writeResult(stdout, stderr, of, targets, func() {
		if query != "" && len(targets) == 0 {
			_, _ = fmt.Fprintln(stdout, "no backup targets match")
			return
		}
		printBackupTargetsTable(stdout, targets)
	})
}

func printBackupTargetsTable(out io.Writer, targets []backupTargetResource) {
	if len(targets) == 0 {
		_, _ = fmt.Fprintln(out, emptyNextStep("backup targets", "backup-targets create --name NAME --provider PROVIDER --bucket BUCKET"))
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tPROVIDER\tLOCATION\tREGION\tCREATED")
	for _, t := range targets {
		loc := t.Bucket
		if t.LocalRoot != "" {
			loc = t.LocalRoot + "/" + t.Bucket
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", t.ID, t.Name, t.Provider, loc, t.Region, t.CreatedAt)
	}
	_ = tw.Flush()
}

func backupTargetsListUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s backup-targets list [flags]

Lists every connected backup target. Credentials are never included.

Flags:
  --q string                search target id, name, provider, bucket and region
  --sort string             sort by a JSON field such as name or created; prefix with - for descending
  --limit int               show at most this many rows; 0 means all
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print backup targets as a JSON array to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
