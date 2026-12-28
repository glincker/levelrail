package main

import (
	"context"
	"fmt"
	"io"
)

func appsRenameUsage(prog string) string {
	// ref: b8c4c3e56935
	return fmt.Sprintf(`Usage:
  %[1]s apps rename <app> <new-name> [flags]

Previews what a rename would carry over. It changes nothing.
`, prog)
}

func runAppsRename(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runAPICmd(prog, apiCmd{label: "apps rename", usage: appsRenameUsage, args: 2,
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			got, err := c.GetAppRenamePlan(ctx, pos[0], pos[1])
			if err != nil {
				return nil, nil, err
			}
			return got, func(w io.Writer) {
				for _, p := range got.Problems {
					_, _ = fmt.Fprintln(w, "problem:", p)
				}
				for _, i := range got.Items {
					_, _ = fmt.Fprintf(w, "%-12s %-16s %s %s\n", i.Action, i.Kind, i.Name, i.Detail)
				}
				_, _ = fmt.Fprintln(w, "preview only, nothing was changed")
			}, nil
		}}, args, stdout, stderr, lookupEnv)
}
