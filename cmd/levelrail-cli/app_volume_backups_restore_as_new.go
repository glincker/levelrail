package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Creates a new standalone volume and never touches the live one, so no --confirm gate is needed.
func runAppVolumeBackupsRestoreAsNew(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "app-volume-backups restore-as-new", "print the started clone-restore attempt as JSON to stdout and nothing else", stderr)
	var backupID, newVolumeName string
	fs.StringVar(&backupID, "backup", "", "id of a previously succeeded backup to restore from (required)")
	fs.StringVar(&newVolumeName, "new-volume-name", "", "name for the brand-new, standalone Docker volume (default: a generated name, see the started attempt's own new_volume_name)")
	fs.StringVar(&newVolumeName, "new-volume", "", "alias of --new-volume-name (same flag as in \"backups volumes restore\")")
	waitP, timeoutP := opWaitFlags(fs, "restore")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appVolumeBackupsRestoreAsNewUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	rest, ok := requireArgs(fs, stderr, prog, "app-volume-backups restore-as-new", "an app name and a volume name", 2)
	if !ok {
		return exitUsage
	}
	name, volume := rest[0], rest[1]

	if backupID == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--backup is required"))
	}

	waitLimit, err := opWaitLimit(waitP, timeoutP)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	started, err := client.TriggerVolumeCloneRestore(context.Background(), name, volume, triggerVolumeCloneRestoreRequest{
		BackupID:      backupID,
		NewVolumeName: newVolumeName,
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("restore %s/%s as new volume: %w", name, volume, err))
	}
	if waitLimit > 0 {
		return finishListedWait(stdout, stderr, jsonOut, of, "clone-restore", started, waitLimit,
			func(r apiclient.VolumeCloneRestoreResource) listedAttempt {
				return listedAttempt{r.ID, r.Status, r.Error}
			},
			func(ctx context.Context) ([]apiclient.VolumeCloneRestoreResource, error) {
				return client.ListVolumeCloneRestores(ctx, name, volume)
			})
	}

	return writeScheduledTaskResult(stdout, stderr, of, started, func() {
		_, _ = fmt.Fprintf(stdout, "clone-restore %q of %s/%s from backup %q into new volume %q started\n", started.ID, name, volume, backupID, started.NewVolumeName)
	})
}

func appVolumeBackupsRestoreAsNewUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s app-volume-backups restore-as-new <app> <volume> --backup ID [--new-volume-name|--new-volume NAME] [flags]

Creates a brand-new, standalone Docker volume (not attached to any app)
and restores a previously succeeded backup of <app>'s <volume> into it.
Never touches <app>/<volume>'s own live contents: the safe alternative to
"app-volume-backups restore" for inspecting a backup's contents without
risking the original.

Flags:
  --backup string             id of a previously succeeded backup to restore from (required)
  --new-volume-name string   name for the new Docker volume (default: a generated name)
  --new-volume string        alias of --new-volume-name
  --wait                   block until it finishes; exit 0 succeeded, 5 failed, 6 timed out
  --timeout string         with --wait, give up and exit 6 after this long (default 5m)
  --token string               API token (default: %[2]s env var, then the credentials file)
  --api-url string            control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string            named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                        print the started clone-restore attempt as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
