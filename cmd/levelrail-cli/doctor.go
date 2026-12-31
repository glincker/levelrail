package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/hostprovider"
)

// doctorOutput is the --fix result: the report after fixing plus what was applied or left alone.
type doctorOutput struct {
	OK      bool                            `json:"ok"`
	Checks  []apiclient.DoctorCheckResource `json:"checks"`
	DryRun  bool                            `json:"dry_run"`
	Plan    []apiclient.Fix                 `json:"plan"`
	Applied []apiclient.FixResult           `json:"applied"`
	Skipped []doctorSkippedFix              `json:"skipped"`
	doctorExtras
}

// doctorReportOutput is the plain report plus the extra context lines, additive to the API shape.
type doctorReportOutput struct {
	systemDoctorResource
	doctorExtras
	Summary doctorSummary `json:"summary"`
}

type doctorSkippedFix struct {
	FixID  string `json:"fix_id"`
	Reason string `json:"reason"`
}

// runDoctor runs the control plane's health checks, or local-only ones with no server configured.
func runDoctor(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 && args[0] == "--security-tools" {
		return runDoctorSecurityTools(prog, stdout, stderr)
	}
	if len(args) > 0 && args[0] == "--always-on" {
		return runDoctorAlwaysOn(prog, args[1:], stdout, stderr, lookupEnv)
	}
	if len(args) > 0 {
		switch args[0] {
		case "paths":
			return runDoctorPaths(prog, args[1:], stdout, stderr, lookupEnv)
		case "cloud", "--cloud":
			return runDoctorCloud(prog, args[1:], stdout, stderr, hostprovider.SystemDeps())
		case "client":
			return runDoctorClient(prog, args[1:], stdout, stderr, lookupEnv)
		case "reachability":
			return runDoctorReachability(prog, args[1:], stdout, stderr, lookupEnv)
		case "selftest":
			return runDoctorSelftest(prog, args[1:], stdout, stderr, lookupEnv)
		case "macos":
			return runDoctorMacOS(prog, args[1:], stdout, stderr, lookupEnv)
		case "explain":
			return runDoctorExplain(prog, args[1:], stdout, stderr, lookupEnv)
		case "node":
			return runDoctorNode(prog, args[1:], stdout, stderr, lookupEnv)
		}
	}
	diskOnly := len(args) > 0 && args[0] == "disk"
	if diskOnly {
		args = args[1:]
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "doctor", "print the doctor report as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, doctorUsage(prog)) }
	fix := fs.Bool("fix", false, "print the plan of safe automatic fixes and change nothing (add --apply to run it)")
	apply := fs.Bool("apply", false, "with --fix: apply the plan (asks first on a terminal)")
	yes := fs.Bool("yes", false, "with --fix --apply: apply without asking for confirmation")
	local := fs.Bool("local", false, "run only the local checks (Docker, disk, ports), never contact a control plane")
	failOn := fs.String("fail-on", "", "exit 1 when any check has this status or worse: `fail` or warn (default: fail only in table output)")
	only := fs.String("only", "", "run only these comma-separated check ids or codes")
	bundle := fs.Bool("bundle", false, "write a redacted zip (versions, doctor checks, settings, node state) to attach to a bug report")
	bundlePath := fs.String("bundle-path", "", "with --bundle: where to write the zip (default: levelrail-doctor-bundle-<time>.zip in the current directory)")

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if *failOn != "" && *failOn != "fail" && *failOn != "warn" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--fail-on must be fail or warn"))
	}
	gate := doctorGateOpts{failOn: *failOn, only: splitDoctorOnly(*only)}
	plain := func(ex doctorExtras) func(systemDoctorResource) any {
		return func(r systemDoctorResource) any { return doctorReportOutput{r, ex, summarizeDoctor(r)} }
	}
	ctx := context.Background()

	if *bundle {
		return runDoctorBundle(ctx, *bundlePath, prog, tokenFlag, apiURLFlag, profileFlag, *local, stdout, stderr, lookupEnv, jsonOut)
	}

	if *local || !doctorServerConfigured(tokenFlag, apiURLFlag, profileFlag, prog, lookupEnv) {
		if *fix {
			return reportError(stdout, stderr, jsonOut, newValidationError("--fix needs a control plane: sign in first, or pass --api-url and --token"))
		}
		report := filterDiskChecks(localDoctorReport(ctx, lookupEnv), diskOnly)
		if of.Format == outputTable {
			_, _ = fmt.Fprintln(stderr, "no control plane configured, running local checks only (Docker, disk, ports)")
		}
		ex := doctorExtras{Prog: prog, CLIUpdate: doctorCLIUpdateState(prog, time.Now())}
		return gate.finish(stdout, stderr, of, report, ex, plain(ex))
	}

	target := doctorClientInputFromFlags(prog, tokenFlag, apiURLFlag, profileFlag, lookupEnv)
	managed := doctorOnManagedVM(target)
	if managed && doctorVMStopped(ctx, target, lookupEnv) {
		return reportError(stdout, stderr, jsonOut, vmStoppedError(prog))
	}

	clientFailed := false
	if of.Format == outputTable && !diskOnly && !*fix && !doctorClientChecksOff(lookupEnv) {
		rep := runDoctorClientChecks(ctx, target, doctorClientDepsFromEnv(prog, lookupEnv))
		printDoctorClientHuman(stdout, errorStyler(stdout, false), rep)
		_, _ = fmt.Fprintln(stdout, "\nServer")
		clientFailed = !rep.OK
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ex := doctorExtras{Prog: prog, CLIUpdate: doctorCLIUpdateState(prog, time.Now()), WarmBaseImages: doctorWarmBaseState(ctx, client)}
	report, err := client.GetSystemDoctor(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get system doctor report: %w", err))
	}
	if managed && len(gate.only) == 0 {
		var hidden int
		if report, hidden = markServerOnlyChecks(report); hidden > 0 {
			_, _ = fmt.Fprintf(stderr, "%d findings that apply only to a server are hidden for the VM on this Mac.\n", hidden)
		}
	}
	if diskOnly {
		report = filterDiskChecks(report, true)
		return gate.finish(stdout, stderr, of, report, ex, plain(ex))
	}
	if !*fix {
		code := gate.finish(stdout, stderr, of, report, ex, plain(ex))
		if code == exitOK && clientFailed {
			return exitUsage
		}
		return code
	}

	out, err := applyDoctorFixes(ctx, client, applicableChecks(report), *apply, *yes, stderr)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("%v", err))
	}
	out.doctorExtras = ex
	code := gate.finish(stdout, stderr, of, systemDoctorResource{OK: out.OK, Checks: out.Checks}, ex, func(r systemDoctorResource) any {
		out.OK, out.Checks = r.OK, r.Checks
		return out
	})
	if of.Format == outputTable && of.Query == "" {
		var fixed []string
		for _, a := range out.Applied {
			if string(a.Outcome) == "fixed" {
				fixed = append(fixed, a.FixID)
			}
		}
		printAutoFixHint(ctx, client, prog, fixed, stderr)
	}
	return code
}

