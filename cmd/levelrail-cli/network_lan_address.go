package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func lanAddressUsage(prog string) string {
	// ref: d98d36125415
	return fmt.Sprintf(`Usage:
  %[1]s network-devices lan-address [--apply --yes] [flags]   show whether this server's address moved, and fix what broke
`, prog)
}

// runLANAddress exits with the check-failed code while a move is waiting.
func runLANAddress(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var apply, yes, waiting bool
	code := runAPICmd(prog, apiCmd{label: "network-devices lan-address", usage: lanAddressUsage,
		setup: func(fs *flag.FlagSet) {
			fs.BoolVar(&apply, "apply", false, "apply the fix")
			fs.BoolVar(&yes, "yes", false, "confirm --apply")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			if apply && !yes {
				return nil, nil, newValidationError("--apply rewrites DNS records, add --yes")
			}
			got, err := c.GetLANAddress(ctx)
			if err != nil {
				return nil, nil, err
			}
			if apply && got.Moved {
				if got, err = c.ApplyLANAddress(ctx, got.Current.IP); err != nil {
					return nil, nil, err
				}
			}
			waiting = got.Moved && !got.Applied
			return got, func(w io.Writer) { printLANAddress(w, got) }, nil
		}}, args, stdout, stderr, lookupEnv)
	if code == exitOK && waiting {
		return exitCheckFailed
	}
	return code
}

func printLANAddress(w io.Writer, got apiclient.LANAddressReport) {
	if !got.Moved {
		_, _ = fmt.Fprintf(w, "address unchanged: %s\n", got.Current.IP)
		return
	}
	_, _ = fmt.Fprintf(w, "moved from %s to %s\n", got.Seen.IP, got.Current.IP)
	for _, s := range got.Steps {
		how := "by hand"
		if s.Fixed {
			how = "fixed by --apply"
		}
		_, _ = fmt.Fprintf(w, "  %s (%s)\n", s.ID, how)
	}
	if got.Applied {
		_, _ = fmt.Fprintln(w, "applied")
	}
}
