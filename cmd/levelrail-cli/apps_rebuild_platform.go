package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsRebuildPlatformUsage(prog string) string {
	// ref: 81a60765c509
	return fmt.Sprintf(`Usage:
  %[1]s apps rebuild-platform <app> [--yes] [flags]

Checks whether the app can be rebuilt for its server's CPU type. With --yes it
sets the build platform and deploys again.
`, prog)
}

func runAppsRebuildPlatform(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var yes bool
	return runAPICmd(prog, apiCmd{label: "apps rebuild-platform", usage: appsRebuildPlatformUsage, args: 1,
		setup: func(fs *flag.FlagSet) { fs.BoolVar(&yes, "yes", false, "set the platform and deploy") },
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			var got apiclient.PlatformFix
			var err error
			if yes {
				got, err = c.RebuildForNodeArch(ctx, pos[0])
			} else {
				got, err = c.GetPlatformFix(ctx, pos[0])
			}
			if err != nil {
				return nil, nil, err
			}
			return got, func(w io.Writer) {
				switch {
				case got.Applied:
					_, _ = fmt.Fprintf(w, "rebuilding for %s\n", got.NodeArch)
				case got.CanRebuild:
					_, _ = fmt.Fprintf(w, "can rebuild for %s, run again with --yes\n", got.NodeArch)
				default:
					_, _ = fmt.Fprintln(w, got.Reason)
				}
			}, nil
		}}, args, stdout, stderr, lookupEnv)
}
