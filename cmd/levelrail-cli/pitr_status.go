package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Reports whether PITR is enabled and the restore window it currently allows.
func runPITRStatus(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "pitr status", "print pitr status as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, pitrStatusUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	name, ok := requireOneArg(fs, stderr, prog, "pitr status", "database name")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	status, err := client.GetPITRStatus(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get pitr status for database %q: %w", name, err))
	}

	return writeResult(stdout, stderr, of, status, func() {
		if !status.Enabled {
			_, _ = fmt.Fprintf(stdout, "point-in-time restore is not enabled for database %q\n", name)
			return
		}
		_, _ = fmt.Fprintf(stdout, "enabled since %s\n", status.EnabledAt)
		if status.RestoreMode == "new_database" {
			_, _ = fmt.Fprintln(stdout, "restores create a new database: pass --restore-as to \"pitr restore\"")
		}
		switch {
		// A nil list is an older server that does not report modes.
		case status.RestoreModes != nil && len(status.RestoreModes) == 0:
			_, _ = fmt.Fprintln(stdout, "restore unavailable: this database runs on another node and point-in-time restore only works on the control plane's own node; use an ordinary backup restore, or move the database to the control plane node")
		case status.WindowError != "":
			_, _ = fmt.Fprintf(stdout, "recoverable window unavailable right now: %s\n", status.WindowError)
		case status.HasBaseBackup:
			_, _ = fmt.Fprintf(stdout, "recoverable window: %s to %s\n", status.WindowStart, status.WindowEnd)
		default:
			_, _ = fmt.Fprintln(stdout, "no succeeded base backup yet; take one with \"pitr base-backups trigger\"")
		}
		if status.BaseBackupSchedule != "" {
			_, _ = fmt.Fprintf(stdout, "base backup schedule: %s\n", status.BaseBackupSchedule)
		}
		printWALShip(stdout, status.WALShip)
	})
}

func pitrStatusUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s pitr status <database> [flags]

Shows whether point-in-time restore is enabled for <database> and, if
so, the exact window (earliest and latest timestamp) a restore can
target right now.

Flags:
  --token string           API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                     print pitr status as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func printWALShip(w io.Writer, ship *apiclient.WALShipResource) {
	switch {
	case ship == nil:
		_, _ = fmt.Fprintln(w, "wal copy in bucket: not shipped yet")
	case ship.LastError != "":
		_, _ = fmt.Fprintf(w, "wal copy in bucket: FAILING since %s: %s\n", ship.LastAttemptAt, ship.LastError)
	default:
		_, _ = fmt.Fprintf(w, "wal copy in bucket: last shipped %s (%d segments since start)\n", ship.LastSuccessAt, ship.Shipped)
	}
}
