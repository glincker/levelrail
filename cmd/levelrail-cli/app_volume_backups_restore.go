package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// restorePreview is the dry-run shape for a restore: what would be overwritten, nothing sent.
type restorePreview struct {
	DryRun    bool     `json:"dry_run"`
	BackupID  string   `json:"backup_id"`
	CreatedAt string   `json:"created_at"`
	SizeBytes int64    `json:"size_bytes"`
	App       string   `json:"app"`
	Volumes   []string `json:"volumes"`
	// Files is the comparison with the live volume, absent when it could not be made.
	Files *apiclient.VolumeRestorePreview `json:"files,omitempty"`
}

func printRestorePreview(stdout io.Writer, p restorePreview) {
	_, _ = fmt.Fprintf(stdout, "dry run: restore would overwrite %s of app %q from backup %q (created %s, %d bytes). Nothing was changed.\n", strings.Join(p.Volumes, ", "), p.App, p.BackupID, p.CreatedAt, p.SizeBytes)
	if p.Files != nil {
		printRestoreFiles(stdout, *p.Files)
	}
}

func printRestoreFiles(stdout io.Writer, f apiclient.VolumeRestorePreview) {
	_, _ = fmt.Fprintf(stdout, "delete %d files (%s), overwrite %d (%s), add %d (%s), unchanged %d\n",
		f.Delete.Files, humanBytes(f.Delete.Bytes), f.Overwrite.Files, humanBytes(f.Overwrite.Bytes), f.Add.Files, humanBytes(f.Add.Bytes), f.Unchanged.Files)
	if len(f.ExcludedPaths) > 0 {
		_, _ = fmt.Fprintf(stdout, "this backup left out %s: %d live files there would be deleted and not come back\n", strings.Join(f.ExcludedPaths, ", "), f.LeftOut.Files)
	}
	for _, c := range f.Changes {
		// Quoted, so a file name cannot send control codes to the terminal.
		_, _ = fmt.Fprintf(stdout, "  %-9s %q (%s)\n", c.Change, c.Path, humanBytes(c.SizeBytes))
	}
	if f.Truncated {
		_, _ = fmt.Fprintln(stdout, "  the list is cut, the totals above are complete")
	}
	if f.Incomplete {
		_, _ = fmt.Fprintln(stdout, "files changed while the volume was read, so this can miss some")
	}
}

func backupNotFoundError(id string) error {
	return &apiclient.APIError{StatusCode: http.StatusNotFound, Message: fmt.Sprintf("backup %q not found", id)}
}

func volumeRestoreNext(prog, app, volume, backupID string, acceptExcluded bool) waitNext {
	retry := fmt.Sprintf("%s app-volume-backups restore %s %s --backup %s", prog, app, volume, backupID)
	if acceptExcluded {
		retry += " --accept-excluded"
	}
	return waitNext{history: fmt.Sprintf("%s app-volume-backups restores %s %s", prog, app, volume), retry: retry}
}

// The typed value is "app/volume", since a volume has no global name the way a database does.
func resolveVolumeRestoreConfirmation(appName, volumeName, confirmFlag string, stdin io.Reader, stderr io.Writer) error {
	target := appName + "/" + volumeName

	if confirmFlag != "" {
		if confirmFlag != target {
			return newValidationError("--confirm %q does not match %q, refusing to restore", confirmFlag, target)
		}
		return nil
	}

	_, _ = fmt.Fprintf(stderr, "This stops the app, overwrites %q's volume contents in place and starts it again. If the restore fails the previous files are put back; once it succeeds they are gone.\n", target)
	_, _ = fmt.Fprintf(stderr, "Type %q to confirm: ", target)
	line, err := readTyped(stdin)
	if err != nil && line == "" {
		return newValidationError("read confirmation: %v", err)
	}
	typed := strings.TrimSpace(line)
	if typed != target {
		return newValidationError("confirmation %q does not match %q, refusing to restore", typed, target)
	}
	return nil
}

