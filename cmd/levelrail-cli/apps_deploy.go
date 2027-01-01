package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

type deployOrRollbackConfig struct {
	cmdLabel      string
	imageHelp     string
	confirmHelp   string
	usage         func(string) string
	errContext    string
	successFormat string
	// knownImagesOnly refuses a tag the app never built locally, since a
	// typo'd rollback target fails to create and takes the app offline.
	knownImagesOnly bool
	// fromSource registers --commit/--latest, deploying the connected git source.
	fromSource bool
}

// The reconcile converges the container asynchronously, so this returns once the 202 is saved.
// Rollback is the same call with an older tag, since the server has no separate rollback endpoint.
func runAppsDeploy(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	return runAppsDeployOrRollback(prog, args, stdout, stderr, lookupEnv, stdin, deployOrRollbackConfig{
		cmdLabel:      "apps deploy",
		imageHelp:     "image reference to deploy, e.g. registry.example.com/org/app:tag (required)",
		confirmHelp:   "confirm deploying into a protected environment; omit to be prompted interactively if needed",
		usage:         appsDeployUsage,
		errContext:    "deploy",
		fromSource:    true,
		successFormat: "app %q now targets image %q; reconcile is asynchronous, check \"%s apps status %s\"\n",
	})
}

// runAppsDeployOrRollback is runAppsDeploy/runAppsRollback's shared
// implementation: see runAppsDeploy's own doc comment for why there are
// two commands over one underlying mechanism.
func runAppsDeployOrRollback(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader, cfg deployOrRollbackConfig) (code int) {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, cfg.cmdLabel, "print the updated app as JSON to stdout and nothing else", stderr)
	var image, idemKey, at, releaseID string
	var confirm, diff bool
	var extra deployExtraFlags
	fs.StringVar(&image, "image", "", cfg.imageHelp)
	bindConfirmFlag(fs, &confirm, cfg.confirmHelp)
	fs.BoolVar(&diff, "diff", false, "show what this deploy would change (config, env keys, image) against the last successful deploy and exit without deploying")
	fs.StringVar(&idemKey, "idempotency-key", "", "override the derived Idempotency-Key so a retried run is applied once")
	extra.register(fs)
	var wait bool
	var waitTimeoutStr string
	if cfg.knownImagesOnly {
		registerRollbackWaitFlags(fs, &wait, &waitTimeoutStr)
	}
	if cfg.fromSource {
		fs.BoolVar(&wait, "wait", false, "block until the deploy finishes; same exit codes as \"apps deploys wait\"")
		fs.StringVar(&waitTimeoutStr, "timeout", "10m", "with --wait, give up after this long")
	}
	if cfg.knownImagesOnly {
		fs.StringVar(&releaseID, "release", "", "roll back to this release id of the app, from \"releases list\" (needs release bindings enabled on the server)")
	}
	var src sourceDeployFlags
	if cfg.fromSource {
		fs.StringVar(&at, "at", "", "schedule the deploy once instead of running it now: an RFC 3339 time or \"in 2h\"; use with --image, or --latest --branch NAME")
		fs.StringVar(&src.message, "message", "", "say why in one line; kept as the deploy's note (not with --at or --from-cache)")
		fs.StringVar(&src.commit, "commit", "", "deploy this commit of the connected git source (builds it, no --image needed)")
		fs.BoolVar(&src.latest, "latest", false, "deploy the newest commit of the connected branch")
		fs.StringVar(&src.branch, "branch", "", "with --latest: branch to take the newest commit from (default: the connected branch)")
		fs.BoolVar(&src.fromCache, "from-cache", false, "rebuild from the control plane's source cache without contacting the git host (default commit: the last successful source deploy)")
		fs.BoolVar(&src.noCache, "no-cache", false, "with --commit or --latest: build once without the layer cache (saved build settings are unchanged)")
		fs.StringVar(&src.dockerfile, "dockerfile", "", "build this Dockerfile text with no git repository; only \"-\" (read it from stdin) is accepted")
		fs.StringVar(&src.dockerfileFile, "dockerfile-file", "", "build the Dockerfile at this local path with no git repository")
		fs.Var(&src.contextFiles, "context-file", "with --dockerfile or --dockerfile-file: add this relative local file to the build context (repeatable)")
	}
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, cfg.usage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	name, ok := requireOneArg(fs, stderr, prog, cfg.cmdLabel, "app name")
	if !ok {
		return exitUsage
	}
	if extra.overridePolicy && strings.TrimSpace(extra.policyReason) == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--override-policy needs --override-policy-reason"))
	}

	if src.message != "" && (at != "" || src.fromCache) {
		return reportError(stdout, stderr, jsonOut, newValidationError("--message cannot be combined with --at or --from-cache"))
	}
	extra.message = src.message

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	var waiter *deployWaiter
	if wait && cfg.fromSource {
		if at != "" || diff {
			return reportError(stdout, stderr, jsonOut, newValidationError("--wait cannot be combined with --at or --diff"))
		}
		d, derr := parseOpTimeout(waitTimeoutStr)
		if derr != nil {
			return reportError(stdout, stderr, jsonOut, derr)
		}
		waiter = &deployWaiter{prog: prog, client: client, name: name, timeout: d, stdout: stdout, stderr: stderr, jsonOut: jsonOut, of: of, lookupEnv: lookupEnv}
		// Only "apps deploy" has a waiter, so a rollback is never offered a fix.
		before := latestAttemptID(ctx, client, name)
		defer func() {
			if code == exitDeployNotHealthy && !jsonOut && waiter.human() {
				code = offerFixAfterDeploy(ctx, waiter, before, confirm, stdin, code)
			}
		}()
	}

	// Only a source build reads the layer cache, so anything else would silently ignore the flag.
	if src.noCache && (image != "" || extra.pull || src.fromCache || at != "" || diff || (!src.latest && src.commit == "")) {
		return reportError(stdout, stderr, jsonOut, newValidationError("--no-cache needs --commit or --latest and cannot be combined with --image, --pull, --from-cache, --at or --diff"))
	}

	if at != "" {
		if diff || src.fromCache || src.commit != "" || (image != "") == src.latest {
			return reportError(stdout, stderr, jsonOut, newValidationError("--at needs exactly one of --image or --latest --branch NAME"))
		}
		if src.latest && src.branch == "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("--at with --latest needs --branch NAME"))
		}
		if idemKey == "" {
			idemKey = idempotencyKey(lookupEnv, "schedule", name, image+src.branch+at)
		}
		return scheduleDeployAt(prog, client, name, at, image, src.branch, idemKey, stdout, stderr, jsonOut, of)
	}

	if diff {
		// A bare rollback has a known target, so its diff must name that and not the saved config.
		if image == "" && cfg.knownImagesOnly && releaseID == "" {
			previous, err := previousDeployImage(ctx, client, name)
			if err != nil {
				return reportError(stdout, stderr, jsonOut, err)
			}
			image = previous
		}
		return showPendingDeployDiff(ctx, client, name, image, stdout, stderr, jsonOut, of)
	}

	if src.fromCache {
		if image != "" || src.latest || src.branch != "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("--from-cache takes only an optional --commit"))
		}
		return deployFromCache(prog, client, name, src.commit, extra, waiter, stdout, stderr, jsonOut, of)
	}
	if src.dockerfile != "" || src.dockerfileFile != "" {
		if image != "" || src.commit != "" || src.latest || src.branch != "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("--dockerfile and --dockerfile-file cannot be combined with --image, --commit, --latest or --branch"))
		}
		return deployFromInline(prog, client, name, src, waiter, stdin, stdout, stderr, jsonOut, of)
	}
	if len(src.contextFiles) > 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--context-file needs --dockerfile or --dockerfile-file"))
	}
	if src.commit != "" || src.latest {
		if image != "" || (src.commit != "" && src.latest) {
			return reportError(stdout, stderr, jsonOut, newValidationError("use exactly one of --image, --commit, or --latest"))
		}
		if cur, gerr := client.GetApp(ctx, name); gerr == nil {
			printDeployPause(stderr, cur.DeployPause)
		}
		return deployFromSource(prog, client, name, src, waiter, stdout, stderr, jsonOut, of)
	}
	if image == "" && extra.pull {
		current, err := client.GetApp(ctx, name)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("load app %q: %w", name, err))
		}
		// The server drops a pin it added itself, so an operator's digest stays put.
		image = current.Image
	}
	if image == "" && cfg.knownImagesOnly && releaseID == "" {
		previous, err := previousDeployImage(ctx, client, name)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		_, _ = fmt.Fprintf(stderr, "rolling back to the previous successful deploy, image %s\n", previous)
		image = previous
	}
	if image == "" && releaseID == "" {
		return reportError(stdout, stderr, jsonOut, missingDeployImageError(ctx, client, prog, cfg.cmdLabel, name))
	}
	if cfg.knownImagesOnly && releaseID == "" {
		resolved, err := checkRollbackTarget(ctx, client, prog, name, image)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		image = resolved
	}

	if cfg.knownImagesOnly && !confirm && !jsonOut && of.Format != outputJSON && rollbackPrompts(stdin) {
		if err := confirmRollbackDiff(ctx, client, name, image, releaseID, stdin, stderr); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
	}

	var waitTimeout time.Duration
	priorAttempt := ""
	if wait {
		d, derr := parseOpTimeout(waitTimeoutStr)
		if derr != nil {
			return reportError(stdout, stderr, jsonOut, derr)
		}
		waitTimeout = d
		priorAttempt = latestAttemptID(ctx, client, name)
	}

	// Read before the change so the undo hint can name the image to go back to.
	priorImage := ""
	if cur, gerr := client.GetApp(ctx, name); gerr == nil {
		printDeployPause(stderr, cur.DeployPause)
		if !cfg.knownImagesOnly {
			priorImage = cur.Image
		}
	}
	if idemKey == "" {
		body := withRelease(extra.request(image, confirm), releaseID)
		idemKey = idempotencyKey(lookupEnv, cfg.errContext, name, requestDigest(body))
	}
	ctx = apiclient.WithIdempotencyKey(ctx, idemKey)
	result, err := confirmProtectedEnvironment(confirm, stdin, stderr, func(confirm bool) (deployTriggerResult, error) {
		return client.DeployAppWith(ctx, name, withRelease(extra.request(image, confirm), releaseID))
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s app %q: %w", cfg.errContext, name, err))
	}
	printDeployWarning(stderr, result.Warning)

	if result.PendingApproval != nil {
		approval := *result.PendingApproval
		if wait {
			_, _ = fmt.Fprintln(stderr, "not waiting: the deploy needs approval first")
		}
		code := writeResult(stdout, stderr, of, approval, func() {
			printDeployApprovalPendingHuman(stderr, prog, approval)
		})
		// Nothing was deployed, so a CI job that asked to wait must not go green.
		if wait && code == exitOK {
			return exitDeployNotHealthy
		}
		return code
	}

	if result.WaitingForNode != nil {
		return reportNodeWait(prog, name, result.DeployID, *result.WaitingForNode, wait, stdout, stderr, of, result)
	}
	if result.AppResource == nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s app %q: the server sent no app", cfg.errContext, name))
	}
	updated := *result.AppResource
	render := writeScheduledTaskResult
	if waiter != nil && !waiter.human() {
		render = func(io.Writer, io.Writer, outputFlags, any, func()) int { return exitOK }
	}
	linked := linkedApp{AppResource: updated, WebURL: deployLink(client, name, result.DeployID)}
	code = render(stdout, stderr, of, linked, func() {
		_, _ = fmt.Fprintf(stderr, cfg.successFormat, updated.Name, updated.Image, prog, updated.Name)
		printAppHuman(stdout, updated)
		printDashboardLink(stdout, linked.WebURL)
		if priorImage != "" && priorImage != updated.Image {
			_, _ = fmt.Fprint(stderr, undoHint(prog, "apps", "rollback", updated.Name, "--image", priorImage))
		}
	})
	if waiter != nil && code == exitOK {
		if result.DeployID != "" {
			return waiter.wait(result.DeployID)
		}
		return waiter.waitNewer(priorAttempt)
	}
	if wait && code == exitOK {
		return waitForAppRollout(client, name, priorAttempt, result.DeployID, waitTimeout, "rollback", stdout, stderr, jsonOut)
	}
	return code
}

