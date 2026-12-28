package main

import (
	"context"
	"flag"
	"fmt"
	"io"
)

func runAppsPredeploySuggest(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 23a107d63ea4
	var apply bool
	usage := func(p string) string {
		return fmt.Sprintf("Usage:\n  %s apps predeploy-suggest <app> [--apply] [flags]\n\nProposes the migration command the repository calls for. --apply saves it as\nthe pre-deploy hook without deploying.\n%s", p, commonFlagsHelp)
	}
	return runAPICmd(prog, apiCmd{label: "apps predeploy-suggest", usage: usage, args: 1,
		setup: func(fs *flag.FlagSet) { fs.BoolVar(&apply, "apply", false, "save the proposed command") },
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			got, err := c.GetPredeploySuggestion(ctx, pos[0])
			if err != nil {
				return nil, nil, err
			}
			if apply {
				if got.Suggestion == nil {
					return nil, nil, newValidationError("no migration command to apply")
				}
				got, err = c.ApplyPredeploySuggestion(ctx, pos[0], got.Suggestion.Command)
				if err != nil {
					return nil, nil, err
				}
			}
			return got, func(w io.Writer) {
				switch {
				case apply:
					_, _ = fmt.Fprintf(w, "pre-deploy command saved: %s\n", got.Current)
				case got.Current != "":
					_, _ = fmt.Fprintf(w, "already set: %s\n", got.Current)
				case got.Suggestion == nil:
					_, _ = fmt.Fprintln(w, "no migration command detected")
				default:
					_, _ = fmt.Fprintf(w, "%s (%s): %s\n", got.Suggestion.Framework, got.Suggestion.Evidence, got.Suggestion.Command)
				}
			}, nil
		}}, args, stdout, stderr, lookupEnv)
}
