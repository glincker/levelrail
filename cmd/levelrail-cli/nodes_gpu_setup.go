package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func nodesGPUSetupUsage(prog string) string {
	// ref: 4f9b420d8bc1
	return fmt.Sprintf(`Usage:
  %[1]s nodes gpu-setup <node> [--yes] [flags]

Shows whether the NVIDIA container toolkit can be installed. With --yes it asks
for your password, installs it and restarts Docker; run again without --yes to follow progress.
`, prog)
}

func runNodesGPUSetup(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var yes bool
	return runAPICmd(prog, apiCmd{label: "nodes gpu-setup", usage: nodesGPUSetupUsage, args: 1,
		setup: func(fs *flag.FlagSet) { fs.BoolVar(&yes, "yes", false, "install and restart Docker") },
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			var got apiclient.GPUSetup
			var err error
			if yes {
				got, err = withStepUp(stderr, func(p *apiclient.StepUpProof) (apiclient.GPUSetup, error) {
					return c.StartGPUSetup(ctx, pos[0], true, p)
				})
			} else {
				got, err = c.GetGPUSetup(ctx, pos[0])
			}
			if err != nil {
				return nil, nil, err
			}
			return got, func(w io.Writer) {
				switch {
				case got.Run.Status != "":
					_, _ = fmt.Fprintf(w, "install %s %s %s\n", got.Run.Status, got.Run.Step, got.Run.Error)
				case got.Supported:
					_, _ = fmt.Fprintf(w, "%s\nrun again with --yes to install\n", got.Warning)
				default:
					_, _ = fmt.Fprintln(w, got.Reason)
				}
			}, nil
		}}, args, stdout, stderr, lookupEnv)
}
