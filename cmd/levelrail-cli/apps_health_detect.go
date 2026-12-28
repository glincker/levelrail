package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsHealthDetectUsage(prog string) string {
	// ref: 789318a8faec
	return fmt.Sprintf(`Usage:
  %[1]s apps health-detect <app> [--apply] [--path PATH] [flags]

Probes the running app and proposes a health check path. --apply saves it and
restarts the app, and removes it again if the check then fails.
`, prog)
}

func runAppsHealthDetect(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var apply bool
	var path string
	return runAPICmd(prog, apiCmd{label: "apps health-detect", usage: appsHealthDetectUsage, args: 1,
		setup: func(fs *flag.FlagSet) {
			fs.BoolVar(&apply, "apply", false, "save the path and restart")
			fs.StringVar(&path, "path", "", "path to apply instead of the proposed one")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			var got apiclient.HealthDetect
			var err error
			if apply {
				got, err = c.ApplyHealthPath(ctx, pos[0], path)
			} else {
				got, err = c.DetectHealthPath(ctx, pos[0])
			}
			if err != nil {
				return nil, nil, err
			}
			return got, func(w io.Writer) {
				switch {
				case got.Applied:
					_, _ = fmt.Fprintf(w, "health check set to %s, restarting\n", got.Current)
				case got.Proposed == "":
					_, _ = fmt.Fprintln(w, "no path answered with a 2xx status")
				default:
					_, _ = fmt.Fprintf(w, "proposed %s, run again with --apply\n", got.Proposed)
				}
			}, nil
		}}, args, stdout, stderr, lookupEnv)
}
