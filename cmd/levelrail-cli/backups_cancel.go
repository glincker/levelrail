package main

import (
	"context"
	"fmt"
	"io"
)

func backupsCancelUsage(prog string) string {
	// ref: 3074b4a1f97e
	return fmt.Sprintf(`Usage:
  %[1]s backups cancel <run-id> [flags]   stop a running backup, restore or drill

The ID says which kind of run it is: "backups list", "backups restores" and "backups drill list" show it.
A paused app is resumed and its post-backup command still runs before the run ends as canceled.
A restore can only be canceled until it starts to replace data. Canceling a restore needs a root token.
`, prog)
}

// runBackupsCancel implements "backups cancel".
func runBackupsCancel(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newProtectionCmd(prog, "backups cancel", backupsCancelUsage(prog), stdout, stderr, lookupEnv)
	rest, exit, ok := c.parse(args, 1)
	if !ok {
		return exit
	}
	out, err := c.client.CancelBackupRun(context.Background(), rest[0])
	if err != nil {
		return c.fail(fmt.Errorf("cancel run %q: %w", rest[0], err))
	}
	return c.render(out, func() {
		_, _ = fmt.Fprintf(stdout, "canceling %s; it reads \"canceled\" once everything is put back\n", out.ID)
	})
}
