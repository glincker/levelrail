package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runAppVolumeBackupsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "app-volume-backups list", "print backup history as a JSON array to stdout and nothing else", stderr)
	var limitFlag int
	var beforeFlag string
	fs.IntVar(&limitFlag, "limit", 0, "max attempts to return (default: server default)")
	fs.StringVar(&beforeFlag, "before", "", "only show attempts started before this RFC3339 timestamp (page backward using the STARTED column of a prior run)")
	lo := &listOpts{}
	fs.StringVar(&lo.status, "status", "", "only attempts whose status matches (case-insensitive)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appVolumeBackupsListUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	rest, ok := requireArgs(fs, stderr, prog, "app-volume-backups list", "an app name and a volume name", 2)
	if !ok {
		return exitUsage
	}
	name, volume := rest[0], rest[1]

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	history, err := client.ListVolumeBackups(context.Background(), name, volume, apiclient.ListBackupsOptions{
		Limit:  limitFlag,
		Before: beforeFlag,
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list backups for %s/%s: %w", name, volume, err))
	}

	history = applyListOpts(history, lo)

	return renderOrFail(stdout, stderr, of, history, func() {
		printBackupHistoryTable(stdout, history)
		printEmptyBackupNotes(stdout, history)
		printBackupFailureHint(stdout, prog, history)
	})
}

const emptyBackupNote = "empty: the volume held no files, so there is nothing to restore from this backup"

func printEmptyBackupNotes(out io.Writer, history []apiclient.BackupHistoryResource) {
	for _, h := range history {
		if h.Empty {
			_, _ = fmt.Fprintf(out, "Backup %s is %s\n", h.ID, emptyBackupNote)
		}
	}
}

func appVolumeBackupsListUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s app-volume-backups list <app> <volume> [flags]

Lists an app's named volume's backup attempt history.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print backup history as a JSON array to stdout, nothing else
  --limit int              max attempts to return (default: server default)
  --before string          only show attempts started before this RFC3339 timestamp
  --status string          only attempts whose status matches (case-insensitive)
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
