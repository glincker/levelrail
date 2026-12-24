package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const memoryLimitStatusApplied = "applied"

// auditMemoryResult is the one JSON document of "apps audit fix memory".
type auditMemoryResult struct {
	Applied bool                               `json:"applied"`
	Plan    apiclient.FleetMemoryPlan          `json:"plan"`
	Limits  []apiclient.FleetMemoryLimit       `json:"limits"`
	Result  *apiclient.FleetMemoryLimitsResult `json:"result,omitempty"`
}

// runAppsAuditFix is "apps audit fix memory": a preview unless --yes is given.
func runAppsAuditFix(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 4b892a5dc263
	label := "apps audit fix memory"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the plan and results as JSON to stdout and nothing else", stderr)
	names := fs.String("names", "", "comma separated app names (default: every app with a suggested value)")
	yes := fs.Bool("yes", false, "set the limits; without it only the list is shown")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps audit fix memory [--names a,b] [--yes] [flags]\n\nSuggests a memory limit for every app without one, from its own usage. A running container takes the limit at once, nothing restarts.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() != 1 || fs.Arg(0) != "memory" {
		return reportError(stdout, stderr, jsonOut, newValidationError("say what to fix: %s apps audit fix memory", prog))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	plan, err := client.GetFleetMemoryPlan(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	limits, err := pickMemoryLimits(&plan, splitCSV(*names))
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	out := auditMemoryResult{Plan: plan, Limits: limits}
	failed := false
	if *yes && len(limits) > 0 {
		if !jsonOut {
			_, _ = fmt.Fprintln(stderr, "plan:")
			printMemoryPlan(stderr, plan)
		}
		res, err := client.SetFleetMemoryLimits(ctx, limits)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
		}
		out.Applied, out.Result = res.Counts[memoryLimitStatusApplied] > 0, &res
		failed = res.Counts[memoryLimitStatusApplied] < len(res.Results)
	}
	code := writeScheduledTaskResult(stdout, stderr, of, out, func() { printMemoryFix(stdout, prog, out) })
	if code == exitOK && failed {
		return exitAPIError
	}
	return code
}

// pickMemoryLimits narrows the plan to names and returns the values to set. A named app
// without a suggested value is an error, because no value is ever guessed.
func pickMemoryLimits(plan *apiclient.FleetMemoryPlan, names []string) ([]apiclient.FleetMemoryLimit, error) {
	if len(names) > 0 {
		kept := make([]apiclient.FleetMemoryPlanApp, 0, len(names))
		for _, name := range names {
			i := slices.IndexFunc(plan.Apps, func(a apiclient.FleetMemoryPlanApp) bool { return a.Name == name })
			if i < 0 {
				return nil, newValidationError("app %q is not in the list: it already has a memory limit, or you cannot see it", name)
			}
			if a := plan.Apps[i]; a.SuggestedBytes == 0 {
				return nil, newValidationError("app %q has no suggested value: %s", name, sanitizeServerText(a.Reason))
			}
			if !slices.ContainsFunc(kept, func(a apiclient.FleetMemoryPlanApp) bool { return a.Name == name }) {
				kept = append(kept, plan.Apps[i])
			}
		}
		plan.Apps = kept
	}
	limits := []apiclient.FleetMemoryLimit{}
	for _, a := range plan.Apps {
		if a.Editable && a.SuggestedBytes > 0 {
			limits = append(limits, apiclient.FleetMemoryLimit{Name: a.Name, MemoryBytes: a.SuggestedBytes})
		}
	}
	return limits, nil
}

func printMemoryPlan(out io.Writer, plan apiclient.FleetMemoryPlan) {
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "APP\tNOW\tP95\tP99\tPEAK\tHISTORY\tCONFIDENCE\tNEW LIMIT\tNOTE")
	for _, a := range plan.Apps {
		usage := func(n int64) string {
			if a.Samples == 0 {
				return "-"
			}
			return humanBytes(n)
		}
		history, limit := "-", "-"
		if a.Samples > 0 {
			history = (time.Duration(a.HistorySeconds) * time.Second).Round(time.Hour).String()
		}
		if a.SuggestedBytes > 0 {
			limit = formatMemoryMiGi(a.SuggestedBytes)
		}
		_, _ = fmt.Fprintf(tw, "%s\tno limit\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", sanitizeServerText(a.Name), usage(a.P95Bytes), usage(a.P99Bytes), usage(a.PeakBytes),
			strings.TrimSuffix(history, "0m0s"), dashIfEmpty(sanitizeServerText(a.Confidence)), limit, dashIfEmpty(sanitizeServerText(a.Reason)))
	}
	_ = tw.Flush()
	for _, s := range plan.Servers {
		total, warn := "unknown", ""
		if s.MemoryBytes > 0 {
			total = humanBytes(s.MemoryBytes)
		}
		if s.OverCommitted {
			warn = "  OVER-COMMITTED: the limits together are above the server's memory"
		}
		_, _ = fmt.Fprintf(out, "server %s: limits %s now, %s more suggested, memory %s%s\n", sanitizeServerText(s.Name), humanBytes(s.LimitBytes), humanBytes(s.SuggestedBytes), total, warn)
	}
}

func printMemoryFix(out io.Writer, prog string, res auditMemoryResult) {
	if res.Result != nil {
		for _, r := range res.Result.Results {
			_, _ = fmt.Fprintf(out, "%s: %s %s: %s\n", sanitizeServerText(r.Name), sanitizeServerText(r.Status), formatMemoryMiGi(r.MemoryBytes), dashIfEmpty(sanitizeServerText(r.Message)))
		}
		return
	}
	if len(res.Plan.Apps) == 0 {
		_, _ = fmt.Fprintln(out, "every app already has a memory limit")
		return
	}
	printMemoryPlan(out, res.Plan)
	if len(res.Limits) == 0 {
		_, _ = fmt.Fprintln(out, "\nnothing to set: no app here has a suggested value")
		return
	}
	names := make([]string, 0, len(res.Limits))
	for _, l := range res.Limits {
		names = append(names, sanitizeServerText(l.Name))
	}
	_, _ = fmt.Fprintf(out, "\npreview only, nothing changed. A running container takes the limit at once, nothing restarts.\nset the limits above: %s apps audit fix memory --names %s --yes\n", prog, strings.Join(names, ","))
}
