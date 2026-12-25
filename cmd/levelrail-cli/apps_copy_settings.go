package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

const appCopyWouldCopy = "would_copy"

var appCopySections = []string{"rollout", "auto_rollback", "slo_rollback", "deploy_safety", "cancel_superseded", "restart_schedule"}

// runAppsCopySettings implements "apps copy-settings": a preview, and with --yes the copy it showed.
func runAppsCopySettings(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 68bf28427326
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps copy-settings", "print one JSON document to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsCopySettingsUsage(prog)) }
	to := fs.String("to", "", "comma separated target apps")
	tag := fs.String("tag", "", "copy to every app carrying this tag")
	env := fs.String("env", "", "copy to every app in this environment (name or ID)")
	project := fs.String("project", "", "copy to every app in this project (ID)")
	only := fs.String("only", "", "comma separated: "+strings.Join(appCopySections, ", "))
	reset := fs.Bool("reset", false, "also reset settings the source leaves at the default")
	spread := fs.Int("spread", 0, "move each app's restart time by a fixed offset below this many minutes")
	yes := fs.Bool("yes", false, "apply the copy; without it only the preview is printed")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "apps copy-settings", "the app to copy from", 1)
	if !ok {
		return exitUsage
	}
	req := apiclient.AppSettingsCopyRequest{
		To:       apiclient.AppSettingsCopyTargets{Names: appCopyList(*to), Tag: *tag, Environment: *env, Project: *project},
		Sections: appCopyList(*only), DryRun: true, ResetEmpty: *reset, SpreadMinutes: *spread,
	}
	if err := checkAppCopyRequest(req); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	res, err := client.CopyAppSettings(ctx, rest[0], req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, copySafeError(err))
	}
	for _, row := range res.Results {
		if row.Status == appCopyWouldCopy {
			req.Expected = append(req.Expected, row)
		}
	}
	if *yes && len(req.Expected) > 0 {
		printAppCopy(stderr, res)
		req.DryRun = false
		if res, err = client.CopyAppSettings(ctx, rest[0], req); err != nil {
			return reportError(stdout, stderr, jsonOut, copySafeError(err))
		}
	}
	if rc := writeScheduledTaskResult(stdout, stderr, of, res, func() { printAppCopy(stdout, res) }); rc != exitOK {
		return rc
	}
	return appCopyExitCode(res, *yes)
}

func appCopyList(raw string) []string {
	var out []string
	for _, v := range strings.Split(raw, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func checkAppCopyRequest(req apiclient.AppSettingsCopyRequest) error {
	filtered := req.To.Tag != "" || req.To.Environment != "" || req.To.Project != ""
	if len(req.To.Names) == 0 && !filtered {
		return newValidationError("pick the target apps with --to, --tag, --env or --project")
	}
	if len(req.To.Names) > 0 && filtered {
		return newValidationError("use either --to or --tag, --env and --project, not both")
	}
	for _, s := range req.Sections {
		if !slices.Contains(appCopySections, s) {
			return newValidationError("--only takes %s, got %q", strings.Join(appCopySections, ", "), s)
		}
	}
	if req.SpreadMinutes < 0 {
		return newValidationError("--spread takes a number of minutes above zero")
	}
	if req.SpreadMinutes > 0 && !slices.Contains(req.Sections, "restart_schedule") {
		return newValidationError("--spread needs --only to include restart_schedule")
	}
	return nil
}

func appCopyExitCode(res apiclient.AppSettingsCopyResponse, apply bool) int {
	switch {
	case res.Counts["failed"] > 0 || res.Counts["denied"] > 0 || res.Counts["not_found"] > 0:
		return exitAPIError
	case apply && (res.Counts["changed"] > 0 || res.Counts["invalid"] > 0 || res.Counts["protected"] > 0):
		return exitCheckFailed
	}
	return exitOK
}

func printAppCopy(out io.Writer, res apiclient.AppSettingsCopyResponse) {
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "APP\tSETTING\tNOW\tAFTER\tSTATUS")
	for _, row := range res.Results {
		section, before, after := row.Section, appCopyShown(row.Before), appCopyShown(row.After)
		if section == "" {
			section, before, after = "all", "", ""
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", sanitizeServerText(row.App), sanitizeServerText(section), before, after, sanitizeServerText(row.Status))
	}
	_ = tw.Flush()
	for _, row := range res.Results {
		if row.Message != "" && row.Status != "source_empty" {
			_, _ = fmt.Fprintf(out, "%s %s: %s\n", sanitizeServerText(row.App), sanitizeServerText(row.Section), sanitizeServerText(row.Message))
		}
	}
	for _, w := range res.Warnings {
		_, _ = fmt.Fprintf(out, "Warning: %s\n", sanitizeServerText(w.Message))
	}
	switch {
	case !res.DryRun:
		_, _ = fmt.Fprintf(out, "%d setting(s) copied from %s.\n", res.Counts["copied"], sanitizeServerText(res.From))
	case res.Counts[appCopyWouldCopy] == 0:
		_, _ = fmt.Fprintln(out, "Nothing to copy.")
	default:
		_, _ = fmt.Fprintf(out, "Preview: %d setting(s) would be copied from %s. --yes applies them. No app is restarted or deployed.\n", res.Counts[appCopyWouldCopy], sanitizeServerText(res.From))
	}
}

func appCopyShown(value string) string {
	if value == "" {
		return "default"
	}
	return sanitizeServerText(value)
}

func appsCopySettingsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps copy-settings <from> (--to a,b | --tag T | --env E | --project P) [--only LIST] [--yes]

Copies deploy settings from one app to others. Prints what would change for
every app and stops there; --yes applies exactly that. No app is restarted or
deployed. Protected apps, apps in protected environments and apps you may not
deploy are reported and left alone. A setting the source leaves at the default
is not copied unless you pass --reset.

Settings: rollout, auto_rollback, slo_rollback, deploy_safety, cancel_superseded
and restart_schedule. The last one restarts the target apps later on that
schedule, so it is copied only when --only names it.

Flags:
  --to, --tag, --env, --project   select the target apps
  --only LIST                     copy only these settings
  --reset                         also reset what the source leaves at the default
  --spread N                      spread copied restart times over N minutes
  --yes                           apply; a target that changed since the preview is skipped
  --token, --api-url, --profile, --json, --output, --query   as for other commands
`, prog)
}
