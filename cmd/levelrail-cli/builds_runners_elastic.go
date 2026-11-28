package main

import (
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runBuildsRunnersGroup routes "builds runners": the plain list, or the elastic subcommands.
func runBuildsRunnersGroup(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 {
		switch args[0] {
		case "elastic":
			return runBuildsRunnersElastic(prog, args[1:], stdout, stderr, lookupEnv)
		}
	}
	return runBuildsRunners(prog, args, stdout, stderr, lookupEnv)
}

// runBuildsRunnersElastic implements "builds runners elastic preview": the dry run plan, never an action.
func runBuildsRunnersElastic(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, buildsUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "preview":
	default:
		_, _ = fmt.Fprint(stderr, buildsUsage(prog))
		return exitUsage
	}
	c, code, ok := parseBuildsCall(prog, "builds runners elastic preview", args[1:], stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	p, err := c.client.GetElasticRunnersPreview(bg())
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("builds runners elastic preview: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, c.of, p, func() { printElasticPreview(stdout, p) })
}

func printElasticPreview(stdout io.Writer, p apiclient.ElasticPreview) {
	_, _ = fmt.Fprintf(stdout, "Elastic runners: enabled %t, dry run %t, account %q\n", p.Enabled, p.Settings.DryRun, p.Settings.AccountID)
	_, _ = fmt.Fprintf(stdout, "Demand: %d, would create: %d, would destroy: %d, refused: %d\n", len(p.Demands), len(p.Provisions), len(p.Destroys), len(p.Refusals))
	for _, v := range p.Provisions {
		_, _ = fmt.Fprintf(stdout, "  create %s %s in %s (%.2f USD a month)\n", v.Arch, v.Size, v.Region, v.MonthlyUSD)
	}
	for _, d := range p.Destroys {
		_, _ = fmt.Fprintf(stdout, "  destroy %s: %s\n", d.RunnerID, d.Reason)
	}
	for _, r := range p.Refusals {
		_, _ = fmt.Fprintf(stdout, "  refused %s [%s]: %s\n", r.Arch, r.Code, r.Reason)
	}
}
