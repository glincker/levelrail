package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runAppsErrorTrackingApply(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 2dbd4447f12a
	req := apiclient.ErrorTrackingApplyRequest{Remove: verb == "remove"}
	label := "apps error-tracking " + verb
	usage := func(p string) string {
		return fmt.Sprintf("Usage:\n  %s %s <app> [--preview] [--overwrite] [--confirm] [flags]\n%s", p, label, commonFlagsHelp)
	}
	return runAPICmd(prog, apiCmd{label: label, usage: usage, args: 1,
		setup: func(fs *flag.FlagSet) {
			fs.BoolVar(&req.Preview, "preview", false, "show the env change only")
			fs.BoolVar(&req.Overwrite, "overwrite", false, "replace a SENTRY_DSN that points elsewhere")
			fs.BoolVar(&req.Confirm, "confirm", false, "confirm a change in a protected environment")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			got, err := c.ApplyErrorTracking(ctx, pos[0], req)
			if err != nil {
				return nil, nil, err
			}
			return got, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "%s: %s\n", got.Key, got.State)
				switch {
				case !got.Applied:
					_, _ = fmt.Fprintln(w, "nothing changed yet")
				case got.Deploy != nil:
					_, _ = fmt.Fprintf(w, "redeploy: %s\n", got.Deploy.State)
				}
			}, nil
		}}, args, stdout, stderr, lookupEnv)
}
