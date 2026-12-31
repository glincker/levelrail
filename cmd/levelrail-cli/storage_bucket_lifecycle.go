package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func storageBucketLifecycleUsage(prog string) string {
	// ref: bd089a4e1ec0
	return fmt.Sprintf(`Usage:
  %[1]s storage buckets lifecycle get <bucket-id>
  %[1]s storage buckets lifecycle set <bucket-id> --file rules.json
  %[1]s storage buckets lifecycle dry-run <bucket-id>

Rules expire objects by key prefix and age. The file holds {"rules":[{"prefix":"tmp/","expire_after_days":7,"enabled":true}]};
set replaces the whole list, an empty prefix covers the whole bucket, and a rule without an id gets one.
dry-run lists up to 100 objects the rules would delete and deletes nothing.
%[2]s`, prog, commonFlagsHelp)
}

func storageBucketLifecycleSubs() map[string]apiCmd {
	return map[string]apiCmd{
		"get":     bucketLifecycleGetCommand(),
		"set":     bucketLifecycleSetCommand(),
		"dry-run": bucketLifecycleDryRunCommand(),
	}
}

func bucketLifecycleGetCommand() apiCmd {
	return apiCmd{label: "storage buckets lifecycle get", usage: storageBucketLifecycleUsage, args: 1,
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			lc, err := c.GetBucketLifecycle(ctx, pos[0])
			return lc, func(w io.Writer) { printBucketLifecycle(w, lc) }, err
		}}
}

func bucketLifecycleSetCommand() apiCmd {
	var file string
	return apiCmd{label: "storage buckets lifecycle set", usage: storageBucketLifecycleUsage, args: 1,
		setup: func(fs *flag.FlagSet) { fs.StringVar(&file, "file", "", "JSON file with the whole rule list") },
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			if file == "" {
				return nil, nil, newValidationError("--file is required")
			}
			raw, err := os.ReadFile(file) //nolint:gosec // operator-supplied path
			if err != nil {
				return nil, nil, newValidationError("read %s: %v", file, err)
			}
			var in apiclient.BucketLifecycle
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, nil, newValidationError("parse %s: %v", file, err)
			}
			lc, err := c.SetBucketLifecycle(ctx, pos[0], in.Rules)
			return lc, func(w io.Writer) { printBucketLifecycle(w, lc) }, err
		}}
}

func bucketLifecycleDryRunCommand() apiCmd {
	return apiCmd{label: "storage buckets lifecycle dry-run", usage: storageBucketLifecycleUsage, args: 1,
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			res, err := c.DryRunBucketLifecycle(ctx, pos[0])
			return res, func(w io.Writer) {
				tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
				_, _ = fmt.Fprintln(tw, "RULE\tSIZE\tMODIFIED\tKEY")
				for _, m := range res.Matches {
					_, _ = fmt.Fprintf(tw, "%s\t%d\t%s\t%s\n", m.RuleID, m.Size, m.LastModified.Local().Format(time.DateTime), m.Key)
				}
				_ = tw.Flush()
				if res.Truncated {
					_, _ = fmt.Fprintf(w, "more objects match; the list stops at %d\n", res.Cap)
				}
			}, err
		}}
}

func printBucketLifecycle(w io.Writer, lc apiclient.BucketLifecycle) {
	tw := tabwriter.NewWriter(termWriter(w), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tPREFIX\tDAYS\tENABLED\tLAST RUN\tDELETED\tERROR")
	for _, r := range lc.Rules {
		ran := "-"
		if r.LastRanAt != nil {
			ran = r.LastRanAt.Local().Format(time.DateTime)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%t\t%s\t%d\t%s\n", r.ID, orDash(r.Prefix), r.ExpireAfterDays, r.Enabled, ran, r.LastDeleted, orDash(r.LastError))
	}
	_ = tw.Flush()
}
