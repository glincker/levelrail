package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/healthpreset"
)

// Each probe tries every candidate path, so only a few apps are probed at once.
const healthDiscoverParallel = 3

type healthPlanRow struct {
	App string `json:"app"`
	// Path is the first path that answered, empty when none did.
	Path   string   `json:"path,omitempty"`
	Also   []string `json:"also_answered,omitempty"`
	Result string   `json:"result"`
	Detail string   `json:"detail,omitempty"`
	// shown is the health config the plan was built from.
	shown *serviceHealth
}

type healthPlan struct {
	Applied bool            `json:"applied"`
	Apps    []healthPlanRow `json:"apps"`
}

const (
	healthRowPlanned = "planned"
	healthRowNoPath  = "no path"
	healthRowApplied = "applied"
	healthRowSkipped = "skipped"
	healthRowFailed  = "failed"

	healthChangedDetail = "health config changed since the plan"
)

func hasHealthCheck(h *serviceHealth) bool {
	// ref: d1a29b3fabdf
	return h != nil && (h.Readiness != nil || h.Liveness != nil)
}

// runAppsHealthDiscoverAll is "apps health discover --all [--apply]".
func runAppsHealthDiscoverAll(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "apps health discover --all"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the plan and results as JSON to stdout and nothing else", stderr)
	var all, apply bool
	fs.BoolVar(&all, "all", false, "probe every app that has no health check")
	fs.BoolVar(&apply, "apply", false, "save the path that answered as the readiness check (no redeploy or restart)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps health discover --all [--apply] [flags]\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() > 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--all takes no app name"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	audit, err := client.GetFleetAudit(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}

	plan := healthPlan{Applied: apply, Apps: planHealthChecks(ctx, client, audit.NoHealthCheck)}
	failed := false
	if apply {
		if !jsonOut {
			_, _ = fmt.Fprintln(stderr, "plan:")
			printHealthPlan(stderr, plan)
		}
		for i := range plan.Apps {
			applyHealthRow(ctx, client, &plan.Apps[i])
			failed = failed || plan.Apps[i].Result == healthRowFailed
		}
	}
	code := writeScheduledTaskResult(stdout, stderr, of, plan, func() {
		if len(plan.Apps) == 0 {
			_, _ = fmt.Fprintln(stdout, "every app already has a health check")
			return
		}
		printHealthPlan(stdout, plan)
		if apply {
			_, _ = fmt.Fprintln(stdout, "\nnothing was redeployed or restarted; the next deploy waits for the new check")
		} else {
			_, _ = fmt.Fprintf(stdout, "\nnothing changed; run %s apps health discover --all --apply to save the paths above\n", prog)
		}
	})
	if code == exitOK && failed {
		return exitAPIError
	}
	return code
}

func planHealthChecks(ctx context.Context, client *Client, apps []string) []healthPlanRow {
	rows := make([]healthPlanRow, len(apps))
	slots := make(chan struct{}, healthDiscoverParallel)
	var wg sync.WaitGroup
	for i, app := range apps {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			rows[i] = planHealthRow(ctx, client, app)
		}()
	}
	wg.Wait()
	return rows
}

func planHealthRow(ctx context.Context, client *Client, app string) healthPlanRow {
	row := healthPlanRow{App: app, Result: healthRowFailed}
	current, err := client.GetAppHealth(ctx, app)
	if err != nil {
		row.Detail = err.Error()
		return row
	}
	row.shown = current.Health
	found, err := client.DiscoverAppHealth(ctx, app)
	if err != nil {
		row.Detail = err.Error()
		return row
	}
	for _, a := range found.Attempts {
		switch {
		case !a.Success:
		case row.Path == "":
			row.Path = a.Path
		default:
			row.Also = append(row.Also, a.Path)
		}
	}
	row.Result = healthRowPlanned
	if row.Path == "" {
		row.Result = healthRowNoPath
	}
	return row
}

// applyHealthRow saves row's path, unless the config changed since the plan was built.
func applyHealthRow(ctx context.Context, client *Client, row *healthPlanRow) {
	if row.Result != healthRowPlanned {
		return
	}
	current, err := client.GetAppHealth(ctx, row.App)
	if err != nil {
		row.Result, row.Detail = healthRowFailed, err.Error()
		return
	}
	before, _ := json.Marshal(row.shown)
	now, _ := json.Marshal(current.Health)
	if hasHealthCheck(current.Health) || string(before) != string(now) {
		row.Result, row.Detail = healthRowSkipped, healthChangedDetail
		return
	}
	health := serviceHealth{}
	if current.Health != nil {
		health = *current.Health
	}
	timing := healthpreset.TimingFor("readiness")
	health.Readiness = &serviceProbe{
		Path:     row.Path,
		Interval: (time.Duration(timing.IntervalSeconds) * time.Second).Nanoseconds(),
		Timeout:  (time.Duration(timing.TimeoutSeconds) * time.Second).Nanoseconds(),
	}
	_, err = client.SetAppHealth(apiclient.WithIfMatch(ctx, current.Revision), row.App, health)
	var apiErr *apiError
	if errors.As(err, &apiErr) && apiErr.Code == "health_changed" {
		row.Result, row.Detail = healthRowSkipped, healthChangedDetail
		return
	}
	if err != nil {
		row.Result, row.Detail = healthRowFailed, err.Error()
		return
	}
	row.Result = healthRowApplied
}

func printHealthPlan(out io.Writer, plan healthPlan) {
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "APP\tNOW\tNEW READINESS\tRESULT\tDETAIL")
	for _, r := range plan.Apps {
		now := "no check"
		if r.shown != nil && r.shown.Startup != nil {
			now = "startup only"
		}
		detail := r.Detail
		if detail == "" && len(r.Also) > 0 {
			detail = "also answered: " + strings.Join(r.Also, ", ")
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", r.App, now, dashIfEmpty(r.Path), r.Result, dashIfEmpty(detail))
	}
	_ = tw.Flush()
}
