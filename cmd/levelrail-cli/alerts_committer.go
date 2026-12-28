package main

import (
	"context"
	"flag"
	"fmt"
	"io"
)

func runAlertsCommitter(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: b80fa20b7600
	var on, off bool
	usage := func(p string) string {
		return fmt.Sprintf("Usage:\n  %s alerts committer <app> [--on|--off] [flags]\n\nMails the pusher of a failed deploy when their commit address belongs to a user.\n%s", p, commonFlagsHelp)
	}
	return runAPICmd(prog, apiCmd{label: "alerts committer", usage: usage, args: 1,
		setup: func(fs *flag.FlagSet) {
			fs.BoolVar(&on, "on", false, "turn the mail on")
			fs.BoolVar(&off, "off", false, "turn the mail off")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			if on && off {
				return nil, nil, newValidationError("choose --on or --off")
			}
			got, err := c.GetCommitterNotify(ctx, pos[0])
			if err == nil && (on || off) {
				got, err = c.SetCommitterNotify(ctx, pos[0], on)
			}
			if err != nil {
				return nil, nil, err
			}
			return got, func(w io.Writer) { _, _ = fmt.Fprintf(w, "enabled: %t\n", got.Enabled) }, nil
		}}, args, stdout, stderr, lookupEnv)
}
