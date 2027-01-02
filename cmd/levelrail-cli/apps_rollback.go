package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// waitPollInterval is how often the --wait flags of rollback, previews create and environments promote re-check.
var waitPollInterval = 3 * time.Second

func latestAttemptID(ctx context.Context, client deployAttemptFetcher, name string) string {
	attempts, _, err := client.ListDeployAttemptsPage(ctx, name, apiclient.DeployAttemptFilter{Limit: 1})
	if err != nil || len(attempts) == 0 {
		return ""
	}
	return attempts[0].ID
}

// waitNewRollout waits for a deploy attempt newer than priorID, then for it to converge.
func waitNewRollout(ctx context.Context, client deployAttemptFetcher, name, priorID string) (rolloutOutcome, error) {
	for {
		attempts, _, err := client.ListDeployAttemptsPage(ctx, name, apiclient.DeployAttemptFilter{Limit: 1})
		if err != nil {
			return rolloutOutcome{}, fmt.Errorf("list deploy attempts for app %q: %w", name, err)
		}
		if len(attempts) > 0 && attempts[0].ID != priorID {
			return waitForRollout(ctx, client, rolloutWaitConfig{Name: name, AttemptID: attempts[0].ID, PollInterval: waitPollInterval})
		}
		select {
		case <-ctx.Done():
			return rolloutOutcome{state: "pending"}, ctx.Err()
		case <-time.After(waitPollInterval):
		}
	}
}

// waitForAppRollout blocks on attemptID, or without one on the first attempt after priorID, and maps it to the apps wait exit codes.
func waitForAppRollout(client deployAttemptFetcher, name, priorID, attemptID string, timeout time.Duration, what string, stdout, stderr io.Writer, jsonOut bool) int {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var outcome rolloutOutcome
	var err error
	// An idempotent replay creates no newer attempt, so the one the server named is followed.
	if attemptID != "" {
		outcome, err = waitForRollout(ctx, client, rolloutWaitConfig{Name: name, AttemptID: attemptID, PollInterval: waitPollInterval})
	} else {
		outcome, err = waitNewRollout(ctx, client, name, priorID)
	}
	if err != nil {
		if ctx.Err() != nil {
			_, _ = fmt.Fprintf(stderr, "timed out after %s waiting for the %s of %q to converge\n", timeout, what, name)
			return exitDeployTimeout
		}
		return reportError(stdout, stderr, jsonOut, err)
	}
	if outcome.state == "succeeded" {
		_, _ = fmt.Fprintf(stderr, "%s of %q: %s\n", what, name, rolloutResultLabel(outcome.result))
		return exitOK
	}
	reason := outcome.reason
	if outcome.condition != nil {
		reason = outcome.condition.Reason
	}
	_, _ = fmt.Fprintf(stderr, "%s of %q failed to converge (%s)\n", what, name, reason)
	if !jsonOut {
		_, _ = io.WriteString(stderr, failedRolloutNext(cliProg, name))
	}
	return exitDeployFailed
}

// runAppsRollback implements "apps rollback <name> --image <ref>", the
// deploy request framed as a rollback and limited to known local tags.
func runAppsRollback(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	if rest, found := takeBoolFlag(args, "--with-data"); found {
		return runAppsRollbackWithData(prog, rest, stdout, stderr, lookupEnv)
	}
	args, dataCheck := takeBoolFlag(args, "--data-check")
	args, acceptRisk := takeBoolFlag(args, "--accept-schema-risk")
	if dataCheck && slices.ContainsFunc(args, func(a string) bool { return a == "--release" || strings.HasPrefix(a, "--release=") }) {
		return reportError(stdout, stderr, slices.Contains(args, "--json"), newValidationError("--data-check cannot check a --release rollback, drop one of them"))
	}
	scripted := slices.ContainsFunc(args, func(a string) bool {
		return a == "--yes" || a == "-y" || a == "--json" || a == "--output" || strings.HasPrefix(a, "--output=")
	})
	rollbackDataGate = func(ctx context.Context, client *Client, name, image string) error {
		ask := !scripted && rollbackPrompts(stdin)
		return checkRollbackData(ctx, client, name, image, rollbackDataOptions{require: dataCheck, accept: acceptRisk, ask: ask}, stdin, stderr)
	}
	defer func() { rollbackDataGate = nil }()
	return runAppsDeployOrRollback(prog, args, stdout, stderr, lookupEnv, stdin, deployOrRollbackConfig{
		cmdLabel:        "apps rollback",
		imageHelp:       "older, already-built image reference to roll back to, e.g. registry.example.com/org/app:tag (default: the previous successful deploy)",
		confirmHelp:     "confirm rolling back into a protected environment; omit to be prompted interactively if needed",
		usage:           appsRollbackUsage,
		errContext:      "roll back",
		successFormat:   "app %q rolling back to image %q; reconcile is asynchronous, check \"%s apps status %s\"\n",
		knownImagesOnly: true,
	})
}