// offerFixAfterDeploy gives a failed "apps deploy --wait" the offer "up" makes. The failed
// exit code stays unless a fix was applied and its redeploy followed.
func offerFixAfterDeploy(ctx context.Context, w *deployWaiter, before string, yes bool, stdin io.Reader, code int) int {
	latest, err := w.client.GetDeploy(ctx, w.name, "latest")
	// The same id means this run started no deploy, so there is nothing of its own to fix.
	if err != nil || latest.ID == before {
		return code
	}
	offer := findDeployFix(ctx, w.client, w.prog, w.name, latest.ID, latest.Outcome, "", "", nil, latest.Failure)
	if offer == nil {
		return code
	}
	var ask io.Reader
	if deployFixAsks(stdin, yes, w.jsonOut) {
		ask = stdin
	}
	if fixed, ran := offer.run(ctx, w.client, w.timeout, ask, w.stdout, w.stderr, nil); ran {
		return fixed
	}
	return code
}

// printDeployPause says nothing for a deploy without downtime.
func printDeployPause(w io.Writer, p *apiclient.DeployPause) {
	if p == nil {
		return
	}
	why := map[string]string{"volume": "it writes to persistent storage", "port": "it holds a fixed host port", "recreate": "its strategy is recreate"}[p.Cause]
	line := "note: short pause, the running release stops first"
	if why != "" {
		line += " because " + why
	}
	if p.LastStartSeconds > 0 {
		line += fmt.Sprintf("; last start took about %ds", p.LastStartSeconds)
	}
	if p.HoldSeconds > 0 {
		line += fmt.Sprintf("; domain requests are held up to %ds", p.HoldSeconds)
	}
	_, _ = fmt.Fprintln(w, line)
}

