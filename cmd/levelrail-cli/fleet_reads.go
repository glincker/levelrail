package main

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"text/tabwriter"
)

// runAppsAutoscaleList implements "apps autoscale list".
func runAppsAutoscaleList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 0c68853ace9c
	usage := fmt.Sprintf("Usage:\n  %s apps autoscale list [flags]   every app with an autoscale policy\n", prog)
	c, code, ok := parseCLICall(prog, "apps autoscale list", usage, args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	res, err := c.client.FleetAutoscale(bg())
	if err != nil {
		return c.fail(fmt.Errorf("apps autoscale list: %w", err))
	}
	return c.render(res, func() {
		if len(res.Apps) == 0 {
			_, _ = fmt.Fprintln(c.stdout, "no app has an autoscale policy")
			return
		}
		tw := tabwriter.NewWriter(termWriter(c.stdout), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "APP\tMIN\tMAX\tNOW\tDESIRED\tMETRIC\tTARGET\tSTATUS")
		for _, app := range slices.Sorted(maps.Keys(res.Apps)) {
			s := res.Apps[app]
			_, _ = fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%d\t%s\t%g\t%s\n", sanitizeServerText(app), s.MinReplicas, s.MaxReplicas, s.Current, s.Desired, sanitizeServerText(s.Metric), s.Target, sanitizeServerText(string(s.Condition.Reason)))
		}
		_ = tw.Flush()
	})
}

// runFlagsListAll implements "flags list" with no app.
func runFlagsListAll(client *Client, stdout, stderr io.Writer, jsonOut bool, of outputFlags) int {
	res, err := client.FleetFeatureFlags(bg())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list feature flags: %w", err))
	}
	return writeResult(stdout, stderr, of, res, func() {
		if len(res.Apps) == 0 {
			_, _ = fmt.Fprintln(stdout, "no feature flags")
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "APP\tID\tKEY\tNAME\tENABLED\tROLLOUT")
		for _, app := range slices.Sorted(maps.Keys(res.Apps)) {
			for _, f := range res.Apps[app] {
				_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%t\t%d%%\n", sanitizeServerText(app), sanitizeServerText(f.ID), sanitizeServerText(f.Key), sanitizeServerText(f.Name), f.Enabled, f.RolloutPercentage)
			}
		}
		_ = tw.Flush()
	})
}

// runFormsRecent implements "forms recent".
func runFormsRecent(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseFormsCall(prog, "forms recent", args, stderr, lookupEnv, 0)
	if !ok {
		return code
	}
	res, err := c.client.FleetFormSubmissions(bg(), c.limit)
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("forms recent: %w", err))
	}
	return writeResult(stdout, stderr, c.of, res, func() {
		if len(res.Submissions) == 0 {
			_, _ = fmt.Fprintln(stdout, "no submissions")
		}
		for _, s := range res.Submissions {
			fields := make([]string, 0, len(s.Fields))
			for _, k := range slices.Sorted(maps.Keys(s.Fields)) {
				fields = append(fields, k+"="+s.Fields[k])
			}
			_, _ = fmt.Fprintf(stdout, "%s  %s/%s  #%d  %s\n", s.CreatedAt.Format("2006-01-02 15:04"), sanitizeServerText(s.App), sanitizeServerText(s.Form), s.ID, sanitizeServerText(strings.Join(fields, " ")))
		}
		if res.Denied {
			_, _ = fmt.Fprintln(stdout, "some apps have entries you may not read")
		}
		if len(res.Unreadable) > 0 {
			_, _ = fmt.Fprintf(stdout, "some entries could not be read in: %s\n", sanitizeServerText(strings.Join(res.Unreadable, ", ")))
		}
	})
}