// rollbackPrompts is a variable so tests can stand in for a terminal; scripts are never asked.
var rollbackPrompts = func(stdin io.Reader) bool { return !ciMode && isTerminal(stdin) }

// confirmRollbackDiff shows what goes back, then asks. A diff the server cannot build is
// reported but does not block, since rolling back is often urgent.
func confirmRollbackDiff(ctx context.Context, client *Client, name, image, releaseID string, stdin io.Reader, stderr io.Writer) error {
	target := "image " + image
	if releaseID != "" {
		target = "release " + releaseID
	} else if cmp, err := client.PendingDeployDiff(ctx, name, image); err != nil {
		_, _ = fmt.Fprintf(stderr, "could not load the diff: %v\n", err)
	} else {
		printDeployCompareHuman(stderr, cmp)
	}
	if !confirmed(bufio.NewReader(stdin), stderr, fmt.Sprintf("Roll back app %q to %s? [y/N] ", name, target)) {
		return newValidationError("cancelled, nothing was rolled back (pass --yes to skip this question)")
	}
	return nil
}

// previousDeployImage is the newest succeeded deploy whose image differs from the one the app runs now.
func previousDeployImage(ctx context.Context, client *Client, name string) (string, error) {
	app, err := client.GetApp(ctx, name)
	if err != nil {
		return "", fmt.Errorf("get app %q: %w", name, err)
	}
	attempts, err := client.ListDeployAttempts(ctx, name)
	if err != nil {
		return "", fmt.Errorf("list deploys for app %q: %w", name, err)
	}
	currentDigest := imageRefDigest(app.Image)
	var newest *deployAttemptResource
	sameImage := 0
	for i := range attempts {
		a := &attempts[i]
		if a.Status != "succeeded" || a.Image == "" {
			continue
		}
		if sameDeployedImage(app.Image, currentDigest, a) {
			sameImage++
			continue
		}
		if newest == nil || a.StartedAt.After(newest.StartedAt) {
			newest = a
		}
	}
	// Two or more succeeded deploys of the running image means a rebuild of the same commit, not no history.
	if newest == nil && sameImage > 1 {
		return "", newValidationError("the previous deploy of app %q runs the same image as the current one, so there is nothing different to go back to; pass --image, see \"apps images %s\"", name, name)
	}
	if newest == nil {
		return "", newValidationError("app %q has no earlier successful deploy to go back to; pass --image, see \"apps images %s\"", name, name)
	}
	if newest.ImageDigest != "" && !strings.Contains(newest.Image, "@") {
		return unpinnedImage(newest.Image) + "@" + newest.ImageDigest, nil
	}
	return newest.Image, nil
}

// imageRefDigest is the digest part of a pinned reference, or "".
func imageRefDigest(ref string) string {
	if i := strings.LastIndex(ref, "@"); i > 0 {
		return ref[i+1:]
	}
	return ""
}

// sameDeployedImage compares by digest when both sides have one, because digest-only
// deploys of one repo all share the same unpinned form.
func sameDeployedImage(currentRef, currentDigest string, a *deployAttemptResource) bool {
	digest := a.ImageDigest
	if digest == "" {
		digest = imageRefDigest(a.Image)
	}
	if currentDigest != "" && digest != "" {
		return currentDigest == digest
	}
	return unpinnedImage(a.Image) == unpinnedImage(currentRef)
}

// rollbackDataGate runs once the image to roll back to is known; only "apps rollback" sets it.
var rollbackDataGate func(ctx context.Context, client *Client, name, image string) error

type rollbackDataOptions struct {
	// require makes a breaking change stop a run that cannot be asked.
	require, accept, ask bool
}

// checkRollbackData warns when the older release may not work with the databases as they are now.
// With require, anything it cannot vouch for stops the rollback unless the risk was accepted.
func checkRollbackData(ctx context.Context, client *Client, name, image string, opts rollbackDataOptions, stdin io.Reader, stderr io.Writer) error {
	unchecked := func(reason string) error {
		_, _ = fmt.Fprintf(stderr, "database: not known, %s\n", reason)
		if opts.require && !opts.accept {
			return refusedRollback("the databases could not be checked: " + reason)
		}
		return nil
	}
	attempts, err := client.ListDeployAttempts(ctx, name)
	if err != nil {
		return unchecked(fmt.Sprintf("could not list deploys: %v", err))
	}
	var target *deployAttemptResource
	for i := range attempts {
		a := &attempts[i]
		if a.Status == "succeeded" && sameDeployedImage(image, imageRefDigest(image), a) && (target == nil || a.StartedAt.After(target.StartedAt)) {
			target = a
		}
	}
	if target == nil {
		return unchecked("no recorded deploy of that image to compare with")
	}
	data, err := client.RollbackData(ctx, name, target.ID, true)
	// A token without write may still see what the last check found.
	if apiErr := (*apiclient.APIError)(nil); errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusForbidden {
		data, err = client.RollbackData(ctx, name, target.ID, false)
	}
	if err != nil {
		return unchecked(fmt.Sprintf("the check failed: %v", err))
	}
	printRollbackData(stderr, data)
	if opts.accept {
		return nil
	}
	switch data.Verdict {
	case "breaking":
		if opts.ask {
			if askYes(bufio.NewReader(stdin), stderr, "The older release may break against this database. Roll back anyway?") {
				return nil
			}
			return newValidationError("cancelled, nothing was rolled back")
		}
		if opts.require {
			return refusedRollback("the older release may break against the database")
		}
	case "unknown":
		if opts.require {
			return refusedRollback("it is not known whether the older release works with the database, see above")
		}
	}
	return nil
}

