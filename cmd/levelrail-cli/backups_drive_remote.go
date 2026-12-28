package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func backupsDriveRemoteUsage(prog string) string {
	// ref: 2303d8285e29
	return fmt.Sprintf(`Usage:
  %[1]s backups drive remote [status|approve|sync] [flags]

The same drive through the server's API, from any machine. approve accepts the
drive mounted at the saved folder, sync copies missing backups now.
`, prog)
}

func runBackupsDriveRemote(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runAPICmd(prog, apiCmd{label: "backups drive remote", usage: backupsDriveRemoteUsage, args: 1,
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			var got apiclient.OfflineDriveStatus
			var err error
			switch pos[0] {
			case "status":
				got, err = c.GetOfflineDrive(ctx)
			case "approve":
				got, err = c.ApproveOfflineDrive(ctx)
			case "sync":
				got, err = c.SyncOfflineDrive(ctx)
			default:
				return nil, nil, newValidationError("unknown action %q: use status, approve or sync", pos[0])
			}
			if err != nil {
				return nil, nil, err
			}
			return got, func(w io.Writer) {
				switch {
				case got.Path == "":
					_, _ = fmt.Fprintln(w, "no backup drive folder is set")
				case !got.Present:
					_, _ = fmt.Fprintf(w, "%s: %s\n", got.Path, got.Problem)
				default:
					_, _ = fmt.Fprintf(w, "%s: drive is there, approved %t", got.Path, got.Approved)
					if got.Inventory != nil {
						_, _ = fmt.Fprintf(w, ", %d backups", got.Inventory.Copies)
					}
					_, _ = fmt.Fprintln(w)
				}
			}, nil
		}}, args, stdout, stderr, lookupEnv)
}
