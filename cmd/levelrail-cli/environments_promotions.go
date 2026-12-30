package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func environmentsPromotionsUsage(prog string) string {
	// ref: 7d1189eca490
	return fmt.Sprintf(`Usage:
  %[1]s environments promotions <env> [flags]
  %[1]s environments undo-promotion <env> <promotion-id> [flags]

promotions lists what was promoted into an environment, newest first.
undo-promotion re-promotes each app's previous image from that record. A
protected environment raises approvals instead of deploying.

Flags:
  --limit N              promotions: rows per page (default: the server page size)
  --cursor CURSOR        promotions: continue from a previous next_cursor
  --dry-run              undo-promotion: show the per-app plan without changing anything
  --confirm              undo-promotion: confirm changing a protected or production environment
  --idempotency-key KEY  undo-promotion: a retried run with the same key is applied once
  --wait                 undo-promotion: block until restored apps are healthy; exit 0 healthy, 5 failed, 6 timed out
  --timeout string       with --wait, give up and exit 6 after this long (default 5m)
  --json                 print the result as JSON to stdout and nothing else
`, prog)
}

func runEnvironmentsPromotions(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "environments promotions", "print the history as JSON to stdout and nothing else", stderr)
	limit := fs.Int("limit", 0, "rows per page")
	cursor := fs.String("cursor", "", "continue from a previous next_cursor")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, environmentsPromotionsUsage(prog)) }
	client, env, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "environments promotions", "environment id"}, lookupEnv)
	if !ok {
		return exitCode
	}
	list, err := client.ListEnvironmentPromotions(context.Background(), env, *limit, *cursor)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list promotions: %w", err))
	}
	return writeResult(stdout, stderr, of, list, func() {
		if len(list.Items) == 0 && list.NextCursor == "" {
			if *cursor != "" {
				_, _ = fmt.Fprintln(stdout, "no more rows")
			} else {
				_, _ = fmt.Fprintln(stdout, emptyNextStep("promotions", "environments promote <project-id> --from ENV --to ENV"))
			}
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tAT\tFROM\tAPPS\tBY\tSTATE")
		for _, p := range list.Items {
			state := "promoted"
			switch {
			case p.UndoOf != "":
				state = "undo of " + p.UndoOf
			case p.UndoneBy != "":
				state = "undone by " + p.UndoneBy
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\t%s\n", p.ID, p.At, p.FromEnv, len(p.Apps), p.By, state)
		}
		_ = tw.Flush()
		for _, p := range list.Items {
			for _, a := range p.Apps {
				if a.Reason != "" {
					_, _ = fmt.Fprintf(stdout, "%s: %s %s: %s\n", p.ID, a.App, a.Result, a.Reason)
				}
			}
		}
		if list.NextCursor != "" {
			_, _ = fmt.Fprintf(stdout, "more: --cursor %s\n", list.NextCursor)
		}
	})
}

func runEnvironmentsUndoPromotion(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "environments undo-promotion", "print the result as JSON to stdout and nothing else", stderr)
	var req apiclient.PromotionUndoRequest
	var idemKey string
	fs.BoolVar(&req.DryRun, "dry-run", false, "show the per-app plan without changing anything")
	fs.BoolVar(&req.Confirm, "confirm", false, "confirm changing a protected or production environment")
	fs.StringVar(&idemKey, "idempotency-key", "", "override the derived Idempotency-Key so a retried run is applied once")
	waitP, timeoutP := opWaitFlags(fs, "restored apps are healthy")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, environmentsPromotionsUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "environments undo-promotion", "<env> <promotion-id>", 2)
	if !ok {
		return exitUsage
	}
	if req.DryRun && *waitP {
		return reportError(stdout, stderr, jsonOut, newValidationError("--dry-run cannot be combined with --wait, nothing is restored"))
	}
	var waitTimeout time.Duration
	if *waitP {
		d, derr := parseOpTimeout(*timeoutP)
		if derr != nil {
			return reportError(stdout, stderr, jsonOut, derr)
		}
		waitTimeout = d
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	prior := map[string]string{}
	if *waitP {
		// Newest attempt per app before restoring, so the wait only accepts a newer one.
		if plan, perr := client.UndoEnvironmentPromotion(ctx, rest[0], rest[1], apiclient.PromotionUndoRequest{DryRun: true}); perr == nil {
			for _, a := range plan.Apps {
				prior[a.App] = latestAttemptID(ctx, client, a.App)
			}
		}
	}
	if idemKey == "" && !req.DryRun {
		idemKey = idempotencyKey(lookupEnv, time.Now(), "environments-undo-promotion", rest[0], rest[1], requestDigest(req))
	}
	if idemKey != "" {
		ctx = apiclient.WithIdempotencyKey(ctx, idemKey)
	}
	var replayed bool
	sentAt := time.Now()
	res, err := client.UndoEnvironmentPromotion(apiclient.WithReplayFlag(ctx, &replayed), rest[0], rest[1], req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("undo promotion: %w", err))
	}
	code := writeResult(stdout, stderr, of, res, func() {
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "APP\tFROM\tTO\tRESULT\tNOTE")
		for _, a := range res.Apps {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", a.App, a.FromImage, a.ToImage, a.Result, a.Reason)
		}
		_ = tw.Flush()
		if res.BatchID != "" {
			_, _ = fmt.Fprintf(stdout, "approval batch %s: %d pending; approve with: %s environments promote --approve-batch %s\n", res.BatchID, res.Pending, prog, res.BatchID)
		}
	})
	if *waitP && code == exitOK {
		w := promotionWait{client: client, deadline: time.Now().Add(waitTimeout), what: "undo", stdout: stdout, stderr: stderr, jsonOut: jsonOut}
		if replayed {
			_, _ = fmt.Fprintln(stderr, replayedPromotionNotice)
			w.replay = loadReplayedPromotion(client, rest[0], sentAt, w.deadline)
		}
		var targets []promotionTarget
		for _, a := range res.Apps {
			if a.Result == "restored" {
				targets = append(targets, promotionTarget{a.App, a.ToImage})
			}
		}
		return w.all(targets, prior)
	}
	return code
}
