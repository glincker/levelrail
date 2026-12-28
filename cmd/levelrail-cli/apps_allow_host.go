package main

import (
	"context"
	"flag"
	"fmt"
	"io"
)

func runAppsAllowHost(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: ebf9f35a58d3
	var apply bool
	usage := func(p string) string {
		return fmt.Sprintf("Usage:\n  %s apps allow-host <app> [--apply] [flags]\n\nShows the domain the app refuses. --apply adds it to the app's allowed hosts\nvariable; without one, use apps repo-fix to open a pull request.\n%s", p, commonFlagsHelp)
	}
	return runAPICmd(prog, apiCmd{label: "apps allow-host", usage: usage, args: 1,
		setup: func(fs *flag.FlagSet) { fs.BoolVar(&apply, "apply", false, "add the host to the variable") },
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			get := c.GetAllowHost
			if apply {
				get = c.ApplyAllowHost
			}
			got, err := get(ctx, pos[0])
			if err != nil {
				return nil, nil, err
			}
			return got, func(w io.Writer) {
				switch {
				case got.Applied:
					_, _ = fmt.Fprintf(w, "%s updated, redeploy to apply\n", got.Variable)
				case got.Action == "env":
					_, _ = fmt.Fprintf(w, "%s is refused. --apply sets %s=%s\n", got.Host, got.Variable, got.Value)
				case got.Action == "repo_fix":
					_, _ = fmt.Fprintf(w, "%s is refused. Run: apps repo-fix for deploy %s\n", got.Host, got.DeployID)
				case got.Action == "manual":
					_, _ = fmt.Fprintf(w, "%s is refused. Add it to the %s allowed hosts setting\n", got.Host, got.Framework)
				default:
					_, _ = fmt.Fprintln(w, "no refused host found")
				}
			}, nil
		}}, args, stdout, stderr, lookupEnv)
}