// doctorGateOpts holds --fail-on and --only so cron and CI can gate on warnings or a subset.
type doctorGateOpts struct {
	failOn string
	only   []string
}

type doctorSummary struct {
	Ok      int `json:"ok"`
	Warn    int `json:"warn"`
	Fail    int `json:"fail"`
	Unknown int `json:"unknown"`
}

func summarizeDoctor(r systemDoctorResource) doctorSummary {
	var s doctorSummary
	for _, c := range applicableChecks(r).Checks {
		switch c.Status {
		case "ok":
			s.Ok++
		case "warn":
			s.Warn++
		case "fail":
			s.Fail++
		default:
			s.Unknown++
		}
	}
	return s
}

func splitDoctorOnly(v string) []string {
	var ids []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			ids = append(ids, p)
		}
	}
	return ids
}

func (g doctorGateOpts) filter(r systemDoctorResource) systemDoctorResource {
	if len(g.only) == 0 {
		return r
	}
	kept := []doctorCheckResource{}
	for _, c := range r.Checks {
		for _, id := range g.only {
			if c.Code == id || c.CheckID == id {
				kept = append(kept, c)
				break
			}
		}
	}
	r.Checks = kept
	r.OK = summarizeDoctor(r).Fail == 0
	return r
}

func (g doctorGateOpts) finish(stdout, stderr io.Writer, of outputFlags, report systemDoctorResource, ex doctorExtras, wrap func(systemDoctorResource) any) int {
	report = g.filter(report)
	code := finishDoctorExtras(stdout, stderr, of, wrap(report), report, ex)
	if code != exitOK || g.failOn == "" {
		return code
	}
	s := summarizeDoctor(report)
	if s.Fail > 0 || (g.failOn == "warn" && s.Warn > 0) {
		return exitUsage
	}
	return exitOK
}

