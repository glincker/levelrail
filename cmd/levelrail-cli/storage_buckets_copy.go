package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/bucketmove"
)

// apiBucket is one bucket reached through the control plane, so no storage credential reaches this machine.
type apiBucket struct {
	client     *apiclient.Client
	id, prefix string
}

func (b apiBucket) List(ctx context.Context) (map[string]bucketmove.Object, error) {
	// ref: 5c4306bb6201
	d := &bucketDir{o: bucketDirOptions{bucket: b.id}, keyBase: b.prefix}
	d.client = b.client
	seen, err := d.objects(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bucketmove.Object, len(seen))
	for key, s := range seen {
		out[key] = bucketmove.Object{Size: s.size, Modified: s.at}
	}
	return out, nil
}

func (b apiBucket) Read(ctx context.Context, key string, w io.Writer) error {
	_, err := b.client.DownloadBucketObjectTo(ctx, b.id, key, w)
	return err
}

func (b apiBucket) Write(ctx context.Context, key string, r io.Reader, size int64) error {
	_, err := b.client.UploadBucketObjectFrom(ctx, b.id, key, r, size)
	var apiErr *apiError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusRequestEntityTooLarge {
		return fmt.Errorf("the target refused the size or is over its quota: %w", err)
	}
	return err
}

type bucketCopyResult struct {
	From     string             `json:"from"`
	To       string             `json:"to"`
	DryRun   bool               `json:"dry_run"`
	Warnings []string           `json:"warnings"`
	Plan     bucketmove.Plan    `json:"plan"`
	Report   *bucketmove.Report `json:"report,omitempty"`
}

func runBucketsCopy(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	var from, to, prefix string
	var yes, overwrite, sizeOnly bool
	c, code, ok := parseCLICall(prog, "storage buckets copy", storageBucketsUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&from, "from", "", "id of the bucket to copy from (required)")
		fs.StringVar(&to, "to", "", "id of the bucket to copy to (required)")
		fs.StringVar(&prefix, "prefix", "", "copy only keys that start with this")
		fs.BoolVar(&yes, "yes", false, "copy without asking")
		fs.BoolVar(&overwrite, "overwrite", false, "replace target objects that differ")
		fs.BoolVar(&sizeOnly, "size-only", false, "do not read equal sized objects to compare checksums")
	})
	if !ok {
		return code
	}
	if from == "" || to == "" {
		return c.invalid("--from and --to are required")
	}
	if from == to {
		return c.invalid("--from and --to are the same bucket")
	}
	ctx := context.Background()
	src := apiBucket{client: c.client, id: from, prefix: prefix}
	dst := apiBucket{client: c.client, id: to, prefix: prefix}
	plan, err := bucketmove.MakePlan(ctx, src, dst)
	if err != nil {
		return c.fail(fmt.Errorf("plan the copy, nothing was copied: %w", err))
	}
	res := bucketCopyResult{From: from, To: to, DryRun: dryRunRequested, Plan: plan, Warnings: copyWarnings(ctx, c.client, from, to)}
	_, _ = fmt.Fprintf(stderr, "plan: %d to copy, %d differ in size, %d equal in size\n", len(plan.Missing), len(plan.DiffSize), len(plan.SameSize))
	for _, w := range res.Warnings {
		_, _ = fmt.Fprintf(stderr, "warning: %s\n", w)
	}
	if res.DryRun {
		return writeResult(stdout, stderr, c.of, res, func() {
			printBucketKeys(stdout, "would copy", plan.Missing)
			printBucketKeys(stdout, "differs", plan.DiffSize)
		})
	}
	if len(plan.Missing) > 0 || overwrite {
		question := fmt.Sprintf("Copy %d objects into bucket %s", len(plan.Missing), to)
		if overwrite {
			question += fmt.Sprintf(", replacing %d of a different size and any equal sized one whose content differs", len(plan.DiffSize))
		}
		if err := confirmAction(stdin, stderr, question, yes, "--yes"); err != nil {
			return c.fail(err)
		}
	}
	report, err := bucketmove.Run(ctx, src, dst, plan, bucketmove.Options{Overwrite: overwrite, SizeOnly: sizeOnly})
	if err != nil {
		return c.fail(fmt.Errorf("copy: %w (run the command again to resume)", err))
	}
	res.Report = &report
	written := writeResult(stdout, stderr, c.of, res, func() {
		_, _ = fmt.Fprintf(stdout, "copied %d objects (%d bytes), %d verified by checksum, %d by size only\n",
			len(report.Copied), report.Bytes, len(report.Verified), len(report.SizeOnly))
		for _, i := range report.Missing {
			_, _ = fmt.Fprintf(stdout, "missing   %s: %s\n", sanitizeServerText(i.Key), sanitizeServerText(i.Reason))
		}
		for _, i := range report.Differ {
			_, _ = fmt.Fprintf(stdout, "different %s: %s\n", sanitizeServerText(i.Key), sanitizeServerText(i.Reason))
		}
	})
	if written == exitOK && !report.Complete() {
		return exitCheckFailed
	}
	return written
}

func printBucketKeys(w io.Writer, label string, keys []string) {
	for _, k := range keys {
		_, _ = fmt.Fprintf(w, "%s %s\n", label, sanitizeServerText(k))
	}
}

// copyWarnings says when the target is, or may be, readable by anyone.
func copyWarnings(ctx context.Context, client *apiclient.Client, from, to string) []string {
	buckets, err := client.ListStorageBuckets(ctx, "")
	public := map[string]bool{}
	found := false
	for _, b := range buckets {
		public[b.ID] = b.Public
		found = found || b.ID == to
	}
	out := []string{"only object contents are copied, not content types or other metadata"}
	switch {
	case err != nil || !found:
		out = append(out, "could not check whether the target bucket is public")
	case public[to] && !public[from]:
		out = append(out, "the target bucket is public and the source is not: anyone can read what is copied")
	}
	return out
}

var _ bucketmove.Store = apiBucket{}
