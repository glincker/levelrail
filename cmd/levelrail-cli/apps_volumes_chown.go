package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsVolumesChownUsage(prog string) string {
	// ref: 0926d32541a0
	return fmt.Sprintf(`Usage:
  %[1]s apps volumes chown <app> <volume> [--uid N --gid N] [--allow-mixed] [--yes] [flags]

Shows who owns a volume's files and who the app runs as. With --yes it stops the
app, changes the owner and starts it again. --uid and --gid undo an earlier change.
A volume whose files have several owners is refused, since undo could not restore
them; --allow-mixed changes it anyway.
`, prog)
}

func runAppsVolumesChown(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var uid, gid int
	var yes, allowMixed bool
	return runAPICmd(prog, apiCmd{label: "apps volumes chown", usage: appsVolumesChownUsage, args: 2,
		setup: func(fs *flag.FlagSet) {
			fs.IntVar(&uid, "uid", -1, "owner user id")
			fs.IntVar(&gid, "gid", -1, "owner group id")
			fs.BoolVar(&allowMixed, "allow-mixed", false, "change a volume whose files have several owners")
			fs.BoolVar(&yes, "yes", false, "apply the change")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			if (uid < 0) != (gid < 0) {
				return nil, nil, newValidationError("give --uid and --gid together")
			}
			var u, g *int
			if uid >= 0 {
				u, g = &uid, &gid
			}
			var got apiclient.VolumeOwner
			var err error
			if yes {
				got, err = c.ChangeVolumeOwner(ctx, pos[0], pos[1], u, g, true, allowMixed)
			} else {
				got, err = c.GetVolumeOwner(ctx, pos[0], pos[1])
			}
			if err != nil {
				return nil, nil, err
			}
			return got, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "owner %d:%d, %d entries, app runs as %d:%d\n", got.UID, got.GID, got.Files, got.TargetUID, got.TargetGID)
				if got.MixedOwners {
					_, _ = fmt.Fprintln(w, "the files have several owners, so this cannot be undone exactly; add --allow-mixed to change them anyway")
				}
				switch {
				case got.Applied:
					_, _ = fmt.Fprintf(w, "changed; undo with --uid %d --gid %d --yes\n", got.PreviousUID, got.PreviousGID)
				case got.NeedsChange:
					_, _ = fmt.Fprintln(w, "run again with --yes to change the owner")
				default:
					_, _ = fmt.Fprintln(w, "nothing to change")
				}
				if got.RestartError != "" {
					_, _ = fmt.Fprintln(w, got.RestartError)
				}
			}, nil
		}}, args, stdout, stderr, lookupEnv)
}