// missingDeployImageError says what the deploy lacks and the exact next command, using the app's saved config when it can be read.
func missingDeployImageError(ctx context.Context, client *Client, prog, cmdLabel, name string) error {
	current, err := client.GetApp(ctx, name)
	if err != nil {
		return newValidationError("--image is required for %s: pass --image IMAGE (or --pull to re-resolve the current tag)", cmdLabel)
	}
	have := "no image has been deployed yet"
	if current.Image != "" {
		have = fmt.Sprintf("its saved image is %q but nothing is running from it", current.Image)
	}
	return newValidationError("app %q is stopped: %s, and %s was given no --image. Next: \"%s apps deploy %s --image IMAGE\" to run a prebuilt image, \"%s apps deploy %s --latest\" to build the connected git source, or \"%s up\" from your project folder", name, have, cmdLabel, prog, name, prog, name, prog)
}

func withRelease(req apiclient.DeployTriggerRequest, releaseID string) apiclient.DeployTriggerRequest {
	req.ReleaseID = releaseID
	req.Rollback = releaseID != ""
	return req
}

func showPendingDeployDiff(ctx context.Context, client *Client, name, image string, stdout, stderr io.Writer, jsonOut bool, of outputFlags) int {
	cmp, err := client.PendingDeployDiff(ctx, name, image)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("diff deploy for app %q: %w", name, err))
	}
	return writeResult(stdout, stderr, of, cmp, func() { printDeployCompareHuman(stdout, cmp) })
}

func appsDeployUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps deploy <name> --image IMAGE [flags]

Points an existing app's desired image at IMAGE and returns once accepted
(--wait blocks until it finishes); the next reconcile converges the running
container to it. A failed --wait names the one known fix, and on a terminal
offers to apply it and redeploy. Redeploying an
older, already-known image tag with this same command is what a
rollback is (there is no separate rollback endpoint); "%[1]s apps
rollback <name> --image <older-tag>" does exactly this, framed for that
use.

To go back to a recorded release instead of an image tag, use
"%[1]s apps rollback <name> --release <id>" (ids from "%[1]s releases list").

If the app is tagged with a protected environment, this fails unless
--confirm (or --yes) is set or you type "yes" at the interactive prompt.

Examples:
  %[1]s apps deploy web --image registry.example.com/org/web:v2 --wait
  %[1]s apps deploy web --latest
  %[1]s apps deploy web --image registry.example.com/org/web:v2 --diff

Flags:
  --image string          image reference to deploy, e.g. registry.example.com/org/app:tag (required)
  --confirm                  confirm deploying into a protected environment, skipping the interactive prompt
  --yes, -y                  same as --confirm
  --message string           say why in one line, kept as the deploy's note (not with --at or --from-cache)
  --commit string            build and deploy this commit of the app's connected git source
  --latest                   build and deploy the newest commit of the connected branch (with --branch to pick another)
  --from-cache               rebuild from the source cache without contacting the git host, for a git host outage
                             (default commit: the last successful source deploy; --commit picks another)
  --no-cache                 with --commit or --latest: build once without the layer cache (Dockerfile builds only)
  --dockerfile -             build a Dockerfile read from stdin, no git repository needed
  --dockerfile-file string   build the Dockerfile at this local path, no git repository needed
  --context-file string      add a relative local file to that build context (repeatable, symlinks refused)
  --pull                     re-resolve the tag against its registry, failing rather than deploying a cached
                             image; without --image, redeploys the app's current tag at its newest digest (a digest you named stays)
  --diff                     show what this deploy would change (config, env keys, image) against the last
                             successful deploy, then exit without deploying
  --at string                schedule the deploy once instead of running it now: an RFC 3339 time or "in 2h".
                             Use with --image, or with --latest --branch NAME (see "apps schedule list")
  --override-freeze          deploy even though a deploy freeze window is active (a named freeze needs root)
  --override-reason string   required with --override-freeze, recorded on the deploy
  --override-policy          deploy even though a deploy policy blocks it (needs root)
  --override-policy-reason string
                             required with --override-policy, recorded on the app timeline
  --override-policy-codes string
                             comma-separated violation codes to accept, as printed by the refused deploy;
                             the deploy is refused again if another rule blocks it
  --queue-while-offline      if the app's node is offline, let the deploy wait and run when the node is back
                             (default: refuse; cancel it with "apps deploys cancel")
  --wait                     block until the deploy finishes; exit %[5]d failed, held for approval or waiting for an offline node,
                             %[6]d timeout (not with --at or --diff)
  --timeout string           with --wait, give up after this long (default 10m)
  --idempotency-key string   override the derived Idempotency-Key (default: from app, image and CI run id, none outside CI)
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the updated app as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL, exitDeployNotHealthy, exitDeployTimeout)
}