func refusedRollback(reason string) error {
	return newValidationError("%s, nothing was rolled back (pass --accept-schema-risk to roll back anyway)", reason)
}

// Sentences for the codes the server sends. An unlisted code is printed as it is.
var rollbackDataText = map[string]string{
	"removed":          "was removed",
	"type_changed":     "changed type",
	"changed":          "was changed",
	"now_required":     "is now required and has no default",
	"added_required":   "was added as required and has no default",
	"constraint_added": "adds a unique or check rule",
	"no_history":       "schema history is not available",
	"external":         "it is an external database, its schema history is not recorded",
	"gone":             "the linked database was not found",
	"unsupported":      "this database engine has no schema history",
	"stopped":          "the database is stopped",
	"busy":             "the schema is being read right now, try again in a moment",
	"read_failed":      "the schema could not be read",
	"never_checked":    "the schema has not been checked",
	"stale":            "the schema has not been checked since the newest deploy",
	"too_old":          "schema history does not reach back to that release",
	"unlinked":         "it was linked at that release and no longer is",
	"no_access":        "you cannot read this database, that needs read:sensitive and read access to it",
}

func rollbackText(code string) string {
	if s, ok := rollbackDataText[code]; ok {
		return s
	}
	return sanitizeServerText(code)
}

// printRollbackData prints only what needs attention: a safe database stays quiet.
func printRollbackData(w io.Writer, data apiclient.RollbackData) {
	for _, d := range data.Databases {
		label := orDash(sanitizeServerText(d.Name))
		switch d.Verdict {
		case "unknown":
			through := ""
			if len(d.EnvKeys) > 0 {
				through = " (through " + sanitizeServerText(strings.Join(d.EnvKeys, ", ")) + ")"
			}
			_, _ = fmt.Fprintf(w, "database %s%s: not known, %s\n", label, through, rollbackText(d.Why))
		case "breaking":
			_, _ = fmt.Fprintf(w, "database %s: the older release may break\n", label)
			if d.DetailsHidden {
				_, _ = fmt.Fprintln(w, "  details are hidden, they need read:sensitive and read access to the database")
			}
			for _, r := range d.Reasons {
				what := r.Name
				if r.Table != "" {
					what = r.Table + "." + r.Name
				}
				_, _ = fmt.Fprintf(w, "  %s %s %s (%s)\n", r.Object, sanitizeServerText(what), rollbackText(r.Change), r.At)
			}
			switch {
			case d.Recovery.Snapshot != nil:
				_, _ = fmt.Fprintf(w, "  a snapshot from %s exists: roll back with data (--with-data --deploy %s)\n", d.Recovery.Snapshot.TakenAt, shellWord(d.Recovery.Snapshot.DeployID))
			case d.Recovery.PointInTime != nil:
				_, _ = fmt.Fprintf(w, "  point in time restore covers %s\n", d.Recovery.PointInTime.SuggestedAt)
			default:
				_, _ = fmt.Fprintln(w, "  take a backup first")
			}
		}
	}
}

// checkRollbackTarget resolves the image to send, then checks the databases against it.
func checkRollbackTarget(ctx context.Context, client *Client, prog, name, image string) (string, error) {
	resolved, err := resolveRollbackTarget(ctx, client, prog, name, image)
	if err == nil && rollbackDataGate != nil {
		err = rollbackDataGate(ctx, client, name, resolved)
	}
	return resolved, err
}

