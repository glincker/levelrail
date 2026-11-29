package main

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runBuildsDrivers implements "builds drivers" and "builds drivers set <name>".
func runBuildsDrivers(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 && args[0] == "set" {
		return runBuildsDriversSet(prog, args[1:], stdout, stderr, lookupEnv)
	}
	c, code, ok := parseBuildsCall(prog, "builds drivers", args, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	rs, err := c.client.GetBuildRunners(bg())
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("builds drivers: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, c.of, rs, func() { printBuildDrivers(stdout, rs) })
}

func runBuildsDriversSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseBuildsCall(prog, "builds drivers set", args, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	if len(c.rest) != 1 {
		return reportError(stdout, stderr, c.jsonO, newValidationError("builds drivers set needs exactly one driver name"))
	}
	res, err := c.client.PutRuntimeSetting(bg(), "build.driver", apiclient.RuntimeSettingWrite{Value: strings.ToLower(c.rest[0])})
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("builds drivers set: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, c.of, res, func() {
		_, _ = fmt.Fprintf(stdout, "build.driver set to %v", res.Value)
		if res.PendingRestart {
			_, _ = fmt.Fprint(stdout, " (applies after a control plane restart)")
		}
		_, _ = fmt.Fprintln(stdout)
	})
}

func capabilityChips(c apiclient.DeployDriverCapabilities) string {
	var chips []string
	for _, f := range []struct {
		on   bool
		name string
	}{{c.StageEvents, "stage events"}, {c.PerStageCache, "per stage cache"}, {c.Rootless, "rootless"}} {
		if f.on {
			chips = append(chips, f.name)
		}
	}
	if len(c.Platforms) > 0 {
		chips = append(chips, strings.Join(c.Platforms, " "))
	}
	if len(chips) == 0 {
		return "-"
	}
	return strings.Join(chips, ", ")
}

func printBuildDrivers(stdout io.Writer, rs apiclient.BuildRunners) {
	_, _ = fmt.Fprintf(stdout, "Control plane driver: %s\n", rs.Driver)
	if rs.PickReason != "" {
		_, _ = fmt.Fprintf(stdout, "Next build: %s\n", rs.PickReason)
	}
	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NODE\tDRIVER\tCAPABILITIES\tNOTES")
	for _, r := range rs.Runners {
		var notes []string
		if r.Elastic {
			notes = append(notes, "elastic")
		}
		if r.Picked {
			notes = append(notes, "picked")
		}
		for _, why := range []string{r.SkipReason, r.DriverSkip} {
			if why != "" {
				notes = append(notes, "skipped: "+why)
			}
		}
		note := "-"
		if len(notes) > 0 {
			note = strings.Join(notes, "; ")
		}
		if len(r.DriverCapabilities) == 0 {
			_, _ = fmt.Fprintf(tw, "%s\t-\t-\t%s\n", r.Name, note)
			continue
		}
		for i, d := range r.DriverCapabilities {
			n := "-"
			if i == 0 {
				n = note
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", r.Name, d.Name, capabilityChips(d.Capabilities), n)
		}
	}
	_ = tw.Flush()
}
