package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// --target is only needed when more than one app in --to belongs to the project.
// Protected-environment confirmation matches apps deploy.
func runAppsPromote(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps promote", "print the result as JSON to stdout and nothing else", stderr)
	var to, target string
	var preview, confirm, includeEnv, force, overrideFreeze, overrideSoak bool
	var overrideReason, idemKey, releaseID, at string
	fs.BoolVar(&includeEnv, "include-env", false, "also apply added and removed plain env keys (values of keys both apps have stay as they are)")
	fs.BoolVar(&force, "force", false, "promote even if the source app is unhealthy or its last deploy failed")
	fs.BoolVar(&overrideSoak, "override-soak", false, "promote before the source passed the minimum healthy time (audited)")
	fs.BoolVar(&overrideFreeze, "override-freeze", false, "promote even though a deploy freeze window is active")
	fs.StringVar(&overrideReason, "override-reason", "", "required with --override-freeze, recorded on the deploy")
	fs.StringVar(&idemKey, "idempotency-key", "", "override the derived Idempotency-Key so a retried run is applied once")
	fs.StringVar(&releaseID, "release", "", "promote this release id of the app, from \"releases list\" (server needs APP_RELEASE_BINDINGS=on)")
	fs.StringVar(&at, "at", "", "promote the current release at this time instead of now (RFC 3339 or a duration like \"in 2h\")")
	fs.StringVar(&to, "to", "", "destination environment ID (required)")
	fs.StringVar(&target, "target", "", "target app name, when more than one app in --to belongs to the same project")
	fs.BoolVar(&preview, "preview", false, "show what promoting would change, without applying it")
	fs.BoolVar(&preview, "dry-run", false, "alias for --preview")
	bindConfirmFlag(fs, &confirm, "confirm promoting into a protected environment; omit to be prompted interactively if needed")
	waitP, timeoutP := opWaitFlags(fs, "the target app is healthy")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsPromoteUsage(prog)) }

	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps promote", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	if to == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--to is required"))
	}

	ctx := context.Background()
	if preview && *waitP {
		return reportError(stdout, stderr, jsonOut, newValidationError("--dry-run and --preview cannot be combined with --wait, nothing is promoted"))
	}

	runAt, err := promoteRunAt(at, flagInUse(map[string]bool{"--preview": preview, "--wait": *waitP, "--force": force, "--override-soak": overrideSoak, "--override-freeze": overrideFreeze},
		"--preview", "--wait", "--force", "--override-soak", "--override-freeze"))
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	if preview {
		prev, err := client.PreviewPromotion(ctx, name, to, target)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("preview promotion for app %q: %w", name, err))
		}
		return writeResult(stdout, stderr, of, prev, func() { printPromotePreviewHuman(stdout, prev) })
	}

	var waitTimeout time.Duration
	priorAttempt := ""
	if *waitP {
		d, derr := parseOpTimeout(*timeoutP)
		if derr != nil {
			return reportError(stdout, stderr, jsonOut, derr)
		}
		waitTimeout = d
		// The target's newest attempt before promoting, so the wait only accepts a newer one.
		prev, perr := client.PreviewPromotion(ctx, name, to, target)
		if perr != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("find the target of the promotion for app %q: %w", name, perr))
		}
		priorAttempt = latestAttemptID(ctx, client, prev.TargetApp)
	}

	if idemKey == "" {
		parts := []string{name, to, target}
		if at != "" {
			// The flag as typed, so a retried "in 2h" is refused instead of scheduled twice.
			parts = append(parts, "at", at)
		}
		// Every flag that changes the request body: other flags must not reuse the key.
		for _, fl := range []struct {
			name string
			on   bool
		}{{"confirm", confirm}, {"include-env", includeEnv}, {"force", force}, {"override-soak", overrideSoak}, {"override-freeze", overrideFreeze}} {
			if fl.on {
				parts = append(parts, fl.name)
			}
		}
		for _, v := range []string{releaseID, overrideReason} {
			if v != "" {
				parts = append(parts, v)
			}
		}
		idemKey = idempotencyKey(lookupEnv, "promote", parts...)
	}
	var replayed bool
	var sentAt time.Time
	ctx = apiclient.WithReplayFlag(apiclient.WithIdempotencyKey(ctx, idemKey), &replayed)
	result, err := confirmProtectedEnvironment(confirm, stdin, stderr, func(confirm bool) (deployTriggerResult, error) {
		sentAt = time.Now()
		return client.PromoteApp(ctx, name, promoteAppRequest{To: to, Target: target, Confirm: confirm, IncludeEnv: includeEnv, Force: force, OverrideSoak: overrideSoak, ReleaseID: releaseID, OverrideFreeze: overrideFreeze, OverrideReason: overrideReason, RunAt: runAt})
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("promote app %q: %w", name, err))
	}

	if result.PendingApproval != nil {
		approval := *result.PendingApproval
		if *waitP {
			_, _ = fmt.Fprintln(stderr, "not waiting: the deploy needs approval first")
		}
		if err := renderResult(stdout, of.Format, of.Query, approval, func() {
			printDeployApprovalPendingHuman(stderr, prog, approval)
		}); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
		// Nothing was deployed, so a CI job that asked to wait must not go green.
		if *waitP {
			return exitDeployNotHealthy
		}
		return exitOK
	}

	if result.Scheduled != nil {
		sd := *result.Scheduled
		return writeResult(stdout, stderr, of, sd, func() {
			_, _ = fmt.Fprintf(stdout, "scheduled %s onto %s at %s; every check runs again then; cancel with \"%s apps schedule cancel %s %s\"\n",
				describeScheduledDeploy(sd), sd.ServiceName, sd.RunAt.Local().Format("2006-01-02 15:04:05 MST"), prog, sd.ServiceName, sd.ID)
		})
	}

	if result.AppResource == nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("promote app %q: the server sent no app", name))
	}
	updated := *result.AppResource
	if err := renderResult(stdout, of.Format, of.Query, updated, func() {
		_, _ = fmt.Fprintf(stderr, "app %q promoted onto %q (now image %q); reconcile is asynchronous, check \"%s apps status %s\"\n", name, updated.Name, updated.Image, prog, updated.Name)
		printAppHuman(stdout, updated)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if *waitP {
		w := promotionWait{client: client, deadline: time.Now().Add(waitTimeout), what: "promotion", stdout: stdout, stderr: stderr, jsonOut: jsonOut}
		if replayed {
			_, _ = fmt.Fprintln(stderr, replayedPromotionNotice)
			// --to may be "next", the answer names the real environment.
			w.replay = loadReplayedPromotion(client, orDefault(updated.EnvironmentID, to), sentAt, w.deadline)
		}
		return w.all([]promotionTarget{{updated.Name, updated.Image}}, map[string]string{updated.Name: priorAttempt})
	}
	return exitOK
}

// Only image is compared, so the preview states that limitation explicitly.
func printPromotePreviewHuman(w io.Writer, prev promotePreviewResource) {
	_, _ = fmt.Fprintf(w, "promote %q -> %q (environment %q)\n", prev.SourceApp, prev.TargetApp, prev.Environment.Name)
	_, _ = fmt.Fprintf(w, "  from: %s (image %s)\n", prev.From.AppName, prev.From.Image)
	_, _ = fmt.Fprintf(w, "  to:   %s (image %s)\n", prev.To.AppName, prev.To.Image)
	if prev.From.ImageDigest != "" || prev.To.ImageDigest != "" {
		_, _ = fmt.Fprintf(w, "  digest: %s -> %s\n", deployCompareValueLabel(prev.To.ImageDigest), deployCompareValueLabel(prev.From.ImageDigest))
	}

	if len(prev.Changes) == 0 {
		_, _ = fmt.Fprint(w, "\nno change: target already runs this image\n")
	} else {
		_, _ = fmt.Fprint(w, "\nchanges:\n")
		for _, c := range prev.Changes {
			_, _ = fmt.Fprintf(w, "  %-10s %s -> %s\n", c.Field, deployCompareValueLabel(c.From), deployCompareValueLabel(c.To))
		}
	}

	d := prev.Diff
	for _, f := range []*apiclient.DeployCompareField{d.Replicas, d.Resources, d.Health} {
		if f != nil {
			_, _ = fmt.Fprintf(w, "  %-10s %s -> %s\n", f.Field, f.From, f.To)
		}
	}
	printKeyList(w, "env keys to add", d.EnvAdded)
	printKeyList(w, "env keys to remove", d.EnvRemoved)
	printKeyList(w, "env keys with different values (kept)", d.EnvChanged)
	printKeyList(w, "secret keys only on source", d.SecretsAdded)
	printKeyList(w, "secret keys only on target", d.SecretsGone)
	_, _ = fmt.Fprintf(w, "\nleft untouched: %s\n", strings.Join(d.Untouched, ", "))
	if prev.NeedsConfirmation {
		_, _ = fmt.Fprint(w, "\nthis environment needs --confirm\n")
	}
	if prev.Frozen {
		_, _ = fmt.Fprintf(w, "frozen: %s (use --override-freeze with --override-reason to promote anyway)\n", prev.FreezeReason)
	}
	if s := prev.Soak; s != nil {
		_, _ = fmt.Fprintf(w, "\n%s\n", promoteSoakLine(*s))
	}
	if v := prev.Vulnerabilities; v != nil {
		_, _ = fmt.Fprintf(w, "\n%s\n", promoteVulnLine(*v))
	}
	for _, b := range prev.Blockers {
		_, _ = fmt.Fprintf(w, "blocked: %s (use --force to override)\n", b)
	}
}

func promoteVulnLine(v apiclient.PromoteVuln) string {
	c := v.Counts
	line := fmt.Sprintf("vulnerabilities: %d critical, %d high, %d medium, %d low, %d unknown (%d fixable)", c.Critical, c.High, c.Medium, c.Low, c.Unknown, v.Fixable)
	if v.Blocked {
		return line + fmt.Sprintf(", above the %s gate (use --force to promote anyway)", v.Threshold)
	}
	if v.Held {
		return line + fmt.Sprintf(", above the %s gate (held for the approvers)", v.Threshold)
	}
	return line
}

func promoteSoakLine(s apiclient.PromoteSoak) string {
	need := time.Duration(s.RequiredSeconds) * time.Second
	switch {
	case !s.Healthy:
		return fmt.Sprintf("soak: source is not healthy, needs %s (use --override-soak to promote anyway)", need)
	case s.RemainingSeconds > 0:
		return fmt.Sprintf("soak: %s of %s healthy, %s left (use --override-soak to promote anyway)",
			time.Duration(s.HealthySeconds)*time.Second, need, time.Duration(s.RemainingSeconds)*time.Second)
	default:
		return fmt.Sprintf("soak: passed, source healthy for at least %s", need)
	}
}

func printKeyList(w io.Writer, label string, keys []string) {
	if len(keys) > 0 {
		_, _ = fmt.Fprintf(w, "  %s: %s\n", label, strings.Join(keys, ", "))
	}
}

func appsPromoteUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps promote <name> --to ENVIRONMENT_ID [--target NAME] [--preview] [flags]

Points a sibling app's image at <name>'s current image and redeploys it,
through the same mechanism "%[1]s apps deploy" uses. The sibling app is
found in the project <name> belongs to: --target names it explicitly, or
it's auto-discovered when exactly one app in ENVIRONMENT_ID belongs to
that project. --preview (or --dry-run) shows the change without applying
it, the same "only the image tag is compared" honesty
"%[1]s apps deploys compare" already gives: environment variables,
ports, domains, and other service configuration are never part of this
diff.

Use --to next for the environment after <name>'s own one (see "%[1]s apps
environments ladder"). It fails when there is none or no app is tagged
with it; nothing is created for you. The image is moved by its recorded
digest, not rebuilt.

--at schedules it: the release picked now is promoted at that time, and
rights, freeze windows, publish locks, policies and the source app's health
are checked now and again then. A protected environment raises its approval
at that time. List and cancel with "%[1]s apps schedule list|cancel" on the
target app.

If ENVIRONMENT_ID is protected, this fails unless --confirm is set or
you type "yes" at the interactive prompt.

Flags:
  --to string             destination environment ID, or "next" (required)
  --target string        target app name, to disambiguate multiple apps in --to
  --at string                promote at this time instead of now, RFC 3339 or a duration like "in 2h"
  --confirm                  confirm promoting into a protected environment, skipping the interactive prompt
  --yes, -y                  same as --confirm
  --override-freeze          promote even though a deploy freeze window is active
  --override-reason string   required with --override-freeze, recorded on the deploy
  --include-env              also apply added and removed plain env keys (values never overwrite the target)
  --release string           promote this release id of the app instead of its bound one
  --force                    promote even if the source is unhealthy or its last deploy failed
  --override-soak            promote before the source passed the minimum healthy time (audited)
  --wait                     block until the target app is healthy (exit 5 failed, 6 timed out, 7 held for approval)
  --timeout duration         how long --wait waits
  --preview                 show what would change, don't apply it
  --dry-run                 alias for --preview
  --idempotency-key string   override the derived Idempotency-Key (default: from app, image and CI run id, none outside CI)
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the result as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
