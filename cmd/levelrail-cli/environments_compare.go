package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func environmentsCompareUsage(prog string) string {
	// ref: ea2397ed0c6b
	return fmt.Sprintf(`Usage:
  %[1]s environments compare <env-a-id> <env-b-id> --project <id> [flags]

Compares the app settings of two environments of one project: health check,
memory, CPU, port, strategy, volume paths, processes and variable names.
Variable values are never read or shown.

Flags:
  --project ID       project that owns both environments (required)
  --exit-code        exit 1 when something is worth a look
  --copy-health APP  show the plan to copy a health check onto APP
  --confirm PLAN     with --copy-health, apply exactly the plan that was shown
`, prog)
}

func runEnvironmentsCompare(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "environments compare", "print the comparison as JSON to stdout and nothing else", stderr)
	project := fs.String("project", "", "project id (required)")
	exitCodeFlag := fs.Bool("exit-code", false, "exit 1 when something is worth a look")
	copyTo := fs.String("copy-health", "", "app to copy the health check onto")
	confirm := fs.String("confirm", "", "apply the plan with this id")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, environmentsCompareUsage(prog)) }
	var ids []string
	for len(args) > 0 && len(ids) < 2 && !strings.HasPrefix(args[0], "-") {
		ids, args = append(ids, args[0]), args[1:]
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if len(ids) != 2 || *project == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("two environment ids and --project are required"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	diff, err := client.GetEnvironmentSettingsDiff(ctx, *project, ids[0], ids[1])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("compare environments: %w", err))
	}
	if *copyTo == "" {
		code := writeScheduledTaskResult(stdout, stderr, of, diff, func() { printSettingsDiff(stdout, diff) })
		if code == exitOK && *exitCodeFlag && diff.Look > 0 {
			return exitCheckFailed
		}
		return code
	}

	var plan *apiclient.EnvironmentHealthCopy
	for _, app := range diff.Apps {
		if app.HealthCopy != nil && app.HealthCopy.TargetApp == *copyTo {
			plan = app.HealthCopy
		}
	}
	switch {
	case plan == nil:
		return reportError(stdout, stderr, jsonOut, newValidationError("no health check to copy onto %q: it needs a paired app with one, while it has none", *copyTo))
	case !plan.Allowed:
		return reportError(stdout, stderr, jsonOut, newValidationError("%s", plan.Reason))
	case *confirm == "":
		return writeScheduledTaskResult(stdout, stderr, of, plan, func() {
			_, _ = fmt.Fprintf(stdout, "copy the health check of %s onto %s\n  old: %s\n  new: %s\n", plan.SourceApp, plan.TargetApp, plan.Before, plan.After)
			if plan.PortDiffers {
				_, _ = fmt.Fprintln(stdout, "note: the two apps use different ports, check that the probe fits")
			}
			_, _ = fmt.Fprintln(stdout, "no redeploy or restart now: readiness gates the next deploy, a liveness check starts right away")
			_, _ = fmt.Fprintf(stdout, "apply with: %s environments compare %s %s --project %s --copy-health %s --confirm %s\n",
				prog, ids[0], ids[1], *project, plan.TargetApp, plan.Plan)
		})
	case *confirm != plan.Plan:
		return reportError(stdout, stderr, jsonOut, newValidationError("the health check changed since that plan was shown, run --copy-health again"))
	}
	if err := client.CopyAppHealth(ctx, *plan); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("copy health check to %q: %w", plan.TargetApp, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, plan, func() {
		_, _ = fmt.Fprintf(stdout, "health check of %s copied onto %s\n", plan.SourceApp, plan.TargetApp)
	})
}

func printSettingsDiff(out io.Writer, diff apiclient.EnvironmentSettingsDiff) {
	if len(diff.Apps) == 0 {
		_, _ = fmt.Fprintln(out, "no apps to compare")
		return
	}
	value := func(s string) string {
		if s == "" {
			return "none"
		}
		return s
	}
	for _, app := range diff.Apps {
		switch app.Status {
		case "missing_in_a":
			_, _ = fmt.Fprintf(out, "%s: not found or not visible to you in %s\n", app.AppB, diff.A.Name)
		case "missing_in_b":
			_, _ = fmt.Fprintf(out, "%s: not found or not visible to you in %s\n", app.AppA, diff.B.Name)
		case "cannot_pair":
			_, _ = fmt.Fprintf(out, "%s: cannot pair, several apps share the name %s\n", app.AppA+app.AppB, app.Key)
		default:
			_, _ = fmt.Fprintf(out, "%s: %s and %s\n", app.Key, app.AppA, app.AppB)
			if len(app.Items) == 0 {
				_, _ = fmt.Fprintln(out, "  same settings")
			}
			for _, it := range app.Items {
				label := "usually on purpose"
				if it.Group == "look" {
					label = "worth a look"
				}
				_, _ = fmt.Fprintf(out, "  [%s] %s: %s=%s, %s=%s\n", label, it.Field, diff.A.Name, value(it.A), diff.B.Name, value(it.B))
			}
		}
	}
	_, _ = fmt.Fprintf(out, "%d worth a look\n", diff.Look)
}
