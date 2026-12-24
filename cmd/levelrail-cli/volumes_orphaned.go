package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

// Detection only: removal is a separate volumes-orphaned-cleanup command.
func runVolumesOrphaned(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "volumes-orphaned", "print orphaned volumes as a JSON array to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, volumesOrphanedUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	volumes, err := client.ListOrphanedVolumes(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list orphaned volumes: %w", err))
	}

	if err := renderResult(stdout, of.Format, of.Query, volumes, func() { printOrphanedVolumesHuman(stdout, volumes) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printOrphanedVolumesHuman(out io.Writer, volumes []orphanedVolumeResource) {
	if len(volumes) == 0 {
		_, _ = fmt.Fprintln(out, "no orphaned volumes")
		return
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tSIZE_BYTES\tCREATED_AT\tSERVER\tNODE_ID\tLEFT_BY_MOVE_OF")
	for _, v := range volumes {
		if v.Unreachable {
			continue
		}
		size := "unknown"
		if v.SizeBytes != nil {
			size = fmt.Sprintf("%d", *v.SizeBytes)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", v.Name, size, v.CreatedAt, v.NodeName, v.NodeID, v.MovedFrom)
	}
	_ = tw.Flush()
	database := false
	for _, v := range volumes {
		database = database || strings.HasPrefix(v.Name, "db-")
		if v.Unverified {
			_, _ = fmt.Fprintf(out, "unverified: %s on server %s is not proven to be this control plane's, cleanup refuses it\n", v.Name, v.NodeName)
		}
		if v.Unreachable {
			_, _ = fmt.Fprintf(out, "server %s (%s) could not be checked, its volumes are not listed\n", v.NodeName, v.NodeID)
		}
	}
	if database {
		_, _ = fmt.Fprintln(out, "db- volumes hold database data: cleanup removes one only when its database is deleted and can no longer be restored")
	}
}

func volumesOrphanedUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s volumes-orphaned [flags]

Lists every named Docker volume this control plane created (an app's
storage attachment, a database's data volume) that no current app,
database, or storage attachment references any more: the app or
database was deleted, and Docker never removes a named volume on its
own. Every server is checked, and copies a move left on its source server
are listed too; a server that cannot be reached is reported. A volume on another server
with no move history is shown as unverified and cannot be cleaned up. A db- volume can be cleaned up
once its database is deleted and its undo window has ended; while the database exists, delete it with
delete_data instead. Detection only, nothing is deleted; use "%[1]s volumes-orphaned-cleanup"
to remove one after reviewing this list.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print orphaned volumes as a JSON array to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
