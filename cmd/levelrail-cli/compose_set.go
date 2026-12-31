package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runComposeSet lists stack service sizes, or overrides one so it survives redeploys.
func runComposeSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: ae27836ffd08
	var service string
	var memoryMB, replicas int
	var cpus float64
	var reset bool
	cmd, code, ok := parseComposeCmd(prog, "compose set", "compose set <app> [--service S [--memory-mb N] [--cpus N] [--replicas N] | --service S --reset]", args, 1, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&service, "service", "", "service to change; without it the sizes are listed")
		fs.IntVar(&memoryMB, "memory-mb", -1, "memory cap in MiB, 0 returns to the file")
		fs.Float64Var(&cpus, "cpus", -1, "CPU cap in cores, 0 returns to the file")
		fs.IntVar(&replicas, "replicas", -1, "replica count, 0 returns to the file")
		fs.BoolVar(&reset, "reset", false, "drop every override of the service")
	})
	if !ok {
		return code
	}
	ctx, app := context.Background(), cmd.args[0]
	list, err := cmd.client.ComposeOverridesFor(ctx, app)
	if err != nil {
		return reportError(stdout, stderr, cmd.json, fmt.Errorf("list service sizes: %w", err))
	}
	if service == "" {
		return renderOrFail(stdout, stderr, cmd.of, list, func() {
			tw := tabwriter.NewWriter(termWriter(stdout), 0, 4, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "SERVICE\tFILE\tOVERRIDE\tDIFFERS")
			for _, s := range list.Services {
				_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%t\n", s.Service, composeSizeText(s.File), composeSizeText(s.Override), s.Differs)
			}
			_ = tw.Flush()
		})
	}
	var size apiclient.ComposeServiceSize
	found := false
	for _, s := range list.Services {
		if s.Service == service {
			size, found = s.Override, true
		}
	}
	if !found {
		return reportError(stdout, stderr, cmd.json, newValidationError("no service named %s", service))
	}
	if reset {
		size = apiclient.ComposeServiceSize{}
	} else {
		// Flags left out keep the override already stored.
		if memoryMB >= 0 {
			size.MemoryBytes = int64(memoryMB) << 20
		}
		if cpus >= 0 {
			size.NanoCPUs = int64(cpus * 1e9)
		}
		if replicas >= 0 {
			size.Replicas = replicas
		}
	}
	res, err := cmd.client.SetComposeOverride(ctx, app, service, size)
	if err != nil {
		return reportError(stdout, stderr, cmd.json, fmt.Errorf("set service size: %w", err))
	}
	return renderOrFail(stdout, stderr, cmd.of, res, func() {
		_, _ = fmt.Fprintf(stdout, "%s: override %s\n", res.Service, composeSizeText(res.Override))
	})
}

func composeSizeText(s apiclient.ComposeServiceSize) string {
	if s == (apiclient.ComposeServiceSize{}) {
		return "-"
	}
	return fmt.Sprintf("mem=%dMiB cpu=%g replicas=%d", s.MemoryBytes>>20, float64(s.NanoCPUs)/1e9, s.Replicas)
}
