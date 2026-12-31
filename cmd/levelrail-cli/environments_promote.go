package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func environmentsPromoteUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s environments promote <project-id> --from ENV --to ENV [flags]
  %[1]s environments promote --approve-batch BATCH [flags]

Promotes every app of one environment into the next. --preview shows the
whole diff first. A protected target raises one approval batch; a second
person approves it with --approve-batch.

Flags:
  --from ENV, --to ENV   source and target environment
  --preview, --dry-run   show the whole diff without promoting (sends no promotion)
  --confirm              confirm promoting into a protected environment
  --include-env          also apply added and removed plain env keys
  --force                promote even if a source app is unhealthy
  --at TIME              promote the current releases at this time instead of now, RFC 3339 or a duration
                         like "in 2h"; every check runs again then
  --approve-batch BATCH  approve every promotion in a batch
  --idempotency-key KEY  a retried run with the same key is applied once (default: from project, envs and CI run id, none outside CI)
  --wait                 block until every promoted app is healthy; exit 0 healthy, 5 failed, 6 timed out,
                         7 when an app was blocked or is held for approval, so it was not promoted
  --timeout string       with --wait, give up and exit 6 after this long (default 5m)
`, prog)
}

func runEnvironmentsPromote(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "environments promote", "print the result as JSON to stdout and nothing else", stderr)
	var req apiclient.EnvironmentPromoteRequest
	var preview bool
	var batch, idemKey, at string
	fs.StringVar(&req.From, "from", "", "source environment ID")
	fs.StringVar(&req.To, "to", "", "destination environment ID")
	fs.BoolVar(&preview, "preview", false, "show the diff without promoting")
	fs.BoolVar(&preview, "dry-run", false, "alias for --preview")
	fs.StringVar(&idemKey, "idempotency-key", "", "override the derived Idempotency-Key so a retried run is applied once")
	fs.BoolVar(&req.Confirm, "confirm", false, "confirm promoting into a protected environment")
	fs.BoolVar(&req.IncludeEnv, "include-env", false, "also apply added and removed plain env keys")
	fs.BoolVar(&req.Force, "force", false, "promote even if a source app is unhealthy")
	fs.StringVar(&at, "at", "", "promote at this time instead of now (RFC 3339 or a duration like \"in 2h\")")
	fs.StringVar(&batch, "approve-batch", "", "approve every pending approval of this batch")
	waitP, timeoutP := opWaitFlags(fs, "promoted apps are healthy")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, environmentsPromoteUsage(prog)) }
	ptrs := apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}
	ctx := context.Background()
	if batch != "" || hasFlag(args, "approve-batch") {
		tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, ptrs, prog, stderr)
		if !ok {
			return exitCode
		}
		client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
		res, err := client.ApproveDeployApprovalBatch(ctx, batch)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("approve batch %q: %w", batch, err))
		}
		code := writeResult(stdout, stderr, of, res, func() {
			_, _ = fmt.Fprintf(stdout, "batch %s: %d approved, %d failed\n", res.BatchID, len(res.Approved), len(res.Failed))
		})
		return partialExit(code, len(res.Failed))
	}
	client, project, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, ptrs, stderr, singleArgCmd{prog, "environments promote", "project id"}, lookupEnv)
	if !ok {
		return exitCode
	}
	if req.From == "" || req.To == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--from and --to are required"))
	}
	if preview && *waitP {
		return reportError(stdout, stderr, jsonOut, newValidationError("--dry-run and --preview cannot be combined with --wait, nothing is promoted"))
	}
	runAt, err := promoteRunAt(at, flagInUse(map[string]bool{"--preview": preview, "--wait": *waitP, "--force": req.Force}, "--preview", "--wait", "--force"))
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	req.RunAt = runAt
	if preview {
		prev, err := client.PreviewEnvironmentPromote(ctx, project, req.From, req.To)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("preview environment promote: %w", err))
		}
		return writeResult(stdout, stderr, of, prev, func() { printPromoteRows(stdout, prev.Apps) })
	}
	var waitTimeout time.Duration
	prior := map[string]string{}
	if *waitP {
		d, derr := parseOpTimeout(*timeoutP)
		if derr != nil {
			return reportError(stdout, stderr, jsonOut, derr)
		}
		waitTimeout = d
		// Newest attempt per target before promoting, so the wait only accepts a newer one.
		if prev, perr := client.PreviewEnvironmentPromote(ctx, project, req.From, req.To); perr == nil {
			for _, r := range prev.Apps {
				if r.TargetApp != "" {
					prior[r.TargetApp] = latestAttemptID(ctx, client, r.TargetApp)
				}
			}
		}
	}
	if idemKey == "" {
		// The flag text of --at keeps a repeat of "in 2h" on one key.
		keyed := req
		keyed.RunAt = at
		parts := []string{project, requestDigest(keyed)}
		idemKey = idempotencyKey(lookupEnv, "environments-promote", parts...)
	}
	var replayed bool
	sentAt := time.Now()
	res, err := client.PromoteEnvironment(apiclient.WithReplayFlag(apiclient.WithIdempotencyKey(ctx, idemKey), &replayed), project, req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("promote environment: %w", err))
	}
	code := writeResult(stdout, stderr, of, res, func() {
		printPromoteRows(stdout, res.Apps)
		if req.RunAt != "" {
			printScheduledPromotions(stdout, prog, req.RunAt, res)
			return
		}
		if res.BatchID != "" {
			_, _ = fmt.Fprintf(stdout, "approval batch %s: %d pending; approve with: %s environments promote --approve-batch %s\n", res.BatchID, res.Pending, prog, res.BatchID)
		}
	})
	if *waitP && code == exitOK {
		w := promotionWait{client: client, deadline: time.Now().Add(waitTimeout), what: "promotion", stdout: stdout, stderr: stderr, jsonOut: jsonOut}
		if replayed {
			_, _ = fmt.Fprintln(stderr, replayedPromotionNotice)
			w.replay = loadReplayedPromotion(client, req.To, sentAt, w.deadline)
		}
		return waitPromotedApps(w, res.Apps, prior)
	}
	return code
}

func printScheduledPromotions(out io.Writer, prog, runAt string, res apiclient.EnvironmentPromoteResult) {
	_, _ = fmt.Fprintf(out, "%d scheduled for %s; every check runs again then\n", res.Scheduled, runAt)
	for _, r := range res.Apps {
		if r.ScheduledDeployID != "" {
			_, _ = fmt.Fprintf(out, "cancel %s with: %s apps schedule cancel %s %s\n", r.TargetApp, prog, r.TargetApp, r.ScheduledDeployID)
		}
	}
}

// waitPromotedApps waits for each promoted target app, returning the worst exit code. An app that was
// held back never deployed, so it must not let a CI job go green.
func waitPromotedApps(w promotionWait, rows []apiclient.EnvironmentPromoteApp, prior map[string]string) int {
	failed, held := false, false
	var targets []promotionTarget
	for _, r := range rows {
		switch r.Status {
		case "failed":
			_, _ = fmt.Fprintf(w.stderr, "not promoted: %s: %s\n", r.TargetApp, orDefault(r.Reason, "the promotion failed"))
			failed = true
			continue
		case "blocked", "pending_approval":
			why := r.Reason
			if r.Status == "pending_approval" {
				why = "it needs approval first"
			}
			_, _ = fmt.Fprintf(w.stderr, "not promoted: %s: %s\n", r.TargetApp, orDefault(why, "it was blocked"))
			held = true
			continue
		}
		if r.Status == "promoted" && r.TargetApp != "" {
			targets = append(targets, promotionTarget{r.TargetApp, r.ToImage})
		}
	}
	worst := w.all(targets, prior)
	if failed {
		return exitDeployFailed
	}
	if held && worst == exitOK {
		return exitDeployNotHealthy
	}
	return worst
}

func hasFlag(args []string, name string) bool {
	for _, a := range args {
		if a == "--"+name || a == "-"+name {
			return true
		}
	}
	return false
}

func printPromoteRows(out io.Writer, rows []apiclient.EnvironmentPromoteApp) {
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "APP\tTARGET\tFROM\tTO\tSTATUS\tNOTE")
	for _, r := range rows {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", r.SourceApp, r.TargetApp, r.FromImage, r.ToImage, r.Status, r.Reason)
	}
	_ = tw.Flush()
}