func doctorServerConfigured(tokenFlag, apiURLFlag, profileFlag, prog string, lookupEnv func(string) (string, bool)) bool {
	if apiURLFlag != "" {
		return true
	}
	if v, ok := lookupEnv(envAPIURL); ok && v != "" {
		return true
	}
	return resolveToken(tokenFlag, lookupEnv, prog, resolveProfile(profileFlag, lookupEnv)) != ""
}

func finishDoctor(stdout, stderr io.Writer, of outputFlags, data any, report systemDoctorResource) int {
	return finishDoctorExtras(stdout, stderr, of, data, report, doctorExtras{})
}

func finishDoctorExtras(stdout, stderr io.Writer, of outputFlags, data any, report systemDoctorResource, ex doctorExtras) int {
	render := func() {
		printSystemDoctorHuman(stdout, ex.Prog, applicableChecks(report))
		printDoctorExtras(stdout, ex)
	}
	if err := renderResult(stdout, of.Format, of.Query, data, render); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if !report.OK {
		// Same exit for every output format so CI gates on --json too; reuses exitUsage's value (1).
		return exitUsage
	}
	return exitOK
}

// applyDoctorFixes previews every auto fix the report offers. Without apply it stops at the plan; with apply it runs only the safe ones after confirmation, then re-runs the report.
func applyDoctorFixes(ctx context.Context, client *Client, report systemDoctorResource, apply, yes bool, stderr io.Writer) (doctorOutput, error) {
	out := doctorOutput{OK: report.OK, Checks: report.Checks, DryRun: !apply, Plan: []apiclient.Fix{}, Applied: []apiclient.FixResult{}, Skipped: []doctorSkippedFix{}}
	var plan []apiclient.Fix
	seen := map[string]bool{}
	for _, c := range report.Checks {
		if c.FixID == "" || seen[c.FixID] || (c.Status != "fail" && c.Status != "warn") {
			continue
		}
		seen[c.FixID] = true
		f, err := client.PreviewFix(ctx, c.FixID)
		if err != nil {
			return out, fmt.Errorf("preview fix %s: %w", c.FixID, err)
		}
		switch {
		case f.Kind != "auto":
			out.Skipped = append(out.Skipped, doctorSkippedFix{c.FixID, "not automatic (" + f.Kind + "), see the check's fix text"})
		case f.Risk != "safe":
			out.Skipped = append(out.Skipped, doctorSkippedFix{c.FixID, "risk is " + f.Risk + ", apply it on purpose with: fixes apply " + c.FixID})
		case f.State == "rate_limited" || f.State == "demoted":
			out.Skipped = append(out.Skipped, doctorSkippedFix{c.FixID, f.Blocked})
		default:
			plan = append(plan, f)
		}
	}
	for _, s := range out.Skipped {
		_, _ = fmt.Fprintf(stderr, "skipped %s: %s\n", s.FixID, s.Reason)
	}
	if len(plan) == 0 {
		_, _ = fmt.Fprintln(stderr, "no safe automatic fixes to apply")
		return out, nil
	}
	out.Plan = plan
	_, _ = fmt.Fprintf(stderr, "plan: %d safe fix(es)\n", len(plan))
	for _, f := range plan {
		printFixDetail(stderr, f)
		_, _ = fmt.Fprintln(stderr)
	}
	if !apply {
		_, _ = fmt.Fprintln(stderr, "dry run: nothing was changed. Run again with --fix --apply to apply this plan.")
		return out, nil
	}
	if !yes {
		if err := confirmDoctorFix(stderr, len(plan)); err != nil {
			return out, err
		}
	}
	for _, f := range plan {
		res, err := client.ApplyFix(ctx, f.ID, nil)
		if err != nil {
			return out, fmt.Errorf("apply fix %s: %w", f.ID, err)
		}
		_, _ = fmt.Fprintf(stderr, "%s: %s: %s\n", f.ID, styleFor(stderr).paint(ansiYellow, string(res.Outcome)), res.Detail)
		out.Applied = append(out.Applied, res)
	}
	after, err := client.GetSystemDoctor(ctx)
	if err != nil {
		return out, fmt.Errorf("re-run doctor: %w", err)
	}
	out.OK, out.Checks = after.OK, after.Checks
	return out, nil
}

