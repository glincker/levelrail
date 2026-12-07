package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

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
  --preview              show the whole diff without promoting
  --confirm              confirm promoting into a protected environment
  --include-env          also apply added and removed plain env keys
  --force                promote even if a source app is unhealthy
  --approve-batch BATCH  approve every promotion in a batch
`, prog)
}

func runEnvironmentsPromote(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "environments promote", "print the result as JSON to stdout and nothing else", stderr)
	var req apiclient.EnvironmentPromoteRequest
	var preview bool
	var batch string
	fs.StringVar(&req.From, "from", "", "source environment ID")
	fs.StringVar(&req.To, "to", "", "destination environment ID")
	fs.BoolVar(&preview, "preview", false, "show the diff without promoting")
	fs.BoolVar(&req.Confirm, "confirm", false, "confirm promoting into a protected environment")
	fs.BoolVar(&req.IncludeEnv, "include-env", false, "also apply added and removed plain env keys")
	fs.BoolVar(&req.Force, "force", false, "promote even if a source app is unhealthy")
	fs.StringVar(&batch, "approve-batch", "", "approve every pending approval of this batch")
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
		return writeScheduledTaskResult(stdout, stderr, of, res, func() {
			_, _ = fmt.Fprintf(stdout, "batch %s: %d approved, %d failed\n", res.BatchID, len(res.Approved), len(res.Failed))
		})
	}
	client, project, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, ptrs, stderr, singleArgCmd{prog, "environments promote", "project id"}, lookupEnv)
	if !ok {
		return exitCode
	}
	if req.From == "" || req.To == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--from and --to are required"))
	}
	if preview {
		prev, err := client.PreviewEnvironmentPromote(ctx, project, req.From, req.To)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("preview environment promote: %w", err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, prev, func() { printPromoteRows(stdout, prev.Apps) })
	}
	res, err := client.PromoteEnvironment(ctx, project, req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("promote environment: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		printPromoteRows(stdout, res.Apps)
		if res.BatchID != "" {
			_, _ = fmt.Fprintf(stdout, "approval batch %s: %d pending; approve with: %s environments promote --approve-batch %s\n", res.BatchID, res.Pending, prog, res.BatchID)
		}
	})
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
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "APP\tTARGET\tFROM\tTO\tSTATUS\tNOTE")
	for _, r := range rows {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", r.SourceApp, r.TargetApp, r.FromImage, r.ToImage, r.Status, r.Reason)
	}
	_ = tw.Flush()
}