// A history tag resolves to its recorded digest so the request names the exact image.
// Other repos, and unreadable tag lists (remote or registry images), pass through unchanged.
func resolveRollbackTarget(ctx context.Context, client *Client, prog, name, image string) (string, error) {
	images, err := client.ListAppImages(ctx, name)
	if err != nil || len(images) == 0 {
		return image, nil
	}
	want := unpinnedImage(image)
	if imageRepoOf(want) != imageRepoOf(unpinnedImage(images[0].Tag)) {
		return image, nil
	}
	known := make([]string, 0, len(images))
	for _, img := range images {
		if unpinnedImage(img.Tag) == want {
			return image, nil
		}
		known = append(known, img.Tag)
	}
	attempts, err := client.ListDeployAttempts(ctx, name)
	if err != nil {
		return "", fmt.Errorf("could not read the deploy history of app %q, nothing was rolled back: %w", name, err)
	}
	var newest *deployAttemptResource
	for i := range attempts {
		a := &attempts[i]
		if a.ID == "" || a.Image == "" {
			continue
		}
		if unpinnedImage(a.Image) == want {
			if a.ImageDigest != "" && !strings.Contains(image, "@") {
				return imageRepoOf(want) + "@" + a.ImageDigest, nil
			}
			return image, nil
		}
		if newest == nil || a.StartedAt.After(newest.StartedAt) {
			newest = a
		}
	}
	deployID := "<deploy-id>"
	if newest != nil {
		deployID = newest.ID
	}
	return "", newValidationError("image %q is not a locally built tag of app %q and is not in its deploy history, and rolling back to it would stop the app; known tags: %s. Roll back by deploy id with \"%s apps deploys rollback-to %s %s\", or use \"%s apps deploy\" for a registry image",
		image, name, strings.Join(known, ", "), prog, name, deployID, prog)
}

// imageRepoOf strips the tag from an unpinned image reference, leaving a
// registry port such as host:5000 intact.
func imageRepoOf(ref string) string {
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		return ref[:i]
	}
	return ref
}

// registerRollbackWaitFlags adds --wait and --timeout, which only rollback takes; appsRollbackUsage documents them.
func registerRollbackWaitFlags(fs *flag.FlagSet, wait *bool, timeout *string) {
	fs.BoolVar(wait, "wait", false, "block until the rollback deploy is healthy; exit 0 healthy, 5 failed, 6 timed out, 7 held for approval")
	fs.StringVar(timeout, "timeout", "5m", "with --wait, give up and exit 6 after this long")
}

func appsRollbackUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps rollback <name> [--image IMAGE] [--to DEPLOY_ID] [flags]

Without --image, rolls back to the app's previous successful deploy.
Points an existing app's desired image back at an older, already-built
IMAGE and returns immediately; the next reconcile converges the running
container to it. This sends the same request "%[1]s apps deploy <name>
--image IMAGE" does. "%[1]s apps images <name>" lists the tags you can
roll back to, and "%[1]s apps deploys rollback-to <name> <deploy-id>"
rolls back to a past deploy pinned by digest.

A tag under the app's own image repo that is not locally present is
refused, since a container that cannot be created takes the app offline.
Exit 0 only means the server accepted the request, unless --wait is set;
check "%[1]s apps status <name>" to confirm the rollback landed.

On a terminal this first shows what would change and asks; --yes skips the
question. Scripts, CI and --json are never asked.

Linked databases are checked first: a schema change the older release may
break on, or a database that cannot be checked, is printed on stderr. On a
terminal a breaking change asks again. Elsewhere it only warns. With
--data-check a breaking change, an unknown database or a failed check stops
the rollback.

If the app is tagged with a protected environment, this fails unless
--confirm (or --yes) is set or you type "yes" at the interactive prompt.

Flags:
  --image string          older, already-built image reference to roll back to (default: the previous successful deploy)
  --confirm                  confirm rolling back into a protected environment, skipping the interactive prompt
  --wait                  block until the rollback deploy is healthy; exit 0 healthy, 5 failed, 6 timed out, 7 held for approval
  --timeout duration      with --wait, give up and exit 6 after this long (default 5m)
  --yes, -y                  same as --confirm; also skips the diff and question shown on a terminal
  --release string           roll back to this release id of the app, from "releases list" (server needs APP_RELEASE_BINDINGS=on)
  --with-data                restore the pre-deploy database snapshot into new databases, swap the app's links and roll back the code (--deploy ID picks the deploy to undo)
  --to string                alias of --deploy with --with-data
  --confirm NAME             with --with-data: type the app name to confirm
  --dry-run                  with --with-data: show what would be lost and change nothing
  --wait                     block until the rollback deploy is healthy: exit 0 healthy, %[5]d failed, %[6]d timed out, %[7]d held for approval
  --timeout string           with --wait, give up after this long (Go duration, default 5m)
  --data-check               refuse a rollback that may break against a linked database, or that cannot be checked
  --accept-schema-risk       roll back anyway, whatever the database check says
  --diff                     show what this rollback would change against the last successful deploy, then exit without rolling back
  --idempotency-key string   override the derived Idempotency-Key (default: from app, image and CI run id, none outside CI)
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the updated app as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL, exitDeployFailed, exitDeployTimeout, exitDeployNotHealthy)
}
