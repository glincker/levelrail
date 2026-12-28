package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func nodesDiskGrowUsage(prog string) string {
	// ref: 4ba0517fc480
	return fmt.Sprintf(`Usage:
  %[1]s nodes disk-grow <node> [--yes] [flags]

Shows unused space behind the root filesystem. With --yes it grows the partition
and filesystem (ext4 and xfs only, never shrinks) after asking for your password.
`, prog)
}

func runNodesDiskGrow(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var yes bool
	return runAPICmd(prog, apiCmd{label: "nodes disk-grow", usage: nodesDiskGrowUsage, args: 1,
		setup: func(fs *flag.FlagSet) { fs.BoolVar(&yes, "yes", false, "grow the disk") },
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			var got apiclient.NodeDiskGrow
			var err error
			if yes {
				got, err = withStepUp(stderr, func(p *apiclient.StepUpProof) (apiclient.NodeDiskGrow, error) {
					return c.GrowNodeDisk(ctx, pos[0], "GROW", p)
				})
			} else {
				got, err = c.GetNodeDiskGrow(ctx, pos[0])
			}
			if err != nil {
				return nil, nil, err
			}
			return got, func(w io.Writer) {
				switch {
				case got.Applied:
					_, _ = fmt.Fprintf(w, "grew %s by %d MiB\n", got.Device, got.UnusedBytes>>20)
				case got.CanGrow:
					_, _ = fmt.Fprintf(w, "%d MiB unused on %s, run again with --yes\n", got.UnusedBytes>>20, got.Device)
				default:
					_, _ = fmt.Fprintln(w, got.Reason)
					for _, s := range got.ManualSteps {
						_, _ = fmt.Fprintln(w, "  "+s)
					}
				}
			}, nil
		}}, args, stdout, stderr, lookupEnv)
}