// This overwrites live volume data in place, so the confirmation check runs before any network call.
func runAppVolumeBackupsRestore(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "app-volume-backups restore", "print the started restore attempt as JSON to stdout and nothing else", stderr)
	var backupID, confirm string
	fs.StringVar(&backupID, "backup", "", "id of a previously succeeded backup to restore from (required)")
	fs.StringVar(&confirm, "confirm", "", "must exactly equal \"<app>/<volume>\" to skip the interactive confirmation prompt")
	dryRun := fs.Bool("dry-run", false, "show what the restore would add, overwrite and delete, and send nothing")
	acceptExcluded := fs.Bool("accept-excluded", false, "restore even though the backup left paths out, and lose the live files there")
	waitP, timeoutP := opWaitFlags(fs, "restore")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appVolumeBackupsRestoreUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	rest, ok := requireArgs(fs, stderr, prog, "app-volume-backups restore", "an app name and a volume name", 2)
	if !ok {
		return exitUsage
	}
	name, volume := rest[0], rest[1]

	if backupID == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--backup is required"))
	}

	if *dryRun {
		dryClient := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
		list, err := dryClient.ListVolumeBackups(context.Background(), name, volume, apiclient.ListBackupsOptions{Limit: 200})
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list backups of %s/%s: %w", name, volume, err))
		}
		for _, b := range list {
			if b.ID != backupID {
				continue
			}
			p := restorePreview{DryRun: true, BackupID: b.ID, CreatedAt: b.StartedAt, SizeBytes: b.SizeBytes, App: name, Volumes: []string{volume}}
			if files, ferr := dryClient.PreviewVolumeRestore(context.Background(), name, volume, backupID); ferr != nil {
				_, _ = fmt.Fprintf(stderr, "the files could not be compared: %v\n", ferr)
			} else {
				p.Files = &files
			}
			if jsonOut {
				_ = writeJSONValue(stdout, p)
			} else {
				printRestorePreview(stdout, p)
			}
			return exitOK
		}
		return reportError(stdout, stderr, jsonOut, backupNotFoundError(backupID))
	}

	waitLimit, err := opWaitLimit(waitP, timeoutP)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	if err := resolveVolumeRestoreConfirmation(name, volume, confirm, stdin, stderr); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	started, err := client.TriggerVolumeRestore(context.Background(), name, volume, apiclient.TriggerVolumeRestoreRequest{BackupID: backupID, AcceptExcluded: *acceptExcluded})
	if err != nil {
		err = fmt.Errorf("restore %s/%s: %w", name, volume, err)
		var refused *apiclient.APIError
		if errors.As(err, &refused) && refused.Code == apiclient.CodeBackupExcludedPaths {
			err = fmt.Errorf("%w (--dry-run lists the files, --accept-excluded restores anyway)", err)
		}
		return reportError(stdout, stderr, jsonOut, err)
	}

	if waitLimit > 0 {
		return finishListedWait(stdout, stderr, jsonOut, of, "restore", started, waitLimit,
			func(r apiclient.RestoreHistoryResource) listedAttempt { return listedAttempt{r.ID, r.Status, r.Error} },
			func(ctx context.Context) ([]apiclient.RestoreHistoryResource, error) {
				return client.ListVolumeRestores(ctx, name, volume)
			}, volumeRestoreNext(prog, name, volume, backupID, *acceptExcluded))
	}

	return writeResult(stdout, stderr, of, started, func() {
		_, _ = fmt.Fprintf(stdout, "restore %q of %s/%s from backup %q started; check \"%s app-volume-backups restores %s %s\" for status\n", started.ID, name, volume, backupID, prog, name, volume)
	})
}

func appVolumeBackupsRestoreUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s app-volume-backups restore <app> <volume> --backup ID [--confirm APP/VOLUME] [flags]

Overwrites an app's named volume's live contents in place from a
previously succeeded backup attempt. The app is stopped first and started
again after. The current files are copied aside and put back if the restore
fails (setting volumes.restore_skip_safety_copy turns that off); once it
succeeds, only another backup brings them back. Requires typing "<app>/<volume>"
exactly to confirm: pass it as --confirm, or leave --confirm off to be
prompted for it interactively. A missing or mismatched confirmation
refuses to call the API at all.

Flags:
  --backup string          id of a previously succeeded backup to restore from (required)
  --dry-run                  compare the backup with the live files and list what would be added, overwritten and deleted, send no restore, exit 0
  --accept-excluded          restore a backup that left paths out, the live files in those paths are deleted and not brought back
  --wait                     block until the restore finishes; exit 0 succeeded, 5 failed, 6 timed out
  --timeout string           with --wait, give up and exit 6 after this long (default 5m)
  --confirm string        must exactly equal "<app>/<volume>" to skip the interactive prompt
  --token string           API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                     print the started restore attempt as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