func confirmDoctorFix(stderr io.Writer, n int) error {
	return confirmAction(stdinSource, stderr, fmt.Sprintf("Apply %d fix(es)", n), false, "--yes")
}

func doctorUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s doctor [flags]
  %[1]s doctor disk [flags]
  %[1]s doctor paths [flags]
  %[1]s doctor reachability [flags]
  %[1]s doctor client [flags]
  %[1]s doctor selftest [--yes] [flags]
  %[1]s doctor node [--agent-addr host:port] [--ca-fingerprint SHA256] [flags]
  %[1]s doctor cloud [--json]
  %[1]s doctor --always-on [--json]   (on a Mac: what stops it coming back after a power cut)
  %[1]s doctor --security-tools   (on a Mac: security tools and network filters that can slow or block the VM)
  %[1]s doctor macos [--json]   (offline: Lima, virtualization, disk and ports for the macOS VM runtime)
  %[1]s doctor explain <check-id> [flags]

Runs the control plane's health checks: Docker, disk and inodes, ports,
firewall, clock, DNS, certificates, backups and restore drills, node agents,
the WireGuard mesh, orphaned Docker data and dashboard https. The dashboard's
Doctor page runs the same checks.

With no control plane configured, only local checks run (Docker, disk, ports).

"doctor disk" is read-only: it shows only the disk checks (free space on the
data dir and Docker root, Docker image, build cache, volume and container
sizes, the top consumers) and a suggested cleanup command it never runs.
The warning level comes from APP_DOCTOR_DISK_WARN_FREE_PCT (percent free).

"doctor client" runs only the checks for this machine: profile, DNS, TLS and the
server pin, a token check, proxy, version skew and clock skew, each with a next
step. Plain "doctor" prints the same section first, then the server's checks.
Set APP_DOCTOR_CLIENT_CHECKS=off to leave the section out.

"doctor cloud" (also doctor --cloud) prints the provider firewall rules for this host, offline.

"doctor reachability" lists the listening ports and, if the dial-back setting is on, which the internet cannot reach.

"doctor paths" is offline: it prints the binary, releases dir, data dir and
systemd unit locations on this host and the APP_HTTP_ADDR the unit binds.

Exit code is 0 if every check is ok or warn, 1 if any check fails.
--fail-on warn also exits 1 on a warning and applies to --json too; --only
takes comma-separated check ids. JSON carries a summary with counts per status.

Flags:
  --fix                     print the plan of safe automatic fixes and change nothing (dry run)
  --apply                   with --fix, apply the plan: prints each action, asks to confirm, re-runs the checks
  --yes                     with --fix --apply, apply without asking
  --bundle                  write a redacted support zip (versions, checks, settings, node state) for a bug report
  --bundle-path string      with --bundle: output file (default: levelrail-doctor-bundle-<time>.zip)
  --fail-on string          exit 1 when a check has this status or worse: fail or warn
  --only string             run only these comma-separated check ids
  --local                   run only the local checks, never contact a control plane
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the doctor report as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// filterDiskChecks keeps only the disk checks for "doctor disk"; other reports pass through.
func filterDiskChecks(r systemDoctorResource, diskOnly bool) systemDoctorResource {
	if !diskOnly {
		return r
	}
	var kept []doctorCheckResource
	for _, c := range r.Checks {
		switch c.Code {
		case "disk_space", "docker_root_disk", "disk_hygiene", "inodes", "docker_orphans":
			kept = append(kept, c)
		}
	}
	r.Checks = kept
	return r
}
